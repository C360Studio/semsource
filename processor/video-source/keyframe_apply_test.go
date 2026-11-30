package videosource

import (
	"context"
	"encoding/json"
	"errors"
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
