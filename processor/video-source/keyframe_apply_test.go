package videosource

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/rootlifecycle"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// fakeGraph stands in for graph-ingest: each stream write replaces the
// stored set of every predicate it carries, and the source reads the result
// back by exact ID. While held, writes queue unapplied.
type fakeGraph struct {
	t      *testing.T
	mu     sync.Mutex
	held   bool
	queued [][]byte
	states map[string][]message.Triple
	// While lock names an entity, each exact read of it first hands a token
	// to the test over step, until unlocked closes.
	lock     string
	step     chan struct{}
	unlocked chan struct{}
}

// useGraph makes g the graph c reads its applied keyframe listings from.
func useGraph(c *Component, g *fakeGraph) { c.graph = g }

func newFakeGraph(t *testing.T) *fakeGraph {
	return &fakeGraph{t: t, states: map[string][]message.Triple{}}
}

func (g *fakeGraph) arrive(data []byte) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.held {
		g.queued = append(g.queued, append([]byte(nil), data...))
		return
	}
	g.apply(data)
}

// hold queues every later write until release.
func (g *fakeGraph) hold() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.held = true
}

// release applies the queued writes in arrival order.
func (g *fakeGraph) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.held = false
	for _, data := range g.queued {
		g.apply(data)
	}
	g.queued = nil
}

func (g *fakeGraph) apply(data []byte) {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		g.t.Errorf("decode stream write: %v", err)
		return
	}
	carried := map[string]map[string][]message.Triple{}
	walkTriples(v, func(subject, predicate string, object any) {
		if carried[subject] == nil {
			carried[subject] = map[string][]message.Triple{}
		}
		carried[subject][predicate] = append(carried[subject][predicate],
			message.Triple{Subject: subject, Predicate: predicate, Object: object})
	})
	for subject, sets := range carried {
		kept := slices.DeleteFunc(g.states[subject], func(tr message.Triple) bool {
			_, replaced := sets[tr.Predicate]
			return replaced
		})
		for _, set := range sets {
			kept = append(kept, set...)
		}
		g.states[subject] = kept
	}
}

func (g *fakeGraph) ReadAuthoritative(_ context.Context, id string) (*gtypes.ExactEntity, error) {
	g.mu.Lock()
	step, unlocked := g.step, g.unlocked
	locked := g.lock == id
	g.mu.Unlock()
	if locked {
		select {
		case step <- struct{}{}:
		case <-unlocked:
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	triples, ok := g.states[id]
	if !ok {
		return nil, &errs.ClassifiedError{Code: gtypes.ErrorCodeEntityNotFound, Err: errors.New("no such entity")}
	}
	return &gtypes.ExactEntity{Entity: &gtypes.EntityState{ID: id, Triples: slices.Clone(triples)}}, nil
}

// refs returns the keyframe references stored on video, sorted.
func (g *fakeGraph) refs(video string) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := []string{}
	for _, tr := range g.states[video] {
		if tr.Predicate == source.MediaKeyframe {
			out = append(out, tr.Object.(string))
		}
	}
	slices.Sort(out)
	return out
}

// edit rewrites a.mp4 with video and returns the watch event for it.
func (f *reconcileFixture) edit(video []byte) handler.ChangeEvent {
	f.t.Helper()
	f.video = video
	f.writeVideo("a.mp4")
	states, err := f.c.handler.IngestEntityStates(f.ctx, f.c.sourceCfg, f.c.authority)
	if err != nil {
		f.t.Fatal(err)
	}
	return handler.ChangeEvent{Path: filepath.Join(f.dir, "a.mp4"), Operation: handler.OperationModify, EntityStates: states}
}

// triggered waits for the component's background work and returns the passes
// it requested since the last call.
func (f *reconcileFixture) triggered(step string) []graph.LifecycleRunRequest {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
	defer cancel()
	if err := f.c.workers.Wait(ctx); err != nil {
		f.t.Fatalf("%s: %v", step, err)
	}
	return f.triggers.take()
}

func (f *reconcileFixture) keyframePass() []graph.LifecycleRunRequest {
	return []graph.LifecycleRunRequest{{
		Org: "acme", Systems: []string{filepath.Base(f.dir)}, RootPath: f.dir,
		Reason: graph.LifecycleReasonKeyframeRemoved, Owner: graph.LifecycleOwner("video-source", f.dir),
	}}
}

// videoID returns the ID of the video state in event.
func videoID(t *testing.T, event handler.ChangeEvent) string {
	t.Helper()
	for _, s := range event.EntityStates {
		if strings.Contains(s.ID, ".media.video.") {
			return s.ID
		}
	}
	t.Fatal("event carries no video state")
	return ""
}

// A two-frame video edited to one frame while graph application is held:
// nothing triggers the pass until the edit is applied, and the pass the
// source then requests sees the applied listing, so it judges the edit
// rather than the revision before it.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestKeyframePassWaitsForTheEditToApply(t *testing.T) {
	requireFFmpeg(t)
	f := newReconcileFixture(t)
	f.video = clipBytes(t, "2")
	f.writeVideo("a.mp4")
	f.seed()
	if got := f.triggered("seed"); len(got) != 0 {
		t.Fatalf("seed triggered %+v", got)
	}

	f.graph.hold()
	event := f.edit(clipBytes(t, "1"))
	video := videoID(t, event)
	// The listing the graph holds when each pass is requested.
	var seen [][]string
	f.c.lifecycle = rootlifecycle.New(rootlifecycle.Config{
		Instance: "video-source", Org: "acme", Paths: []string{f.dir}, Watching: true,
		System: entityid.SystemSlug, Logger: f.c.logger, Workers: &f.c.workers,
		Publish: func(ctx context.Context, req graph.LifecycleRunRequest) error {
			seen = append(seen, f.graph.refs(video))
			return f.triggers.publish(ctx, req)
		},
	})
	f.c.handleChangeEvent(f.ctx, event)
	f.settle()
	// The pass waits on the edit's application, which is held: no request
	// can have been sent.
	if got := f.triggers.take(); len(got) != 0 {
		t.Fatalf("the pass was triggered before the edit applied: %+v", got)
	}

	f.graph.release()
	if got, want := f.triggered("released"), f.keyframePass(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after release triggered %+v, want %+v", got, want)
	}
	// The one-second clip keeps only the frame at 0s: keyframe v_2emp4... #0.
	kept := strings.Replace(video, ".media.video.a_2emp4", ".media.keyframe.a_2emp4_230", 1)
	if want := [][]string{{kept}}; !reflect.DeepEqual(seen, want) {
		t.Errorf("listing at the pass request = %v, want %v", seen, want)
	}
}

// An edit whose publish is cancelled publishes nothing, so it triggers no
// pass and leaves no record that would suppress the same edit's retry (#518).
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestACancelledEditTriggersNothingAndItsRetryDoes(t *testing.T) {
	requireFFmpeg(t)
	f := newReconcileFixture(t)
	f.video = clipBytes(t, "2")
	f.writeVideo("a.mp4")
	f.seed()
	if got := f.triggered("seed"); len(got) != 0 {
		t.Fatalf("seed triggered %+v", got)
	}

	event := f.edit(clipBytes(t, "1"))
	cancelled, cancel := context.WithCancel(f.ctx)
	cancel()
	f.c.handleChangeEvent(cancelled, event)
	f.settle()
	if got := f.triggered("cancelled edit"); len(got) != 0 {
		t.Errorf("a cancelled edit triggered %+v", got)
	}

	f.c.handleChangeEvent(f.ctx, event)
	f.settle()
	if got, want := f.triggered("retried edit"), f.keyframePass(); !reflect.DeepEqual(got, want) {
		t.Errorf("the retried edit triggered %+v, want %+v", got, want)
	}
}

// signalHandler is a slog handler that reports, without blocking, each record
// whose message contains match.
type signalHandler struct {
	match string
	seen  chan<- struct{}
}

func (h signalHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h signalHandler) WithAttrs([]slog.Attr) slog.Handler       { return h }
func (h signalHandler) WithGroup(string) slog.Handler            { return h }
func (h signalHandler) Handle(_ context.Context, r slog.Record) error {
	if strings.Contains(r.Message, h.match) {
		select {
		case h.seen <- struct{}{}:
		default:
		}
	}
	return nil
}

// stored returns the IDs of the entities the graph holds under prefix, sorted.
func (g *fakeGraph) stored(prefix string) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	for id := range g.states {
		if strings.HasPrefix(id, prefix) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// A two-frame video edited to one frame while graph application is held past
// the source's first wait round, then released with no further publish, seed
// or other pass: the source still triggers the pass once the graph holds the
// one-frame listing, so the dropped keyframe goes stale and the kept one stays
// live (Q1 ruling on PR #492). The pass is judged here by its rule — a
// keyframe its video's applied listing does not name is marked
// keyframe_removed — against the graph at the moment the trigger is sent;
// TestIntegration_KeyframePassJudgesTheAppliedEdit runs the real pass.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestALateAppliedEditIsStillJudged(t *testing.T) {
	requireFFmpeg(t)
	f := newReconcileFixture(t)
	f.c.applyRound = time.Millisecond
	f.video = clipBytes(t, "2")
	f.writeVideo("a.mp4")
	f.seed()
	if got := f.triggered("seed"); len(got) != 0 {
		t.Fatalf("seed triggered %+v", got)
	}

	f.graph.hold()
	event := f.edit(clipBytes(t, "1"))
	video := videoID(t, event)
	keyframes := strings.Replace(video, ".media.video.", ".media.keyframe.", 1) + "_23"
	kept, dropped := keyframes+"0", keyframes+"1000000"
	if got, want := f.graph.stored(keyframes), []string{kept, dropped}; !reflect.DeepEqual(got, want) {
		t.Fatalf("stored keyframes before the edit = %v, want %v", got, want)
	}

	var marked []string
	f.c.lifecycle = rootlifecycle.New(rootlifecycle.Config{
		Instance: "video-source", Org: "acme", Paths: []string{f.dir}, Watching: true,
		System: entityid.SystemSlug, Logger: f.c.logger, Workers: &f.c.workers,
		Publish: func(ctx context.Context, req graph.LifecycleRunRequest) error {
			listed := f.graph.refs(video)
			for _, id := range f.graph.stored(keyframes) {
				if !slices.Contains(listed, id) {
					marked = append(marked, id)
				}
			}
			return f.triggers.publish(ctx, req)
		},
	})
	expired := make(chan struct{}, 1)
	f.c.logger = slog.New(signalHandler{match: "not applied", seen: expired})

	f.c.handleChangeEvent(f.ctx, event)
	f.settle()
	select {
	case <-expired:
	case <-time.After(10 * time.Second):
		t.Fatal("the first wait round never ended")
	}
	if got := f.triggers.take(); len(got) != 0 {
		t.Fatalf("the pass was triggered before the edit applied: %+v", got)
	}

	f.graph.release()
	if got, want := f.triggered("released"), f.keyframePass(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after a late release triggered %+v, want %+v", got, want)
	}
	if want := []string{dropped}; !reflect.DeepEqual(marked, want) {
		t.Errorf("keyframe_removed marks = %v, want %v (the kept keyframe %s stays live)", marked, want, kept)
	}
}

// A refused trigger keeps the change pending: the worker re-arms and asks
// again, with no further publish, until the pass is accepted.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestARefusedKeyframeTriggerIsRetried(t *testing.T) {
	requireFFmpeg(t)
	f := newReconcileFixture(t)
	f.c.applyRound = time.Millisecond
	f.video = clipBytes(t, "2")
	f.writeVideo("a.mp4")
	f.seed()
	if got := f.triggered("seed"); len(got) != 0 {
		t.Fatalf("seed triggered %+v", got)
	}

	refusals := 2
	f.c.lifecycle = rootlifecycle.New(rootlifecycle.Config{
		Instance: "video-source", Org: "acme", Paths: []string{f.dir}, Watching: true,
		System: entityid.SystemSlug, Logger: f.c.logger, Workers: &f.c.workers,
		Publish: func(ctx context.Context, req graph.LifecycleRunRequest) error {
			if refusals > 0 {
				refusals--
				return errors.New("staleness service unavailable")
			}
			return f.triggers.publish(ctx, req)
		},
	})
	f.c.handleChangeEvent(f.ctx, f.edit(clipBytes(t, "1")))
	f.settle()
	if got, want := f.triggered("edit"), f.keyframePass(); !reflect.DeepEqual(got, want) || refusals != 0 {
		t.Fatalf("triggered %+v after %d refusals left, want %+v after none", got, refusals, want)
	}
}

// Stopping the source ends a wait for a listing the graph has not applied:
// its context is cancelled, the worker returns, and no pass is triggered.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestShutdownCancelsAPendingKeyframeWait(t *testing.T) {
	requireFFmpeg(t)
	f := newReconcileFixture(t)
	f.c.applyRound = time.Millisecond
	f.video = clipBytes(t, "2")
	f.writeVideo("a.mp4")
	f.seed()
	if got := f.triggered("seed"); len(got) != 0 {
		t.Fatalf("seed triggered %+v", got)
	}

	f.graph.hold()
	expired := make(chan struct{}, 1)
	f.c.logger = slog.New(signalHandler{match: "not applied", seen: expired})
	watchCtx, stop := context.WithCancel(f.ctx)
	f.c.handleChangeEvent(watchCtx, f.edit(clipBytes(t, "1")))
	f.settle()
	select {
	case <-expired:
	case <-time.After(10 * time.Second):
		t.Fatal("the first wait round never ended")
	}
	stop()
	if got := f.triggered("stopped"); len(got) != 0 {
		t.Fatalf("a stopped wait triggered %+v", got)
	}
}

// A frozen source (watch disabled) whose restart finds a video's keyframes
// changed still publishes the new listing but triggers no pass: a frozen
// snapshot runs no lifecycle pass, which would judge every file of the root.
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestAFrozenSeedTriggersNoKeyframePass(t *testing.T) {
	requireFFmpeg(t)
	f := newReconcileFixture(t)
	f.c.sourceCfg.watchEnabled = false
	f.c.lifecycle = rootlifecycle.New(rootlifecycle.Config{
		Instance: "video-source", Org: "acme", Paths: []string{f.dir}, Watching: false,
		System: entityid.SystemSlug, Publish: f.triggers.publish, Logger: f.c.logger, Workers: &f.c.workers,
	})
	f.video = clipBytes(t, "2")
	f.writeVideo("a.mp4")
	f.seed()
	if got := f.triggered("first seed"); len(got) != 0 {
		t.Fatalf("first seed triggered %+v", got)
	}

	f.video = clipBytes(t, "1")
	f.writeVideo("a.mp4")
	f.seed()
	if got := f.triggered("changed seed"); len(got) != 0 {
		t.Errorf("a frozen source's changed seed triggered %+v", got)
	}
	video := ""
	for _, id := range f.graph.stored("") {
		if strings.Contains(id, ".media.video.") {
			video = id
		}
	}
	if got := f.graph.refs(video); len(got) != 1 {
		t.Errorf("stored listing after the changed seed = %v, want the one-frame listing", got)
	}
}

// touch applies an unrelated update to id at once, held or not, as another
// writer advancing the stored revision would.
func (g *fakeGraph) touch(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.states[id] = append(g.states[id], message.Triple{Subject: id, Predicate: "test.unrelated.update", Object: len(g.states[id])})
}

// lockstep makes every later exact read of id wait until the test takes it
// with nextRead, so the test knows each read a worker makes.
func (g *fakeGraph) lockstep(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.lock, g.step, g.unlocked = id, make(chan struct{}), make(chan struct{})
}

// unlock ends lockstep and lets any waiting read through.
func (g *fakeGraph) unlock() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.unlocked != nil {
		close(g.unlocked)
	}
	g.lock, g.step, g.unlocked = "", nil, nil
}

// nextRead takes the next locked read, failing if no worker reads.
func (g *fakeGraph) nextRead(step string) {
	g.t.Helper()
	g.mu.Lock()
	ch := g.step
	g.mu.Unlock()
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		g.t.Fatalf("%s: no worker read the parent; the change is no longer pending", step)
	}
}

// judgeByListing installs a lifecycle whose trigger records the request and
// judges the stored keyframes under prefix by the pass's rule at that moment:
// a keyframe the stored parent does not list is marked keyframe_removed.
func (f *reconcileFixture) judgeByListing(video, prefix string) *[]string {
	var marked []string
	f.c.lifecycle = rootlifecycle.New(rootlifecycle.Config{
		Instance: "video-source", Org: "acme", Paths: []string{f.dir}, Watching: true,
		System: entityid.SystemSlug, Logger: f.c.logger, Workers: &f.c.workers,
		Publish: func(ctx context.Context, req graph.LifecycleRunRequest) error {
			listed := f.graph.refs(video)
			for _, id := range f.graph.stored(prefix) {
				if !slices.Contains(listed, id) {
					marked = append(marked, id)
				}
			}
			return f.triggers.publish(ctx, req)
		},
	})
	return &marked
}

// One frame, then two, then back to the original one while application is
// held, with the stored one-frame parent read and its revision advanced by an
// unrelated update meanwhile: neither the matching earlier listing nor the
// bumped revision ends the wait. Only the graph holding the final publish
// does, and then the intermediate frame goes stale (write-stamp ruling).
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestOverlappingEditsAreJudgedAgainstTheLastPublish(t *testing.T) {
	requireFFmpeg(t)
	f := newReconcileFixture(t)
	original := clipBytes(t, "1")
	f.video = original
	f.writeVideo("a.mp4")
	f.seed()
	if got := f.triggered("seed"); len(got) != 0 {
		t.Fatalf("seed triggered %+v", got)
	}

	f.graph.hold()
	first := f.edit(clipBytes(t, "2"))
	video := videoID(t, first)
	keyframes := strings.Replace(video, ".media.video.", ".media.keyframe.", 1) + "_23"
	kept, dropped := keyframes+"0", keyframes+"1000000"
	marked := f.judgeByListing(video, keyframes)
	f.c.handleChangeEvent(f.ctx, first)
	f.settle()
	f.c.handleChangeEvent(f.ctx, f.edit(original))
	f.settle()

	// Every read now is the final change's worker's: the first one's was
	// superseded when the final publish claimed the change.
	f.graph.lockstep(video)
	f.graph.nextRead("original listing exposed")
	f.graph.touch(video)
	f.graph.nextRead("revision advanced")
	f.graph.nextRead("after both reads")
	if got := f.triggers.take(); len(got) != 0 {
		t.Fatalf("the pass was triggered before the final publish applied: %+v", got)
	}
	f.graph.unlock()

	f.graph.release()
	if got, want := f.triggered("released"), f.keyframePass(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after release triggered %+v, want %+v", got, want)
	}
	if got := f.graph.refs(video); !reflect.DeepEqual(got, []string{kept}) {
		t.Errorf("final parent lists %v, want only %s", got, kept)
	}
	if want := []string{dropped}; !reflect.DeepEqual(*marked, want) {
		t.Errorf("keyframe_removed marks = %v, want %v (the kept keyframe %s stays live)", *marked, want, kept)
	}
}

// A video's first publish, of two frames, is held; the video is edited to one
// frame while its parent still reads as missing. Absence is no clean baseline:
// the second publish takes over the first's obligation, and once the graph
// holds it the dropped frame goes stale (write-stamp ruling).
// spec: entity-staleness / Keyframes an edit drops go stale; a failed extraction is no evidence
func TestAQueuedFirstPublishIsNoCleanBaseline(t *testing.T) {
	requireFFmpeg(t)
	f := newReconcileFixture(t)
	f.graph.hold()
	f.video = clipBytes(t, "2")
	f.writeVideo("a.mp4")
	f.seed()

	event := f.edit(clipBytes(t, "1"))
	video := videoID(t, event)
	keyframes := strings.Replace(video, ".media.video.", ".media.keyframe.", 1) + "_23"
	kept, dropped := keyframes+"0", keyframes+"1000000"
	marked := f.judgeByListing(video, keyframes)
	f.c.handleChangeEvent(f.ctx, event)
	f.settle()
	f.graph.lockstep(video)
	f.graph.nextRead("parent missing")
	f.graph.nextRead("parent still missing")
	if got := f.triggers.take(); len(got) != 0 {
		t.Fatalf("the pass was triggered before any publish applied: %+v", got)
	}
	f.graph.unlock()

	f.graph.release()
	if got, want := f.triggered("released"), f.keyframePass(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after release triggered %+v, want %+v", got, want)
	}
	if got := f.graph.refs(video); !reflect.DeepEqual(got, []string{kept}) {
		t.Errorf("final parent lists %v, want only %s", got, kept)
	}
	if want := []string{dropped}; !reflect.DeepEqual(*marked, want) {
		t.Errorf("keyframe_removed marks = %v, want %v (the kept keyframe %s stays live)", *marked, want, kept)
	}
}
