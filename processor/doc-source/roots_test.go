package docsource

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/retry"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	dochandler "github.com/c360studio/semsource/handler/doc"
	source "github.com/c360studio/semsource/source/vocabulary"
)

const docBody = "# Guide\n\nSome text about the guide.\n"

// rootsFixture drives a watching doc-source's seed and ticks with a recorded
// staleness service, a manual clock and manual ticks.
type rootsFixture struct {
	*docFixture
	sent  chan graph.LifecycleRunRequest
	ticks chan time.Time

	mu     sync.Mutex
	now    time.Time
	refuse int
	stored map[string]*gtypes.ExactEntity
	err    error
	// listErrs is how many listings the graph still leaves unanswered.
	listErrs int
}

// RequestClassified answers the graph listing a sweep checks first.
func (f *rootsFixture) RequestClassified(context.Context, string, []byte, time.Duration) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErrs > 0 {
		f.listErrs--
		return nil, errors.New("no responders available for request")
	}
	return []byte(`{"entities":[]}`), nil
}

func newRootsFixture(t *testing.T, roots ...string) *rootsFixture {
	t.Helper()
	f := &rootsFixture{docFixture: newDocFixture(t, "", roots...),
		sent: make(chan graph.LifecycleRunRequest, 64), ticks: make(chan time.Time), now: time.Unix(1_000_000, 0)}
	f.c.natsClient = &natsclient.Client{} // never connected: status reports go nowhere
	f.c.graph = f
	f.c.linkLister = f
	f.c.sweepTicks = f.ticks
	f.c.readiness = &retry.Config{MaxAttempts: 1}
	f.c.now = func() time.Time {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.now
	}
	f.c.lifecycleSend = func(_ context.Context, req graph.LifecycleRunRequest) error {
		f.mu.Lock()
		refused := f.refuse > 0
		if refused {
			f.refuse--
		}
		f.mu.Unlock()
		f.sent <- req
		if refused {
			return errors.New("refused")
		}
		return nil
	}
	f.c.markRunning()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = f.c.Stop(ctx)
	})
	return f
}

// ReadAuthoritative serves the stored graph.
func (f *rootsFixture) ReadAuthoritative(_ context.Context, id string) (*gtypes.ExactEntity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	if e, ok := f.stored[id]; ok {
		return e, nil
	}
	return nil, errors.New("entity not found")
}

// store puts a single-file root's document in the graph, owned by owner.
func (f *rootsFixture) store(root, owner string) {
	f.t.Helper()
	id, err := dochandler.DocumentEntityID(f.c.authority, dochandler.SystemSlug("", root), ".")
	if err != nil {
		f.t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stored = map[string]*gtypes.ExactEntity{id: {Entity: &gtypes.EntityState{ID: id, Triples: []message.Triple{
		{Subject: id, Predicate: source.DocFilePath, Object: "."},
		{Subject: id, Predicate: source.EntityLifecycleOwner, Object: owner},
	}}}}
}

func (f *rootsFixture) start() {
	f.t.Helper()
	if err := f.c.runSeed(f.ctx); err != nil {
		f.t.Fatalf("seed: %v", err)
	}
}

// tick runs n whole ticks: the loop takes the one after only when they ended.
func (f *rootsFixture) tick(n int) {
	f.t.Helper()
	for range n + 1 {
		select {
		case f.ticks <- time.Time{}:
		case <-time.After(10 * time.Second):
			f.t.Fatal("the tick loop did not take a tick")
		}
	}
}

func (f *rootsFixture) advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.mu.Unlock()
}

// sweeps waits for one request per root, in any order, and for the roots'
// first sweeps to be over, so the ticks own them.
func (f *rootsFixture) sweeps(roots ...string) {
	f.t.Helper()
	var got []string
	for range roots {
		select {
		case req := <-f.sent:
			if req.Reason != graph.LifecycleReasonPathMissing || req.Deleted != nil || req.Absent != nil {
				f.t.Fatalf("request = %+v, want a plain path_missing sweep", req)
			}
			got = append(got, req.RootPath)
		case <-time.After(10 * time.Second):
			f.t.Fatalf("sweeps = %v, want %v", got, roots)
		}
	}
	want := slices.Clone(roots)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		f.t.Fatalf("swept %v, want %v", got, want)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if !slices.ContainsFunc(roots, func(p string) bool { return !f.sweeping(p) }) {
			return
		}
		if time.Now().After(deadline) {
			f.t.Fatal("a root's first sweep never ended")
		}
	}
}

func (f *rootsFixture) sweeping(root string) bool {
	for _, r := range f.c.roots.roots {
		if r.path == root {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.sweeping
		}
	}
	return false
}

func (f *rootsFixture) quiet(what string) {
	f.t.Helper()
	select {
	case req := <-f.sent:
		f.t.Fatalf("%s sent %+v, want no request", what, req)
	default:
	}
}

func (f *rootsFixture) absent(path string) {
	f.t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		f.t.Fatalf("%s exists (%v); the source must not create a missing root", path, err)
	}
}

// delivered settles the publisher and reports whether it sent any document
// root owns.
func (f *rootsFixture) delivered(root string) bool {
	f.t.Helper()
	if err := f.c.publisher.WaitSettled(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	owner := f.c.lifecycleRoots().Owner(root)
	f.client.mu.Lock()
	defer f.client.mu.Unlock()
	return slices.ContainsFunc(f.client.msgs, func(m []byte) bool { return strings.Contains(string(m), owner) })
}

func mustRemove(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
}

// A request names the system the documents carry, from the root as
// configured, and the absolute root and owner the pass judges by.
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestLifecycleRequestScope(t *testing.T) {
	base := t.TempDir()
	work := filepath.Join(base, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ root, project, system, abs, event string }{
		{"docs", "", "docs", filepath.Join(cwd, "docs"), "docs/a.md"},
		{"docs/guides", "", "docs-guides", filepath.Join(cwd, "docs", "guides"), "docs/guides/a.md"},
		{"../shared/docs", "", "shared-docs", filepath.Join(filepath.Dir(cwd), "shared", "docs"), "../shared/docs/a.md"},
		{"/srv/handbook", "", "handbook", "/srv/handbook", "/srv/handbook/a.md"},
		{"docs/guides", "acme-docs", "acme-docs", filepath.Join(cwd, "docs", "guides"), "docs/guides/a.md"},
	} {
		t.Run(tt.root+tt.project, func(t *testing.T) {
			sent := make(chan graph.LifecycleRunRequest, 4)
			c := &Component{config: Config{Org: "acme", Paths: []string{tt.root}, Project: tt.project, WatchEnabled: true, InstanceName: "doc-x"}}
			c.lifecycleSend = func(_ context.Context, req graph.LifecycleRunRequest) error { sent <- req; return nil }
			c.logger = slog.New(slog.DiscardHandler)
			c.handleChangeEvent(context.Background(), handler.ChangeEvent{Path: tt.event, Operation: handler.OperationDelete})
			if err := c.workers.Wait(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(sent) != 1 {
				t.Fatalf("a delete sent %d requests, want 1", len(sent))
			}
			want := graph.LifecycleRunRequest{Org: "acme", Systems: []string{tt.system}, RootPath: tt.abs,
				Reason: graph.LifecycleReasonFileDeleted, Owner: graph.LifecycleOwner("doc-x", tt.abs)}
			if got := <-sent; !reflect.DeepEqual(got, want) {
				t.Errorf("request = %+v, want %+v", got, want)
			}
		})
	}
}

// The system a request names is the one the handler builds IDs from.
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestLifecycleRequestSystemMatchesPublishedDocuments(t *testing.T) {
	t.Chdir(t.TempDir())
	f := newRootsFixture(t, "docs/guides")
	f.write("docs/guides", "a.md", docBody)
	f.start()
	req := <-f.sent
	states, err := f.c.handler.IngestEntityStates(f.ctx, f.c.sourceCfg, f.c.authority)
	if err != nil || len(states) == 0 {
		t.Fatalf("states = %d, %v", len(states), err)
	}
	for _, st := range states {
		if got := strings.Split(st.ID, ".")[2]; got != "docs-guides" || req.Systems[0] != got {
			t.Errorf("entity %s carries system %s, the request names %v", st.ID, got, req.Systems)
		}
	}
}

// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestCreateAsksForAPassAndModifyDoesNot(t *testing.T) {
	root := t.TempDir()
	f := newRootsFixture(t, root)
	f.write(root, "a.md", docBody)
	states, err := f.c.handler.IngestEntityStates(f.ctx, f.c.sourceCfg, f.c.authority)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		op   handler.ChangeOperation
		want int
	}{{handler.OperationModify, 0}, {handler.OperationCreate, 1}} {
		f.c.handleChangeEvent(f.ctx, handler.ChangeEvent{Path: filepath.Join(root, "a.md"), Operation: tt.op, EntityStates: states})
		if err := f.c.workers.Wait(f.ctx); err != nil {
			t.Fatal(err)
		}
		if len(f.sent) != tt.want {
			t.Fatalf("%s sent %d requests, want %d", tt.op, len(f.sent), tt.want)
		}
	}
	if req := <-f.sent; req.Reason != graph.LifecycleReasonPathMissing {
		t.Errorf("create reason = %s, want path_missing", req.Reason)
	}
}

// Sweeps recur on time alone: the single-file root is not watched and nothing
// changes. Refusals are sent again on the next tick, and an accepted trigger
// does not put the next sweep off.
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestSweepsRecurAndRefusalsAreResent(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "README.md")
	f := newRootsFixture(t, root)
	f.write(base, "README.md", docBody)
	f.start()
	f.sweeps(root)
	f.tick(1)
	f.quiet("a tick after the first sweep")

	f.advance(2*time.Hour - time.Second)
	f.c.triggerForPath(f.ctx, root, graph.LifecycleReasonFileDeleted)
	if req := <-f.sent; req.Reason != graph.LifecycleReasonFileDeleted {
		t.Fatalf("trigger = %+v", req)
	}
	f.tick(1)
	f.quiet("a tick before two hours")
	f.advance(time.Second)
	f.tick(1)
	f.sweeps(root)

	// Two refused sweeps in a row, each sent again by the next tick.
	f.advance(2 * time.Hour)
	f.mu.Lock()
	f.refuse = 2
	f.mu.Unlock()
	f.tick(3)
	f.sweeps(root, root, root)
	f.tick(1)
	f.quiet("a tick after the accepted resend")

	f.mu.Lock()
	f.refuse = 1
	f.mu.Unlock()
	f.c.triggerForPath(f.ctx, root, graph.LifecycleReasonFileDeleted)
	<-f.sent
	for deadline := time.Now().Add(10 * time.Second); !f.c.roots.roots[0].due(f.c.clock()); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("a refused trigger did not make its root due")
		}
	}
	f.tick(1)
	f.sweeps(root)
}

// A sweep is not sent into a graph that cannot list yet, where its pass would
// be accepted and fail: the next tick sends it.
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestSweepWaitsForTheGraphToAnswer(t *testing.T) {
	root := t.TempDir()
	f := newRootsFixture(t, root)
	f.write(root, "a.md", docBody)
	f.listErrs = 1000
	f.start()
	for deadline := time.Now().Add(10 * time.Second); !f.sweeping(root); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the first sweep never ended")
		}
	}
	f.tick(2)
	f.quiet("a sweep with no graph to list")
	f.mu.Lock()
	f.listErrs = 0
	f.mu.Unlock()
	f.tick(1)
	f.sweeps(root)
}

// A missing directory holds nothing back, is never created or swept, and is
// picked up when it appears.
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestMissingDirectoryDoesNotHoldBackItsSibling(t *testing.T) {
	base := t.TempDir()
	docs, guides := filepath.Join(base, "docs"), filepath.Join(base, "guides")
	f := newRootsFixture(t, guides, docs)
	f.write(docs, "a.md", docBody)
	f.start()
	f.sweeps(docs)
	if !f.delivered(docs) || f.delivered(guides) {
		t.Fatal("want docs indexed and guides not")
	}
	f.tick(2)
	f.quiet("a tick with guides missing")
	f.absent(guides)
	if got := f.c.currentPhase(); got != "ingesting" {
		t.Errorf("phase with a root missing = %s, want ingesting", got)
	}
	if e := f.c.seed.LastError(); e == nil || !strings.Contains(e.Message, guides) {
		t.Errorf("last error = %+v, want one naming %s", e, guides)
	}
	// docs is watched meanwhile.
	f.write(docs, "b.md", docBody)
	f.sweeps(docs)

	f.write(guides, "g.md", docBody)
	f.tick(1)
	f.sweeps(guides)
	if !f.delivered(guides) {
		t.Error("guides came back and was not indexed")
	}
	if got, e := f.c.currentPhase(), f.c.seed.LastError(); got != "watching" || e != nil {
		t.Errorf("phase, error after recovery = %s, %+v, want watching, none", got, e)
	}
	f.write(guides, "h.md", docBody)
	f.sweeps(guides)
}

// A root that vanishes between its index and its watch is left absent, as
// neither a directory nor a file put back, and recovers on return.
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestRootVanishingBeforeItsWatchIsNotRecreated(t *testing.T) {
	for _, name := range []string{"guides", "README.md"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			docs, gone := filepath.Join(base, "docs"), filepath.Join(base, name)
			restore := func(f *rootsFixture) {
				if name == "README.md" {
					f.write(base, name, docBody)
				} else {
					f.write(gone, "g.md", docBody)
				}
			}
			f := newRootsFixture(t, gone, docs)
			f.write(docs, "a.md", docBody)
			restore(f)
			f.c.beforeWatch = func(root string) {
				if root == gone {
					mustRemove(t, gone)
				}
			}
			f.start()
			f.sweeps(docs)
			if !f.delivered(gone) {
				t.Fatal("the vanishing root was never indexed; the fixture is vacuous")
			}
			f.tick(2)
			f.quiet("a tick with the root gone")
			f.absent(gone)
			f.write(docs, "b.md", docBody)
			f.sweeps(docs)

			// The tick loop is idle after tick(), so the hook can change.
			f.c.beforeWatch = nil
			restore(f)
			f.tick(1)
			f.sweeps(gone)
		})
	}
}

// A watched directory found missing, or replaced by another, is indexed and
// watched again on return.
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestDirectoryLostWhileWatchingRecovers(t *testing.T) {
	for _, seenMissing := range []bool{true, false} {
		base := t.TempDir()
		docs := filepath.Join(base, "docs")
		f := newRootsFixture(t, docs)
		f.write(docs, "a.md", docBody)
		f.start()
		f.sweeps(docs)

		// Renamed away, so no file event asks for a pass and the old
		// directory keeps its identity.
		if err := os.Rename(docs, filepath.Join(base, "old")); err != nil {
			t.Fatal(err)
		}
		if seenMissing {
			f.advance(3 * time.Hour)
			f.tick(2)
			f.quiet("a tick with the directory missing")
			f.absent(docs)
		}
		f.write(docs, "n.md", docBody)
		f.tick(1)
		f.sweeps(docs)
		f.write(docs, "later.md", docBody)
		f.sweeps(docs)
	}
}

// After a restart, a missing root counts as deleted only when the graph holds
// this root's own single-file document and its directory is there.
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestMissingSingleFileRootAfterRestart(t *testing.T) {
	setup := func(t *testing.T) (f *rootsFixture, readme, docs, owner string) {
		base := t.TempDir()
		readme, docs = filepath.Join(base, "pkg", "README.md"), filepath.Join(base, "docs")
		f = newRootsFixture(t, readme, docs)
		f.write(docs, "a.md", docBody)
		if err := os.Mkdir(filepath.Dir(readme), 0o755); err != nil {
			t.Fatal(err)
		}
		return f, readme, docs, graph.LifecycleOwner("doc-source", readme)
	}
	t.Run("deleted", func(t *testing.T) {
		f, readme, docs, owner := setup(t)
		f.store(readme, owner)
		f.start()
		f.sweeps(readme, docs)
		f.tick(1)
		f.quiet("a tick after the sweeps")
		f.absent(readme)
		if got, e := f.c.currentPhase(), f.c.seed.LastError(); got != "watching" || e != nil {
			t.Errorf("phase, error = %s, %+v, want watching, none", got, e)
		}
		f.advance(2 * time.Hour)
		f.tick(1)
		f.sweeps(readme, docs)
		f.write(filepath.Dir(readme), "README.md", docBody)
		f.tick(1)
		f.sweeps(readme)
		if !f.delivered(readme) {
			t.Error("README.md came back and was not indexed")
		}
	})
	for name, spoil := range map[string]func(f *rootsFixture, readme, owner string){
		"unknown to the graph": func(*rootsFixture, string, string) {},
		"another root's owner": func(f *rootsFixture, readme, _ string) { f.store(readme, "doc-source:/elsewhere") },
		"missing parent": func(f *rootsFixture, readme, owner string) {
			f.store(readme, owner)
			mustRemove(f.t, filepath.Dir(readme))
		},
		"failed read": func(f *rootsFixture, readme, owner string) {
			f.store(readme, owner)
			f.err = errors.New("graph unavailable")
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, readme, docs, owner := setup(t)
			spoil(f, readme, owner)
			f.start()
			f.sweeps(docs)
			f.tick(2)
			f.quiet("a tick with the root unavailable")
			if got := f.c.currentPhase(); got != "ingesting" {
				t.Errorf("phase = %s, want ingesting", got)
			}
		})
	}
}

// A watch that fails on a root that exists leaves its sweeps running.
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestFailedWatchStillSweeps(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads a directory without permission")
	}
	root := t.TempDir()
	f := newRootsFixture(t, root)
	f.write(root, "a.md", docBody)
	locked := filepath.Join(root, "locked")
	f.c.beforeWatch = func(string) {
		if err := os.Mkdir(locked, 0o000); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	f.start()
	f.sweeps(root)
	if f.c.roots.roots[0].stopWatch != nil {
		t.Fatal("the root is watched; the fixture is vacuous")
	}
	f.advance(2 * time.Hour)
	f.tick(1)
	f.sweeps(root)
}

// A watch:false source still waits for every root and marks nothing.
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestFrozenSourceSweepsNothing(t *testing.T) {
	base := t.TempDir()
	docs := filepath.Join(base, "docs")
	f := newRootsFixture(t, docs)
	f.c.config.WatchEnabled, f.c.sourceCfg.watchEnabled = false, false
	f.write(docs, "a.md", docBody)
	f.start()
	for _, op := range []handler.ChangeOperation{handler.OperationDelete, handler.OperationCreate} {
		f.c.handleChangeEvent(f.ctx, handler.ChangeEvent{Path: filepath.Join(docs, "a.md"), Operation: op})
	}
	if err := f.c.workers.Wait(f.ctx); err != nil {
		t.Fatal(err)
	}
	f.quiet("a frozen source")
	if f.c.roots != nil {
		t.Error("a frozen source has sweep state")
	}
}

// Stop cancels a held request and joins the ticks within its context.
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestStopDuringAHeldSweep(t *testing.T) {
	root := t.TempDir()
	f := newRootsFixture(t, root)
	f.write(root, "a.md", docBody)
	held := make(chan struct{})
	f.c.lifecycleSend = func(ctx context.Context, _ graph.LifecycleRunRequest) error {
		close(held)
		<-ctx.Done()
		return ctx.Err()
	}
	f.start()
	<-held
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := f.c.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if f.c.lifecycleFailing.Active() {
		t.Error("a request cancelled by Stop was reported as a failing one")
	}
}
