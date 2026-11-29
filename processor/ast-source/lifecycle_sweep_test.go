package astsource

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// lifecycleRecorder stands in for the NATS lifecycle trigger and records each
// request a sweep or watch event sends.
type lifecycleRecorder struct {
	mu   sync.Mutex
	reqs []graph.LifecycleRunRequest
	fail int // the next fail calls return an error
}

func (r *lifecycleRecorder) send(_ context.Context, req graph.LifecycleRunRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, req)
	if r.fail > 0 {
		r.fail--
		return errors.New("lifecycle trigger unavailable")
	}
	return nil
}

// take returns the requests recorded since the last take.
func (r *lifecycleRecorder) take() []graph.LifecycleRunRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.reqs
	r.reqs = nil
	return out
}

// newSweepFixture seeds a container fixture whose lifecycle trigger is
// recorded. f.reindex joins the trigger goroutine, so take() after it sees
// every request that sweep sent.
func newSweepFixture(t *testing.T) (*foldFixture, *lifecycleRecorder) {
	t.Helper()
	f := newContainerFixture(t)
	rec := &lifecycleRecorder{}
	f.c.lifecycleTrigger = rec.send
	f.seed()
	return f, rec
}

func wantOnePathMissingRun(t *testing.T, f *foldFixture, got []graph.LifecycleRunRequest, after string) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("%s: %d lifecycle runs, want 1", after, len(got))
	}
	if got[0].Reason != graph.LifecycleReasonPathMissing || got[0].RootPath != f.pw.root {
		t.Errorf("%s: run = %+v, want a path_missing run for %s", after, got[0], f.pw.root)
	}
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_FirstAfterBootRunsLifecyclePass(t *testing.T) {
	f, rec := newSweepFixture(t)
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "the first sweep after boot")
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_IdleSweepRunsNoLifecyclePass(t *testing.T) {
	f, rec := newSweepFixture(t)
	f.reindex()
	rec.take()
	f.reindex()
	f.reindex()
	if got := rec.take(); len(got) != 0 {
		t.Errorf("idle sweeps ran %d lifecycle passes, want 0: %+v", len(got), got)
	}
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_FileDeletedOnDiskRunsLifecyclePass(t *testing.T) {
	f, rec := newSweepFixture(t)
	f.reindex()
	f.reindex()
	rec.take()
	// No watch event: the delete is seen only by the sweep's walk.
	if err := os.Remove(filepath.Join(f.root, "a/c/y.ts")); err != nil {
		t.Fatal(err)
	}
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "a sweep after an unwatched delete")
	f.reindex()
	if got := rec.take(); len(got) != 0 {
		t.Errorf("the idle sweep after the delete ran %d passes, want 0", len(got))
	}
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_FileChangedRunsLifecyclePass(t *testing.T) {
	f, rec := newSweepFixture(t)
	f.reindex()
	rec.take()
	f.write("a/c/y.ts", "export function why() {}\nexport function also() {}\n")
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "a sweep after a file change")
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_WatchEventMakesNextSweepRunLifecyclePass(t *testing.T) {
	f, rec := newSweepFixture(t)
	f.reindex()
	rec.take()
	// The watch path records no hash, so the sweep republishes the edited
	// file; TestSweep_WatchRestoreWithSameContentRunsLifecyclePass covers the
	// case where only the watch event can make the pass run.
	f.write("a/c/y.ts", "export function why() {}\nexport function again() {}\n")
	f.watchModify("a/c/y.ts")
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "a sweep after a watch modify")
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_FailedLifecycleTriggerIsRetried(t *testing.T) {
	f, rec := newSweepFixture(t)
	rec.fail = 1
	f.reindex() // the boot pass fails
	rec.take()
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "the sweep after a failed trigger")
	f.reindex()
	if got := rec.take(); len(got) != 0 {
		t.Errorf("the sweep after the successful retry ran %d passes, want 0", len(got))
	}
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestWatchDelete_FailedLifecycleTriggerIsRetriedBySweep(t *testing.T) {
	f, rec := newSweepFixture(t)
	f.c.config.WatchEnabled = true
	f.reindex()
	rec.take()
	rec.fail = 1
	f.c.handleWatchEvent(f.ctx, f.pw, semsourceast.WatchEvent{Operation: semsourceast.OpDelete, Path: "a/c/y.ts"})
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	if got := rec.take(); len(got) != 1 || got[0].Reason != graph.LifecycleReasonFileDeleted {
		t.Fatalf("the watch delete sent %+v, want one file_deleted run", got)
	}
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "the sweep after a failed watch-delete trigger")
}

// breakableParser fails every parse while broken is set.
type breakableParser struct {
	semsourceast.FileParser
	broken atomic.Bool
}

func (p *breakableParser) ParseFile(ctx context.Context, filePath string) (*semsourceast.ParseResult, error) {
	if p.broken.Load() {
		return nil, errors.New("parse failed")
	}
	return p.FileParser.ParseFile(ctx, filePath)
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_DeletedParseFailedFileRunsLifecyclePass(t *testing.T) {
	f := newContainerFixture(t)
	rec := &lifecycleRecorder{}
	f.c.lifecycleTrigger = rec.send
	bp := &breakableParser{FileParser: f.pw.parsers["typescript"]}
	f.pw.parsers["typescript"] = bp
	f.seed() // every file parses and publishes its entities
	f.reindex()
	rec.take()

	bp.broken.Store(true) // every file now fails to parse, keeping its entities
	f.reindex()
	rec.take()
	f.reindex()
	if got := rec.take(); len(got) != 0 {
		t.Fatalf("an idle sweep over unchanged broken files ran %d passes, want 0", len(got))
	}
	// No watch event: the delete is seen only by the sweep's walk.
	if err := os.Remove(filepath.Join(f.root, "a/c/y.ts")); err != nil {
		t.Fatal(err)
	}
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "a sweep after an unwatched delete of a broken file")
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_WatchRestoreWithSameContentRunsLifecyclePass(t *testing.T) {
	f, rec := newSweepFixture(t)
	f.c.config.WatchEnabled = true
	f.reindex()
	rec.take()

	const rel, src = "a/c/y.ts", "export function why() {}\n"
	if err := os.Remove(filepath.Join(f.root, rel)); err != nil {
		t.Fatal(err)
	}
	f.c.handleWatchEvent(f.ctx, f.pw, semsourceast.WatchEvent{Operation: semsourceast.OpDelete, Path: rel})
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	if got := rec.take(); len(got) != 1 || got[0].Reason != graph.LifecycleReasonFileDeleted {
		t.Fatalf("the watch delete sent %+v, want one file_deleted run", got)
	}

	// The same content returns: its hash matches the one recorded, and the
	// watch event puts it back in the file set, so the sweep sees no change.
	f.write(rel, src)
	res, err := f.c.parseFileWithWatcher(f.ctx, f.pw, filepath.Join(f.root, rel))
	if err != nil || res == nil {
		t.Fatalf("parse %s: result=%v err=%v", rel, res, err)
	}
	f.c.handleWatchEvent(f.ctx, f.pw, semsourceast.WatchEvent{Operation: semsourceast.OpCreate, Path: rel, Result: res})
	f.settle()
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "the sweep after a watch restore with the same content")
}

// fakeClock is the lifecycle resync clock under test control.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (k *fakeClock) now() time.Time {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.t
}

func (k *fakeClock) advance(d time.Duration) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.t = k.t.Add(d)
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_IdleSweepResyncsAfterInterval(t *testing.T) {
	f, rec := newSweepFixture(t)
	clock := &fakeClock{t: time.Unix(1_000_000, 0)}
	f.c.now = clock.now
	f.reindex() // the boot pass succeeds at the clock's start
	rec.take()

	clock.advance(lifecycleResyncInterval - time.Second)
	f.reindex()
	if got := rec.take(); len(got) != 0 {
		t.Fatalf("an idle sweep before the resync interval ran %d passes, want 0", len(got))
	}
	clock.advance(time.Second)
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "an idle sweep once the resync interval has elapsed")
	f.reindex()
	if got := rec.take(); len(got) != 0 {
		t.Errorf("the idle sweep right after the resync ran %d passes, want 0", len(got))
	}
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_SameRelativeNameInTwoWatchPathsStaysIdle(t *testing.T) {
	f, rec := newSweepFixture(t)
	f.write("shared.ts", "export function one() {}\n")

	root2 := t.TempDir()
	auth := entityid.Authority{Org: "acme", Platform: "test"}
	parser, err := semsourceast.DefaultRegistry.CreateParser("typescript", auth, "other", root2)
	if err != nil {
		t.Fatalf("create parser: %v", err)
	}
	pw2 := &pathWatcher{
		root:         root2,
		scopedSystem: "other",
		owner:        "ast-source-other",
		config:       WatchPathConfig{Org: "acme", Project: "other"},
		parsers:      map[string]semsourceast.FileParser{"typescript": parser},
		routes:       map[string]string{".ts": "typescript"},
		excludes:     map[string]bool{},
	}
	if err := os.WriteFile(filepath.Join(root2, "shared.ts"), []byte("export function two() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.c.watchers = append(f.c.watchers, pw2)

	f.reindex() // the boot pass of each path
	if got := rec.take(); len(got) != 2 {
		t.Fatalf("the first sweep ran %d passes, want one per watch path", len(got))
	}
	f.reindex()
	if got := rec.take(); len(got) != 0 {
		t.Errorf("an idle sweep over two paths sharing a relative name ran %d passes, want 0: %+v", len(got), got)
	}
}
