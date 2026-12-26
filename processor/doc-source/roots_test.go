package docsource

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/retry"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	dochandler "github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/testutil"
	source "github.com/c360studio/semsource/source/vocabulary"
)

const docBody = "# Guide\n\nSome text about the guide.\n"

// rootsFixture drives a watching doc-source's seed and ticks with a recorded
// staleness service, a manual clock and manual ticks.
type rootsFixture struct {
	*docFixture
	sent chan graph.LifecycleRunRequest
	// ticks holds each root's sender ticker, and "" the availability loop's;
	// ticked reports the end of each tick's work.
	ticks  map[string]chan time.Time
	ticked map[string]chan struct{}
	// onList and onRead run inside the graph's listing and exact read.
	onList, onRead func()

	mu     sync.Mutex
	now    time.Time
	refuse int
	stored map[string]*gtypes.ExactEntity
	err    error
	// listErrs is how many listings the graph still leaves unanswered.
	listErrs int
	// listTimeout is the time the last listing was given.
	listTimeout time.Duration
}

// RequestClassified answers the graph listing a sweep checks first, and a
// listing of a system's stored entities.
func (f *rootsFixture) RequestClassified(_ context.Context, _ string, data []byte, timeout time.Duration) ([]byte, error) {
	f.mu.Lock()
	f.listTimeout = timeout
	f.mu.Unlock()
	f.run(&f.onList)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErrs > 0 {
		f.listErrs--
		return nil, errors.New("no responders available for request")
	}
	var req gtypes.PrefixQueryRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	resp := gtypes.PrefixQueryResponse{Entities: []gtypes.EntityState{}}
	if strings.Count(req.Prefix, ".") == 2 { // a system, not the whole deployment
		for id, e := range f.stored {
			if strings.HasPrefix(id, req.Prefix+".") {
				resp.Entities = append(resp.Entities, *e.Entity)
			}
		}
	}
	resp.Total = len(resp.Entities)
	return json.Marshal(resp)
}

func newRootsFixture(t *testing.T, roots ...string) *rootsFixture {
	t.Helper()
	f := &rootsFixture{docFixture: newDocFixture(t, "", roots...),
		sent: make(chan graph.LifecycleRunRequest, 64), ticks: map[string]chan time.Time{"": make(chan time.Time)}, now: time.Unix(1_000_000, 0)}
	f.ticked = map[string]chan struct{}{"": make(chan struct{}, 64)}
	for _, root := range roots {
		f.ticks[root], f.ticked[root] = make(chan time.Time), make(chan struct{}, 64)
	}
	f.c.afterTick = func(loop string) { f.ticked[loop] <- struct{}{} }
	f.c.natsClient = &natsclient.Client{} // never connected: status reports go nowhere
	f.c.graph = f
	f.c.linkLister = f
	f.c.sweepTicks = func(root string) <-chan time.Time { return f.ticks[root] }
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

// during sets what runs inside a listing or an exact read; nil clears it.
func (f *rootsFixture) during(hook *func(), fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	*hook = fn
}

func (f *rootsFixture) run(hook *func()) {
	f.mu.Lock()
	fn := *hook
	f.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// ReadAuthoritative serves the stored graph.
func (f *rootsFixture) ReadAuthoritative(_ context.Context, id string) (*gtypes.ExactEntity, error) {
	f.run(&f.onRead)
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

// store puts a single-file root's document in the graph, owned by owner, in
// place of anything stored before.
func (f *rootsFixture) store(root, owner string) {
	f.t.Helper()
	f.mu.Lock()
	f.stored = nil
	f.mu.Unlock()
	f.storeDoc(root, ".", owner, false)
}

// storeDoc adds root's document at path to the graph, owned by owner and
// carrying the staleness marker when stale.
func (f *rootsFixture) storeDoc(root, path, owner string, stale bool) {
	f.t.Helper()
	id, err := dochandler.DocumentEntityID(f.c.authority, dochandler.SystemSlug("", root), path)
	if err != nil {
		f.t.Fatal(err)
	}
	triples := []message.Triple{
		{Subject: id, Predicate: source.DocFilePath, Object: path},
		{Subject: id, Predicate: source.EntityLifecycleOwner, Object: owner},
	}
	if stale {
		triples = append(triples, message.Triple{Subject: id, Predicate: source.EntityLifecycleStale, Object: graph.LifecycleReasonPathMissing})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stored == nil {
		f.stored = map[string]*gtypes.ExactEntity{}
	}
	f.stored[id] = &gtypes.ExactEntity{Entity: &gtypes.EntityState{ID: id, Triples: triples}}
}

func (f *rootsFixture) start() {
	f.t.Helper()
	if err := f.c.runSeed(f.ctx); err != nil {
		f.t.Fatalf("seed: %v", err)
	}
}

// tick runs n whole ticks of the availability loop, then of every sender.
func (f *rootsFixture) tick(n int) {
	f.t.Helper()
	f.tickOne("", n)
	for _, root := range f.roots {
		f.tickOne(root, n)
	}
}

// tickOne runs exactly n ticks of one loop, to the end of their work.
func (f *rootsFixture) tickOne(loop string, n int) {
	f.t.Helper()
	for range n {
		select {
		case f.ticks[loop] <- time.Time{}:
		case <-time.After(10 * time.Second):
			f.t.Fatalf("loop %q did not take a tick", loop)
		}
		select {
		case <-f.ticked[loop]:
		case <-time.After(10 * time.Second):
			f.t.Fatalf("loop %q did not finish a tick", loop)
		}
	}
}

func (f *rootsFixture) advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.mu.Unlock()
}

// sweeps waits for one request per root, in any order.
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
	f.c.trigger(f.ctx, root, graph.LifecycleReasonFileDeleted)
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
	f.c.trigger(f.ctx, root, graph.LifecycleReasonFileDeleted)
	<-f.sent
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
	asked := make(chan struct{}, 64)
	f.during(&f.onList, func() { asked <- struct{}{} })
	f.start()
	<-asked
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

// A root that changed stays what it was until its old watcher has closed, so
// no new one opens before: on Linux the two can share a descriptor number, and
// the old one's late inotify_rm_watch would end the new watch (#768). The
// component stopping ends the wait.
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestChangedRootWaitsForItsOldWatcherToClose(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			watchCtx, cancel := context.WithCancel(context.Background())
			defer cancel()
			changes := make(chan handler.ChangeEvent)
			r := &rootState{path: filepath.Join(t.TempDir(), "gone"), kind: rootDirectory, cancelWatch: cancel, changes: changes}
			returned := make(chan struct{})
			go func() {
				(&Component{}).noticeChange(ctx, r)
				close(returned)
			}()

			synctest.Wait()
			if watchCtx.Err() == nil {
				t.Error("the old watch was not cancelled")
			}
			select {
			case <-returned:
				t.Fatal("the root was given up while its old watcher was still open")
			default:
			}
			if stopped {
				stop()
			} else {
				close(changes)
			}
			synctest.Wait()
			select {
			case <-returned:
			default:
				t.Fatalf("still waiting; stopped = %v", stopped)
			}
			if got := r.currentKind(); got != rootUnavailable {
				t.Errorf("kind = %v, want unavailable", got)
			}
		})
	}
}

// A directory replaced by another and removed at once can make fsnotify report an error
// on Linux while its watcher is being closed. The root recovers, its sibling
// is still looked after, and the component stops.
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestDirectoryReplacedAndRemovedAtOnceRecovers(t *testing.T) {
	base := t.TempDir()
	docs, guides, old := filepath.Join(base, "docs"), filepath.Join(base, "guides"), filepath.Join(base, "old")
	f := newRootsFixture(t, docs, guides)
	f.write(docs, "a.md", docBody)
	f.start()
	f.sweeps(docs)

	// The replacement exists first, so it cannot get the old one's inode.
	replace := func() {
		next := filepath.Join(base, "next")
		f.write(next, "n.md", docBody)
		for _, move := range [][2]string{{docs, old}, {next, docs}} {
			if err := os.Rename(move[0], move[1]); err != nil {
				t.Fatal(err)
			}
		}
		mustRemove(t, old)
	}
	f.write(guides, "g.md", docBody)
	replace()
	f.tickOne("", 1)
	f.sweeps(docs, guides)
	f.write(docs, "later.md", docBody)
	f.sweeps(docs)

	replace() // and stopped while the same error may be on its way
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := f.c.Stop(ctx); err != nil {
		t.Errorf("stop: %v", err)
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
	if f.c.roots.roots[0].cancelWatch != nil {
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

// A directory that goes while the graph is being asked is not swept, by its
// first sweep or a later one, until it is back.
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestDirectoryGoneDuringTheListingIsNotSwept(t *testing.T) {
	base := t.TempDir()
	guides := filepath.Join(base, "guides")
	f := newRootsFixture(t, guides)
	f.write(guides, "g.md", docBody)
	asked := make(chan struct{}, 64)
	// Renamed away, not removed: on Linux a watched directory's removal also
	// reports each file's deletion, whose own trigger is not the subject here.
	lose := func() {
		if err := os.Rename(guides, filepath.Join(t.TempDir(), "lost")); err != nil {
			t.Error(err)
		}
		asked <- struct{}{}
	}
	f.during(&f.onList, lose)
	f.start()
	<-asked
	f.tickOne(guides, 1)
	f.quiet("a first sweep whose directory went")
	f.during(&f.onList, nil)
	f.write(guides, "g.md", docBody)
	f.tickOne("", 1)
	f.sweeps(guides)
	f.tickOne(guides, 1)

	f.during(&f.onList, lose)
	f.advance(2 * time.Hour)
	f.tickOne(guides, 1)
	f.quiet("a recurring sweep whose directory went")
	f.tick(1)
	f.quiet("a tick with the directory gone")
}

// A refused request is sent again on its root's next tick whatever its
// siblings and the publisher are doing.
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestRefusedRequestDoesNotWaitForOthers(t *testing.T) {
	refuse := func(f *rootsFixture, root string) {
		t.Helper()
		f.mu.Lock()
		f.refuse = 1
		f.mu.Unlock()
		f.c.trigger(f.ctx, root, graph.LifecycleReasonFileDeleted)
		<-f.sent
		f.tickOne(root, 1)
		f.sweeps(root)
	}
	t.Run("a sibling's graph read is held", func(t *testing.T) {
		base := t.TempDir()
		docs, readme := filepath.Join(base, "docs"), filepath.Join(base, "README.md")
		f := newRootsFixture(t, readme, docs)
		f.write(docs, "a.md", docBody)
		f.start()
		f.sweeps(docs)
		// No tick is running here: start ran the first one itself.
		reading, release := make(chan struct{}), make(chan struct{})
		f.during(&f.onRead, func() {
			reading <- struct{}{}
			<-release
		})
		f.ticks[""] <- time.Time{}
		<-reading
		refuse(f, docs)
		f.during(&f.onRead, nil)
		close(release)
	})
	t.Run("a sibling is still being indexed at startup", func(t *testing.T) {
		base := t.TempDir()
		docs, guides := filepath.Join(base, "docs"), filepath.Join(base, "guides")
		f := newRootsFixture(t, docs, guides)
		f.write(docs, "a.md", docBody)
		f.write(guides, "g.md", docBody)
		reached, release := make(chan struct{}), make(chan struct{})
		f.c.beforeWatch = func(root string) {
			if root == guides {
				close(reached)
				<-release
			}
		}
		seeded := make(chan error, 1)
		go func() { seeded <- f.c.runSeed(f.ctx) }()
		<-reached
		f.sweeps(docs)
		refuse(f, docs)
		close(release)
		if err := <-seeded; err != nil {
			t.Fatal(err)
		}
		f.sweeps(guides)
	})
	t.Run("the publisher is still draining", func(t *testing.T) {
		docs := filepath.Join(t.TempDir(), "docs")
		f := newRootsFixture(t, docs)
		held := &heldPublish{release: make(chan struct{})}
		pub, err := entitypub.New(held, f.c.logger)
		if err != nil {
			t.Fatal(err)
		}
		pub.Start(f.ctx)
		f.c.publisher = pub
		f.write(docs, "a.md", docBody)
		f.start()
		refuse(f, docs)
		f.quiet("a root whose publishes have not settled")
		close(held.release)
		f.sweeps(docs)
	})
}

// The retry reaches the staleness service within a minute of the refusal even
// when the refusal came right after a tick and the graph takes all the time it
// is given to answer.
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestRetryWithASlowListingStaysWithinAMinute(t *testing.T) {
	root := t.TempDir()
	f := newRootsFixture(t, root)
	f.write(root, "a.md", docBody)
	f.start()
	f.sweeps(root)
	f.tickOne(root, 1)
	f.mu.Lock()
	f.refuse = 1
	f.mu.Unlock()
	f.c.trigger(f.ctx, root, graph.LifecycleReasonFileDeleted)
	<-f.sent
	refusedAt := f.c.clock()

	f.during(&f.onList, func() {
		f.mu.Lock()
		f.now = f.now.Add(f.listTimeout)
		f.mu.Unlock()
	})
	f.advance(resendTick)
	f.tickOne(root, 1)
	f.sweeps(root)
	if took := f.c.clock().Sub(refusedAt); took <= resendTick || took > time.Minute {
		t.Errorf("the retry was sent %s after the refusal, want the listing counted and at most a minute", took)
	}
}

// heldPublish holds every delivery until released.
type heldPublish struct{ release chan struct{} }

func (h *heldPublish) PublishToStream(ctx context.Context, _ string, _ []byte) error {
	select {
	case <-h.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *heldPublish) PublishToStreamWithMsgID(ctx context.Context, subject string, data []byte, _ string) error {
	return h.PublishToStream(ctx, subject, data)
}

// A root that changes between file and directory is indexed, and watched, as
// what it is now.
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestRootThatChangesKindIsIndexedAgain(t *testing.T) {
	root := filepath.Join(t.TempDir(), "notes.md")
	f := newRootsFixture(t, root)
	f.write(filepath.Dir(root), "notes.md", docBody)
	f.start()
	f.sweeps(root)

	mustRemove(t, root)
	f.write(root, "child.md", docBody)
	f.client.reset()
	f.tick(1)
	f.sweeps(root)
	if !f.delivered(root) {
		t.Fatal("the directory that replaced the file was not indexed")
	}
	f.write(root, "later.md", docBody)
	f.sweeps(root) // its watcher reported the new document

	mustRemove(t, root)
	f.write(filepath.Dir(root), "notes.md", docBody)
	f.client.reset()
	f.tick(1)
	if !f.delivered(root) || f.c.roots.roots[0].currentKind() != rootFile {
		t.Fatal("the file that replaced the directory was not indexed")
	}
}

// A single-file root whose checkout is replaced while the source runs, by a
// deploy that swaps a new clone into place or removes the old one first, is
// read and watched again: a later edit in the new checkout is published
// without a restart (#751). The new checkout exists before the old one goes,
// so it cannot get the old one's inode.
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
// spec: typed-source-change-events / Doc and URL watch changes publish typed entity state
func TestFileRootFollowsAReplacedCheckout(t *testing.T) {
	for _, swap := range []bool{true, false} {
		base := t.TempDir()
		checkout := filepath.Join(base, "checkout")
		readme := filepath.Join(checkout, "README.md")
		f := newRootsFixture(t, readme)
		f.c.sourceCfg.coalesceMs = 20
		f.write(checkout, "README.md", docBody)
		f.start()
		f.sweeps(readme)

		next := filepath.Join(base, "next")
		f.write(next, "README.md", "# Cloned readme\n\nText.\n")
		if swap {
			if err := os.Rename(checkout, filepath.Join(base, "old")); err != nil {
				t.Fatal(err)
			}
		} else {
			mustRemove(t, checkout)
		}
		if err := os.Rename(next, checkout); err != nil {
			t.Fatal(err)
		}
		f.client.reset()
		f.tick(1)
		f.sweeps(readme)
		published := func(title string) bool {
			return testutil.WaitFor(t, 10*time.Second, func() bool {
				f.client.mu.Lock()
				defer f.client.mu.Unlock()
				return slices.ContainsFunc(f.client.msgs, func(m []byte) bool { return strings.Contains(string(m), title) })
			})
		}
		if !published("Cloned readme") {
			t.Fatalf("swap=%v: the replaced checkout's file was not read again", swap)
		}
		f.write(checkout, "README.md", "# Edited after deploy\n\nText.\n")
		if !published("Edited after deploy") {
			t.Fatalf("swap=%v: an edit in the replaced checkout was not published", swap)
		}
	}
}

// A file root its watch reported deleted is read and watched again once it is
// back, even in a directory with the same identity: a checkout removed and
// cloned again can get the old directory's inode on ext4, and the old watch
// ended with the directory (#751).
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestFileRootReportedDeletedIsWatchedAgain(t *testing.T) {
	checkout := t.TempDir()
	readme := filepath.Join(checkout, "README.md")
	f := newRootsFixture(t, readme)
	f.c.sourceCfg.coalesceMs = 20
	f.write(checkout, "README.md", docBody)
	f.start()
	f.sweeps(readme)
	r := f.c.roots.roots[0]

	mustRemove(t, readme)
	if !testutil.WaitFor(t, 10*time.Second, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.fileLost
	}) {
		t.Fatal("the watch's delete of the file root was not recorded")
	}
	f.write(checkout, "README.md", docBody)
	r.mu.Lock()
	era := r.era
	r.mu.Unlock()
	f.tickOne("", 1)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.era != era+2 || r.kind != rootFile {
		t.Fatalf("era %d -> %d, kind %v: want the root given up and started again as a file", era, r.era, r.kind)
	}
}

// The setup wizard's pair: an edit of each root, a save of README.md by rename
// and a new file in docs are published without a restart.
// spec: typed-source-change-events / Doc and URL watch changes publish typed entity state
func TestWizardPairIsWatched(t *testing.T) {
	base := t.TempDir()
	docs, readme := filepath.Join(base, "docs"), filepath.Join(base, "README.md")
	f := newRootsFixture(t, docs, readme)
	f.c.sourceCfg.coalesceMs = 20
	f.write(docs, "a.md", docBody)
	f.write(base, "README.md", docBody)
	f.start()
	f.sweeps(docs, readme)

	published := func(title string) {
		t.Helper()
		if !testutil.WaitFor(t, 10*time.Second, func() bool {
			f.client.mu.Lock()
			defer f.client.mu.Unlock()
			return slices.ContainsFunc(f.client.msgs, func(m []byte) bool { return strings.Contains(string(m), title) })
		}) {
			t.Fatalf("%q was not published", title)
		}
	}
	f.write(base, "README.md", "# Edited readme\n\nText.\n")
	published("Edited readme")
	f.write(base, "README.md~", "# Renamed readme\n\nText.\n")
	if err := os.Rename(readme+"~", readme); err != nil {
		t.Fatal(err)
	}
	published("Renamed readme")
	f.write(docs, "a.md", "# Edited guide\n\nText.\n")
	published("Edited guide")
	f.write(docs, "new.md", "# New guide\n\nText.\n")
	published("New guide")
}

// A directory that goes missing is unavailable even when an earlier file of
// the same name left its document in the graph.
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestMissingDirectoryIsNotTakenForAnEarlierFile(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "notes.md")
	f := newRootsFixture(t, root)
	f.c.sourceCfg.coalesceMs = 600_000 // the ticks alone notice the changes
	f.write(base, "notes.md", docBody)
	f.store(root, graph.LifecycleOwner("doc-source", root))
	f.start()
	f.sweeps(root)
	mustRemove(t, root)
	f.write(root, "child.md", docBody)
	f.tick(1)
	f.sweeps(root)

	if err := os.Rename(root, filepath.Join(base, "lost")); err != nil {
		t.Fatal(err)
	}
	f.advance(2 * time.Hour)
	f.tick(3)
	f.quiet("a tick with the directory missing")
	if e := f.c.seed.LastError(); e == nil || !strings.Contains(e.Message, root) {
		t.Errorf("last error = %+v, want one naming %s", e, root)
	}
	// A file there again, then deleted, is a deleted file.
	f.write(base, "notes.md", docBody)
	f.tick(1)
	f.sweeps(root)
	if e := f.c.seed.LastError(); e != nil {
		t.Errorf("last error after recovery = %+v, want none", e)
	}
	mustRemove(t, root)
	f.tick(1)
	f.sweeps(root)
}

// After a restart, a missing root whose graph holds both its single-file
// document and documents under it is a deleted file only when the file came
// last. The sweep of whichever came last marked what the other left (#742).
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestRestartTellsADirectoryFromAnEarlierFile(t *testing.T) {
	setup := func(t *testing.T, fileStale, childStale bool) (*rootsFixture, string) {
		base := t.TempDir()
		root := filepath.Join(base, "notes.md")
		f := newRootsFixture(t, root)
		owner := graph.LifecycleOwner("doc-source", root)
		f.store(root, owner)
		f.storeDoc(root, ".", owner, fileStale)
		f.storeDoc(root, "child.md", owner, childStale)
		return f, root
	}
	t.Run("directory last", func(t *testing.T) {
		f, root := setup(t, true, false)
		f.start()
		f.tick(2)
		f.quiet("a tick with the directory missing")
		f.absent(root)
		if got, e := f.c.currentPhase(), f.c.seed.LastError(); got != "ingesting" || e == nil || !strings.Contains(e.Message, root) {
			t.Errorf("phase, error = %s, %+v, want ingesting and one naming %s", got, e, root)
		}
		f.write(root, "child.md", docBody)
		f.tick(1)
		f.sweeps(root)
		if e := f.c.seed.LastError(); e != nil {
			t.Errorf("last error after the directory is back = %+v, want none", e)
		}
	})
	for name, stale := range map[string]bool{
		"file last":                    false, // its sweep cleared the file's marker
		"file deleted, then a restart": true,  // the deleted file's sweep marked both
	} {
		t.Run(name, func(t *testing.T) {
			f, root := setup(t, stale, true)
			// Another source's document under the same system says nothing.
			f.storeDoc(root, "other.md", "doc-source:/elsewhere", false)
			f.start()
			f.sweeps(root)
			if got, e := f.c.currentPhase(), f.c.seed.LastError(); got != "watching" || e != nil {
				t.Errorf("phase, error = %s, %+v, want watching, none", got, e)
			}
		})
	}
	t.Run("failed listing", func(t *testing.T) {
		f, root := setup(t, true, true)
		f.listErrs = 1 << 20
		f.start()
		f.tick(1)
		f.quiet("a tick that cannot list the root")
		if e := f.c.seed.LastError(); e == nil || !strings.Contains(e.Message, root) {
			t.Errorf("last error = %+v, want one naming %s", e, root)
		}
	})
}

// A deleted file whose directory goes too is unavailable, and says so, until
// the directory is back.
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestDeletedFileWhoseDirectoryGoesIsUnavailable(t *testing.T) {
	base := t.TempDir()
	pkg := filepath.Join(base, "pkg")
	readme := filepath.Join(pkg, "README.md")
	f := newRootsFixture(t, readme)
	if err := os.Mkdir(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	f.store(readme, graph.LifecycleOwner("doc-source", readme))
	f.start()
	f.sweeps(readme)
	if e := f.c.seed.LastError(); e != nil {
		t.Fatalf("last error for a deleted file = %+v, want none", e)
	}
	mustRemove(t, pkg)
	f.advance(2 * time.Hour)
	f.tick(1)
	f.quiet("a tick with the directory gone")
	if e := f.c.seed.LastError(); e == nil || !strings.Contains(e.Message, readme) {
		t.Errorf("last error = %+v, want one naming %s", e, readme)
	}
	if err := os.Mkdir(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	f.tick(1)
	f.sweeps(readme)
	if e := f.c.seed.LastError(); e != nil {
		t.Errorf("last error after recovery = %+v, want none", e)
	}
}

// Two spellings of one directory publish under two systems, so each system
// gets the request for a delete, a create and a shrink.
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestTwoSystemsOnOneDirectoryAreBothTriggered(t *testing.T) {
	t.Chdir(t.TempDir())
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(cwd, "docs", "guides")
	f := newRootsFixture(t, "docs/guides", abs)
	if err := f.c.config.Validate(); err != nil {
		t.Fatalf("the fixture's config is refused: %v", err)
	}
	path := filepath.Join(abs, "a.md")
	owner := graph.LifecycleOwner("doc-source", abs)
	for _, tt := range []struct {
		op     handler.ChangeOperation
		states []*handler.EntityState
		reason string
	}{
		{handler.OperationDelete, nil, graph.LifecycleReasonFileDeleted},
		{handler.OperationCreate, docStates("a.md", 3), graph.LifecycleReasonPathMissing},
		{handler.OperationModify, docStates("a.md", 1), graph.LifecycleReasonPassageRemoved},
	} {
		f.c.handleChangeEvent(f.ctx, handler.ChangeEvent{Path: path, Operation: tt.op, EntityStates: tt.states})
		if err := f.c.workers.Wait(f.ctx); err != nil {
			t.Fatal(err)
		}
		if len(f.sent) != 2 {
			t.Fatalf("%s sent %d requests, want one per system", tt.op, len(f.sent))
		}
		var systems []string
		for range 2 {
			req := <-f.sent
			if req.RootPath != abs || req.Owner != owner || req.Reason != tt.reason {
				t.Errorf("%s request = %+v, want root %s, owner %s, reason %s", tt.op, req, abs, owner, tt.reason)
			}
			systems = append(systems, req.Systems...)
		}
		slices.Sort(systems)
		if !slices.Equal(systems, []string{"docs-guides", "guides"}) {
			t.Errorf("%s systems = %v, want docs-guides and guides", tt.op, systems)
		}
	}
}
