package astsource

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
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
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	wantOnePathMissingRun(t, f, rec.take(), "a watch modify (#458 D2)")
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
	// The request names the path the watcher saw deleted (#458 round 2,
	// finding 3), so the pass can honour it over an earlier path_missing.
	if got := rec.take(); len(got) != 1 || got[0].Reason != graph.LifecycleReasonFileDeleted || !slices.Equal(got[0].Deleted, []string{"a/c/y.ts"}) {
		t.Fatalf("the watch delete sent %+v, want one file_deleted run naming a/c/y.ts", got)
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
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	wantOnePathMissingRun(t, f, rec.take(), "a watch create (#458 D2)")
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

// blockedResponder holds the first lifecycle request it receives until
// release is called, answering it with err, and records every request.
type blockedResponder struct {
	rec     *lifecycleRecorder
	entered chan struct{}
	release chan error
	first   atomic.Bool
}

func newBlockedResponder(f *foldFixture, rec *lifecycleRecorder) *blockedResponder {
	b := &blockedResponder{rec: rec, entered: make(chan struct{}), release: make(chan error, 1)}
	f.c.lifecycleTrigger = func(ctx context.Context, req graph.LifecycleRunRequest) error {
		if b.first.CompareAndSwap(false, true) {
			_ = b.rec.send(ctx, req)
			close(b.entered)
			return <-b.release
		}
		return b.rec.send(ctx, req)
	}
	return b
}

// dueResyncInFlight seeds a sweep fixture whose resync is due, then runs one
// sweep whose pass is held by a blocked responder, and returns once that
// request has been received.
func dueResyncInFlight(t *testing.T) (*foldFixture, *lifecycleRecorder, *blockedResponder, *fakeClock) {
	t.Helper()
	f, rec := newSweepFixture(t)
	clock := &fakeClock{t: time.Unix(1_000_000, 0)}
	f.c.now = clock.now
	f.reindex() // the boot pass succeeds
	rec.take()
	clock.advance(lifecycleResyncInterval)
	b := newBlockedResponder(f, rec)
	f.c.performFullIndex(f.ctx) // the due resync's request is now pending
	select {
	case <-b.entered:
	case <-time.After(10 * time.Second): // a bound on a missed send, not a sync point
		t.Fatal("the due resync sent no request")
	}
	return f, rec, b, clock
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_InFlightResyncIsCoalesced(t *testing.T) {
	// #446: a sweep interval shorter than the trigger timeout ticks again
	// while the resync is pending; that tick must send nothing.
	f, rec, b, _ := dueResyncInFlight(t)
	f.c.performFullIndex(f.ctx)
	f.c.performFullIndex(f.ctx)
	b.release <- nil
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	wantOnePathMissingRun(t, f, rec.take(), "a due resync and two sweeps while it was pending")
	f.reindex()
	if got := rec.take(); len(got) != 0 {
		t.Errorf("the idle sweep after the resync was answered ran %d passes, want 0", len(got))
	}
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_InFlightResyncFailureIsRetried(t *testing.T) {
	f, rec, b, _ := dueResyncInFlight(t)
	f.c.performFullIndex(f.ctx) // coalesced
	b.release <- errors.New("no responder")
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	rec.take()
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "the sweep after the pending resync failed")
}

// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_ChangeWhileResyncInFlightRunsNextPass(t *testing.T) {
	// The pending pass may have read the graph before the change, so the
	// change seen by a coalesced sweep still owes a pass after the reply.
	f, rec, b, _ := dueResyncInFlight(t)
	if err := os.Remove(filepath.Join(f.root, "a/c/y.ts")); err != nil {
		t.Fatal(err)
	}
	f.c.performFullIndex(f.ctx) // sees the delete, but is coalesced
	b.release <- nil
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.settle()
	if got := rec.take(); len(got) != 1 {
		t.Fatalf("passes while the resync was pending = %d, want 1", len(got))
	}
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "the sweep after a change seen while the resync was pending")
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

// holdPublishes makes every publish wait until the returned release is
// called, and returns a channel closed once the first publish is held.
func holdPublishes(t *testing.T, f *foldFixture) (entered <-chan struct{}, release func()) {
	t.Helper()
	gate, in := make(chan struct{}), make(chan struct{})
	f.client.mu.Lock()
	f.client.gate, f.client.entered = gate, in
	f.client.mu.Unlock()
	var once sync.Once
	release = func() { once.Do(func() { close(gate) }) }
	t.Cleanup(release)
	return in, release
}

// settledRecorder wraps rec so each request also records whether the
// publisher had settled when it was sent.
func settledRecorder(f *foldFixture, rec *lifecycleRecorder) *[]bool {
	var settled []bool
	f.c.lifecycleTrigger = func(ctx context.Context, req graph.LifecycleRunRequest) error {
		done, cancel := context.WithCancel(ctx)
		cancel()
		settled = append(settled, f.c.publisher.WaitSettled(done) == nil)
		return rec.send(ctx, req)
	}
	return &settled
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestWatchEdit_PassWaitsForPublicationToSettle(t *testing.T) {
	// #458 D2 (review round 2, finding 2): a watched edit is judged without a
	// sweep, and only once the publisher has published what it accepted,
	// however long that takes.
	f, rec := newSweepFixture(t)
	f.c.config.WatchEnabled = true
	settled := settledRecorder(f, rec)
	entered, release := holdPublishes(t, f)

	f.write("a/c/y.ts", "export function why() {}\nexport function more() {}\n")
	f.watchModify("a/c/y.ts")
	<-entered
	if got := rec.take(); len(got) != 0 {
		t.Fatalf("a pass was sent while publication was held: %+v", got)
	}
	release()
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	wantOnePathMissingRun(t, f, rec.take(), "a watch modify once publication settled")

	// The waiter is free again: the next edit gets its own pass.
	f.write("a/c/y.ts", "export function why() {}\n")
	f.watchModify("a/c/y.ts")
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	wantOnePathMissingRun(t, f, rec.take(), "a second watch modify")
	if !slices.Equal(*settled, []bool{true, true}) {
		t.Errorf("settled when sent = %v, want [true true]", *settled)
	}
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestWatchEdit_EditDuringASendGetsItsOwnPass(t *testing.T) {
	// The waiter's dirty-flag retake: an edit that settles while the previous
	// pass is still being sent finds the waiter set, so the waiter must take
	// it after the send rather than leave it to the recovery tick (component
	// specialist on PR #594 round 2).
	f, rec := newSweepFixture(t)
	f.c.config.WatchEnabled = true
	inSend, hold := make(chan struct{}), make(chan struct{})
	first := true // read and written only by the single waiter
	f.c.lifecycleTrigger = func(ctx context.Context, req graph.LifecycleRunRequest) error {
		if first {
			first = false
			close(inSend)
			<-hold
		}
		return rec.send(ctx, req)
	}
	f.write("a/c/y.ts", "export function why() {}\nexport function more() {}\n")
	f.watchModify("a/c/y.ts")
	<-inSend
	f.write("a/c/y.ts", "export function why() {}\n")
	f.watchModify("a/c/y.ts")
	close(hold)
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	if got := rec.take(); len(got) != 2 {
		t.Fatalf("passes = %d, want 2 (the second edit settled while the first pass was being sent)", len(got))
	}
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestWatchEdit_CancelledWatchWithIdlePublisherSendsNothing(t *testing.T) {
	f, rec := newSweepFixture(t)
	f.c.config.WatchEnabled = true
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	f.c.triggerLifecycleAfterSettle(ctx, f.pw)
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	if got := rec.take(); len(got) != 0 {
		t.Errorf("an ended watch sent %+v, want nothing", got)
	}
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestWatchEdit_PendingPassEndsWithTheWatch(t *testing.T) {
	// Stop cancels the watch context: a pass still waiting for publication is
	// dropped, not sent, and its worker joins.
	f, rec := newSweepFixture(t)
	f.c.config.WatchEnabled = true
	entered, release := holdPublishes(t, f)
	watchCtx, stop := context.WithCancel(f.ctx)

	f.write("a/c/y.ts", "export function why() {}\nexport function more() {}\n")
	res, err := f.c.parseFileWithWatcher(watchCtx, f.pw, filepath.Join(f.root, "a/c/y.ts"))
	if err != nil || res == nil {
		t.Fatalf("parse: result=%v err=%v", res, err)
	}
	f.c.handleWatchEvent(watchCtx, f.pw, semsourceast.WatchEvent{Operation: semsourceast.OpModify, Path: "a/c/y.ts", Result: res})
	<-entered
	stop()
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatalf("the waiting worker did not join after the watch ended: %v", err)
	}
	if got := rec.take(); len(got) != 0 {
		t.Errorf("a cancelled watch sent %+v, want no pass", got)
	}
	release()
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestLifecycleRecovery_RunsAPassEveryTick(t *testing.T) {
	// #458 D2: while watching, every recovery tick runs the pass for every
	// watch path, with no due check that could skip one and stretch the
	// bound past lifecycleResyncInterval.
	f, rec := newSweepFixture(t)
	ctx, cancel := context.WithCancel(f.ctx)
	ticks := make(chan time.Time)
	done := make(chan struct{})
	go func() {
		f.c.runLifecycleRecovery(ctx, ticks)
		close(done)
	}()
	ticks <- time.Unix(0, 0)
	ticks <- time.Unix(0, 0) // accepted only once the first tick was handled
	cancel()
	<-done
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	got := rec.take()
	if len(got) != 2 {
		t.Fatalf("two ticks ran %d passes, want 2: %+v", len(got), got)
	}
	for _, req := range got {
		if req.Reason != graph.LifecycleReasonPathMissing || req.RootPath != f.pw.root {
			t.Errorf("recovery run = %+v, want a path_missing run for %s", req, f.pw.root)
		}
	}
}

// markBoundary makes dir (root-relative) the root of its own git working tree,
// as a submodule init or a clone into the tree does.
func markBoundary(t *testing.T, f *foldFixture, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.root, dir, ".git"), []byte("gitdir: ../.git/modules/c\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A nested repository that appears over indexed files drops them from the
// walk and from watch events; a later delete of one is still a change, since
// its entities carry this root's owner fact (#445).
//
// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_DeleteUnderLateNestedBoundaryRunsLifecyclePass(t *testing.T) {
	f, rec := newSweepFixture(t)
	f.reindex()
	rec.take()
	markBoundary(t, f, "a/c")
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "the sweep that sees the boundary appear")
	f.reindex()
	if got := rec.take(); len(got) != 0 {
		t.Fatalf("the idle sweep after the boundary appeared ran %d passes, want 0", len(got))
	}
	// No watch event: fsnotify events under a boundary are dropped.
	if err := os.Remove(filepath.Join(f.root, "a/c/y.ts")); err != nil {
		t.Fatal(err)
	}
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "a sweep after a delete under the late boundary")
	f.reindex()
	if got := rec.take(); len(got) != 0 {
		t.Errorf("the idle sweep after that delete ran %d passes, want 0", len(got))
	}
}

// A boundary present from boot was never indexed by this root, so neither
// idle sweeps nor a delete inside it run a pass (the #438 idle cost).
//
// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_PermanentNestedBoundaryStaysIdle(t *testing.T) {
	f := newContainerFixture(t)
	markBoundary(t, f, "a/c")
	rec := &lifecycleRecorder{}
	f.c.lifecycleTrigger = rec.send
	f.seed()
	f.reindex()
	wantOnePathMissingRun(t, f, rec.take(), "the first sweep after boot")
	f.reindex()
	if err := os.Remove(filepath.Join(f.root, "a/c/y.ts")); err != nil {
		t.Fatal(err)
	}
	f.reindex()
	if got := rec.take(); len(got) != 0 {
		t.Errorf("sweeps of a root with a permanent boundary ran %d passes, want 0: %+v", len(got), got)
	}
}

// A file under a late boundary can also go without being unlinked: a checkout
// inside the nested repository replaces its directory with a same-named file
// (the probe gets ENOTDIR), or a link's target disappears. The lifecycle pass
// follows links and sees both as gone, so each is a change (#445 round 1).
//
// spec: openspec/specs/entity-staleness/spec.md#Requirement: Stale facts are distinguishable from live facts
func TestSweep_TargetLossUnderLateNestedBoundaryRunsLifecyclePass(t *testing.T) {
	for _, tc := range []struct {
		name    string
		indexed string // root-relative path indexed before the boundary
		setup   func(f *foldFixture)
		remove  func(f *foldFixture)
	}{
		{
			name:    "directory replaced by a file",
			indexed: "a/c/d/z.ts",
			setup:   func(f *foldFixture) { f.write("a/c/d/z.ts", "export function zed() {}\n") },
			remove: func(f *foldFixture) {
				if err := os.RemoveAll(filepath.Join(f.root, "a/c/d")); err != nil {
					t.Fatal(err)
				}
				f.write("a/c/d", "#!/bin/sh\n")
			},
		},
		{
			name:    "link target removed",
			indexed: "a/c/l.ts",
			setup: func(f *foldFixture) {
				f.write("gen/l.ts.in", "export function linked() {}\n")
				if err := os.Symlink("../../gen/l.ts.in", filepath.Join(f.root, "a/c/l.ts")); err != nil {
					t.Fatal(err)
				}
			},
			remove: func(f *foldFixture) {
				if err := os.Remove(filepath.Join(f.root, "gen/l.ts.in")); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newContainerFixture(t)
			tc.setup(f)
			rec := &lifecycleRecorder{}
			f.c.lifecycleTrigger = rec.send
			f.seed()
			f.pw.filesMu.Lock()
			_, indexed := f.pw.files[tc.indexed]
			f.pw.filesMu.Unlock()
			if !indexed {
				t.Fatalf("%s was not indexed before the boundary appeared", tc.indexed)
			}
			f.reindex()
			rec.take()
			markBoundary(t, f, "a/c")
			f.reindex()
			wantOnePathMissingRun(t, f, rec.take(), "the sweep that sees the boundary appear")
			f.reindex()
			if got := rec.take(); len(got) != 0 {
				t.Fatalf("the idle sweep after the boundary appeared ran %d passes, want 0", len(got))
			}
			tc.remove(f)
			f.reindex()
			wantOnePathMissingRun(t, f, rec.take(), "a sweep after "+tc.name)
			f.reindex()
			if got := rec.take(); len(got) != 0 {
				t.Errorf("the idle sweep after %s ran %d passes, want 0", tc.name, len(got))
			}
		})
	}
}
