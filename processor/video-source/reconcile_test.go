package videosource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semengine/storage"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	videohandler "github.com/c360studio/semsource/handler/video"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/entitypub/entitypubtest"
	"github.com/c360studio/semsource/internal/rootlifecycle"
	source "github.com/c360studio/semsource/source/vocabulary"
	"github.com/c360studio/semsource/storage/filestore"
)

// recordingStream records every message the publisher puts on the stream
// and hands each to graph, which applies it as graph-ingest would.
type recordingStream struct {
	mu    sync.Mutex
	msgs  [][]byte
	graph *fakeGraph
}

func (r *recordingStream) PublishToStream(ctx context.Context, subject string, data []byte) error {
	return r.PublishToStreamWithMsgID(ctx, subject, data, "")
}

func (r *recordingStream) PublishToStreamWithMsgID(_ context.Context, _ string, data []byte, _ string) error {
	r.mu.Lock()
	r.msgs = append(r.msgs, append([]byte(nil), data...))
	r.mu.Unlock()
	if r.graph != nil {
		r.graph.arrive(data)
	}
	return nil
}

func (r *recordingStream) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.msgs = nil
}

// groupStatements returns, per subject, the sorted group-`source` statements
// recorded since the last reset. Media triples carry no wall-clock value; only
// the keyframe publication stamp is excluded, since it names the publish
// itself and only a publish that starts or continues a keyframe change
// carries it (entity-staleness, D5).
func (r *recordingStream) groupStatements(t *testing.T) map[string][]string {
	t.Helper()
	owned := map[string]bool{}
	for _, p := range graph.OwnedPredicates() {
		owned[p] = true
	}
	r.mu.Lock()
	msgs := append([][]byte(nil), r.msgs...)
	r.mu.Unlock()
	out := map[string][]string{}
	for _, m := range msgs {
		var v any
		if err := json.Unmarshal(m, &v); err != nil {
			t.Fatalf("decode published message: %v", err)
		}
		walkTriples(v, func(subject, predicate string, object any) {
			if owned[predicate] && predicate != source.MediaKeyframePublication {
				out[subject] = append(out[subject], fmt.Sprintf("%s=%v", predicate, object))
			}
		})
	}
	for s := range out {
		sort.Strings(out[s])
	}
	return out
}

func walkTriples(v any, fn func(subject, predicate string, object any)) {
	switch x := v.(type) {
	case map[string]any:
		s, sok := x["subject"].(string)
		p, pok := x["predicate"].(string)
		if sok && pok {
			fn(s, p, x["object"])
		}
		for _, child := range x {
			walkTriples(child, fn)
		}
	case []any:
		for _, child := range x {
			walkTriples(child, fn)
		}
	}
}

// flakyStore fails every Put whose key contains failPart, once one is set.
// Embedding the interface hides any streaming method, so every write is a Put.
type flakyStore struct {
	storage.Store
	mu       sync.Mutex
	failPart string
}

func (s *flakyStore) failing(part string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failPart = part
}

func (s *flakyStore) Put(ctx context.Context, key string, data []byte) error {
	s.mu.Lock()
	fail := s.failPart != "" && strings.Contains(key, s.failPart)
	s.mu.Unlock()
	if fail {
		return errors.New("store down")
	}
	return s.Store.Put(ctx, key, data)
}

type reconcileFixture struct {
	t      *testing.T
	ctx    context.Context
	dir    string
	c      *Component
	stream *recordingStream
	store  *flakyStore
	rec    *entitypubtest.RecordingReconciler
	events <-chan handler.ChangeEvent
	video  []byte
	// triggers records the staleness passes the component requests.
	triggers *triggerRecorder
	// graph is the stand-in for graph-ingest the stream feeds and the
	// component reads its keyframe listings back from.
	graph *fakeGraph
}

func newReconcileFixture(t *testing.T) *reconcileFixture {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	fs, err := filestore.New(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	store := &flakyStore{Store: fs}
	authority := entityid.Authority{Org: "acme", Platform: "test-platform"}
	graphState := newFakeGraph(t)
	stream := &recordingStream{graph: graphState}
	rec := &entitypubtest.RecordingReconciler{}
	pub, err := entitypub.New(stream, logger, entitypub.WithReconcile(rec))
	if err != nil {
		t.Fatal(err)
	}
	pub.Start(ctx)
	t.Cleanup(func() { _ = pub.Stop(context.Background()) })

	dir := t.TempDir()
	c := &Component{
		authority: authority,
		publisher: pub,
		distinct:  entitypub.NewDistinctTracker(),
		logger:    logger,
		handler: videohandler.New(videohandler.WithAuthority(authority),
			videohandler.WithStore(store), videohandler.WithLogger(logger)),
		sourceCfg: &sourceCfg{paths: []string{dir}, watchEnabled: true, keyframeInterval: "1s"},
	}
	triggers := &triggerRecorder{}
	c.lifecycle = rootlifecycle.New(rootlifecycle.Config{
		Instance: "video-source", Org: authority.Org, Paths: []string{dir}, Watching: true,
		System: entityid.SystemSlug, Publish: triggers.publish, Logger: logger, Workers: &c.workers,
	})
	useGraph(c, graphState)
	return &reconcileFixture{
		t: t, ctx: ctx, dir: dir, stream: stream, store: store, rec: rec, c: c, triggers: triggers, graph: graphState,
	}
}

// triggerRecorder records every staleness pass the component requests.
type triggerRecorder struct {
	mu   sync.Mutex
	reqs []graph.LifecycleRunRequest
}

func (r *triggerRecorder) publish(_ context.Context, req graph.LifecycleRunRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, req)
	return nil
}

func (r *triggerRecorder) take() []graph.LifecycleRunRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.reqs
	r.reqs = nil
	return out
}

// writeVideo writes the fixture's video bytes. By default they are bytes
// ffprobe and ffmpeg cannot read, present or not, so the probed metadata is
// the same zero set on every machine and there are no keyframes.
func (f *reconcileFixture) writeVideo(name string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), f.video, 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// useRealVideo swaps in a two-second video ffmpeg can extract keyframes
// from, skipping when ffmpeg is not installed (CI installs it).
func (f *reconcileFixture) useRealVideo() {
	f.t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		f.t.Skip("ffmpeg not available in PATH")
	}
	out := filepath.Join(f.t.TempDir(), "src.mp4")
	cmd := exec.Command("ffmpeg", "-f", "lavfi", "-i", "color=c=red:s=160x120:d=2",
		"-c:v", "libx264", "-preset", "ultrafast", "-y", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		f.t.Fatalf("ffmpeg: %v\n%s", err, b)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		f.t.Fatal(err)
	}
	f.video = data
}

func (f *reconcileFixture) seed() {
	f.t.Helper()
	if err := f.c.ingestOnce(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	f.settle()
}

func (f *reconcileFixture) watch() {
	f.t.Helper()
	events, err := f.c.handler.Watch(f.ctx, f.c.sourceCfg)
	if err != nil || events == nil {
		f.t.Fatalf("start watch: %v", err)
	}
	f.events = events
}

// watchWrite rewrites the file and handles the first watch event that
// carries its entity state.
func (f *reconcileFixture) watchWrite(name string) {
	f.t.Helper()
	f.writeVideo(name)
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev := <-f.events:
			if len(ev.EntityStates) == 0 {
				continue
			}
			f.c.handleChangeEvent(f.ctx, ev)
			f.settle()
			return
		case <-deadline:
			f.t.Fatalf("no watch event for %s", name)
		}
	}
}

func (f *reconcileFixture) settle() {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
	defer cancel()
	if err := f.c.publisher.WaitSettled(ctx); err != nil {
		f.t.Fatalf("publisher did not settle: %v", err)
	}
}

// TestWatchPublishCarriesTheSeedGroupSet is the video-source completeness
// check for the #336 reconcile: a watch republish carries the same
// group-`source` statements the seed published, the storage reference
// included.
// spec: openspec/specs/entity-publish-integrity/spec.md#Requirement: Reconcile is enabled only for handlers proven to publish complete sets
func TestWatchPublishCarriesTheSeedGroupSet(t *testing.T) {
	for name, real := range map[string]bool{"video only": false, "video and keyframes": true} {
		t.Run(name, func(t *testing.T) {
			f := newReconcileFixture(t)
			want := 1
			if real {
				f.useRealVideo()
				want = 2 // at least the video and one keyframe
			}
			f.writeVideo("a.mp4")
			f.seed()
			seeded := f.stream.groupStatements(t)
			f.stream.reset()

			f.watch()
			f.watchWrite("a.mp4")
			watched := f.stream.groupStatements(t)

			if len(watched) < want || len(watched) != len(seeded) {
				t.Fatalf("watch published %d subjects, seed %d; want %d or more, the same", len(watched), len(seeded), want)
			}
			for subject, got := range watched {
				if strings.Join(got, "\n") != strings.Join(seeded[subject], "\n") {
					t.Errorf("%s: watch group set differs from seed\n got: %v\nwant: %v", subject, got, seeded[subject])
				}
				if !hasStorageRef(got) {
					t.Errorf("%s: watch publish carries no storage reference; the fixture is vacuous", subject)
				}
			}
		})
	}
}

// hasStorageRef reports a non-empty storage-ref statement: the video entity
// always carries the predicate, empty when the store write failed, and a
// keyframe omits it.
func hasStorageRef(statements []string) bool {
	for _, s := range statements {
		if strings.HasPrefix(s, source.MediaStorageRef+"=") && s != source.MediaStorageRef+"=" {
			return true
		}
	}
	return false
}

// spec: openspec/specs/entity-publish-integrity/spec.md#Requirement: Reconcile is enabled only for handlers proven to publish complete sets
func TestReconcileOnlyWatchedChangesWithoutStoreFaults(t *testing.T) {
	t.Run("the seed makes no reconcile calls; a watch change reconciles", func(t *testing.T) {
		f := newReconcileFixture(t)
		f.writeVideo("a.mp4")
		f.seed()
		if ids := f.rec.IDs(); len(ids) != 0 {
			t.Fatalf("seed reconciled %v", ids)
		}
		f.watch()
		f.watchWrite("a.mp4")
		if ids := f.rec.IDs(); len(ids) != 1 || !strings.Contains(ids[0], ".media.video.") {
			t.Errorf("watch change reconciled %v, want the video", ids)
		}
	})

	faults := map[string]struct {
		part string
		real bool
	}{
		"video Put fails": {"/original", false},
		// A keyframe's blob key is videos/<SHA-256 of its ID>/keyframe.
		"keyframe Put fails": {"/keyframe", true},
	}
	for name, fault := range faults {
		t.Run(name, func(t *testing.T) {
			f := newReconcileFixture(t)
			if fault.real {
				f.useRealVideo()
			}
			f.writeVideo("a.mp4")
			f.seed()
			f.stream.reset()
			f.watch()
			f.store.failing(fault.part)
			f.watchWrite("a.mp4")
			lacking := 0
			for _, got := range f.stream.groupStatements(t) {
				if !hasStorageRef(got) {
					lacking++
				}
			}
			if lacking == 0 {
				t.Fatal("every faulted publish still carries a storage reference; the fixture is vacuous")
			}
			if ids := f.rec.IDs(); len(ids) != 0 {
				t.Errorf("an event with a failed store write was reconciled: %v", ids)
			}
		})
	}
}
