package rootlifecycle

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/workerjoin"
	source "github.com/c360studio/semsource/source/vocabulary"
)

type recorder struct {
	mu   sync.Mutex
	reqs []graph.LifecycleRunRequest
	err  error
}

func (r *recorder) publish(_ context.Context, req graph.LifecycleRunRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, req)
	return r.err
}

func (r *recorder) requests() []graph.LifecycleRunRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]graph.LifecycleRunRequest(nil), r.reqs...)
}

func newRoots(paths []string, watching bool, rec *recorder, workers *workerjoin.Group) *Roots {
	return New(Config{
		Instance: "image-source", Org: "acme", Paths: paths, Watching: watching,
		System: entityid.SystemSlug, Publish: rec.publish,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Workers: workers,
	})
}

// 1c27cbdd3d89 = first 12 hex of sha256("/workspace/photos").
const photosOwner = "image-source/1c27cbdd3d89"

// spec: entity-staleness / Media entities go stale with their file
func TestRequestScopesThePassToOneRoot(t *testing.T) {
	r := newRoots(nil, true, &recorder{}, &workerjoin.Group{})
	got := r.Request("/workspace/photos", graph.LifecycleReasonFileDeleted)
	want := graph.LifecycleRunRequest{
		Org: "acme", Systems: []string{"photos"}, RootPath: "/workspace/photos",
		Reason: graph.LifecycleReasonFileDeleted, Owner: photosOwner,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Request = %+v, want %+v", got, want)
	}
}

// spec: entity-staleness / Media entities go stale with their file
func TestStampAppendsTheRootOwner(t *testing.T) {
	r := newRoots(nil, true, &recorder{}, &workerjoin.Group{})
	state := &handler.EntityState{ID: "acme.p.photos.media.image.a", Root: "/workspace/photos"}
	r.Stamp(state)
	if len(state.Triples) != 1 || state.Triples[0].Predicate != source.EntityLifecycleOwner ||
		state.Triples[0].Object != photosOwner || state.Triples[0].Subject != state.ID {
		t.Errorf("stamped %+v, want one owner fact %s", state.Triples, photosOwner)
	}
	rootless := &handler.EntityState{ID: "x"}
	r.Stamp(rootless)
	if len(rootless.Triples) != 0 {
		t.Errorf("a rootless state was stamped: %+v", rootless.Triples)
	}
}

// spec: entity-staleness / Media entities go stale with their file
func TestRootsForPath(t *testing.T) {
	r := newRoots([]string{"/workspace/photos", "/workspace/art", "/workspace/photos"}, true, &recorder{}, &workerjoin.Group{})
	for _, tc := range []struct {
		path string
		want []string
	}{
		{"/workspace/photos/img/a.png", []string{"/workspace/photos"}},
		{"/workspace/art/b.png", []string{"/workspace/art"}},
		{"/workspace/photos-extra/a.png", nil},
		{filepath.Join("/elsewhere", "a.png"), nil},
	} {
		if got := r.RootsFor(tc.path); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("RootsFor(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

// A watch:false source is a frozen snapshot that never goes stale, so its
// seed sweeps nothing; a watching source sweeps every root.
// spec: entity-staleness / Media entities go stale with their file
func TestSweepOnlyWhenWatching(t *testing.T) {
	paths := []string{"/workspace/photos", "/workspace/art"}
	frozen := &recorder{}
	newRoots(paths, false, frozen, &workerjoin.Group{}).Sweep(context.Background())
	if got := frozen.requests(); len(got) != 0 {
		t.Errorf("watch:false seed swept %v", got)
	}
	watching := &recorder{}
	newRoots(paths, true, watching, &workerjoin.Group{}).Sweep(context.Background())
	var swept []string
	for _, req := range watching.requests() {
		if req.Reason != graph.LifecycleReasonPathMissing {
			t.Errorf("sweep reason = %q, want %q", req.Reason, graph.LifecycleReasonPathMissing)
		}
		swept = append(swept, req.RootPath)
	}
	if !reflect.DeepEqual(swept, paths) {
		t.Errorf("watching seed swept %v, want %v", swept, paths)
	}
}

// spec: entity-staleness / Media entities go stale with their file
func TestTriggerForRunsThePassForTheContainingRoot(t *testing.T) {
	rec := &recorder{err: errors.New("no responder")}
	var workers workerjoin.Group
	r := newRoots([]string{"/workspace/photos", "/workspace/art"}, true, rec, &workers)
	r.TriggerFor(context.Background(), "/workspace/photos/img/a.png")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := workers.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	got := rec.requests()
	if len(got) != 1 || got[0].RootPath != "/workspace/photos" || got[0].Reason != graph.LifecycleReasonFileDeleted {
		t.Errorf("triggered %+v, want one file_deleted pass for /workspace/photos", got)
	}
}
