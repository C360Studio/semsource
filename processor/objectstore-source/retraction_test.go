package objectstoresource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	dochandler "github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/handler/objectstore"
	source "github.com/c360studio/semsource/source/vocabulary"
	"github.com/c360studio/semsource/storage/filestore"
)

// These tests drive the retraction sender (#449) with its three seams faked:
// the lifecycle trigger blocks until the test answers it, the retry timer
// fires only when the test ticks it, and the graph listing answers from a
// script. Passes run on the test goroutine, so every interleaving is chosen
// by the test; nothing sleeps.

// flakyStore is a memStore whose listed objects can be made unreadable.
type flakyStore struct {
	*memStore
	unreadable map[string]bool
}

func (s *flakyStore) Get(ctx context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	bad := s.unreadable[key]
	s.mu.Unlock()
	if bad {
		return nil, fmt.Errorf("access denied: %s", key)
	}
	return s.memStore.Get(ctx, key)
}

func (s *flakyStore) setUnreadable(key string, bad bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unreadable[key] = bad
}

func (m *memStore) remove(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	delete(m.etags, key)
}

// listerReply is one scripted answer of the graph listing.
type listerReply struct {
	docs []gtypes.EntityState
	err  error
}

// scriptedLister answers graph.query.prefix pages from a script, one reply
// per call; the last reply repeats.
type scriptedLister struct {
	mu      sync.Mutex
	replies []listerReply
	calls   int
	// onCall, when set, runs at the start of each call, outside the lock.
	onCall func()
}

func (l *scriptedLister) RequestClassified(_ context.Context, _ string, _ []byte, _ time.Duration) ([]byte, error) {
	l.mu.Lock()
	onCall := l.onCall
	l.mu.Unlock()
	if onCall != nil {
		onCall()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.replies[min(l.calls, len(l.replies)-1)]
	l.calls++
	if r.err != nil {
		return nil, r.err
	}
	return json.Marshal(gtypes.PrefixQueryResponse{Entities: r.docs, Total: len(r.docs)})
}

func (l *scriptedLister) script(replies ...listerReply) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.replies, l.calls = replies, 0
}

func (l *scriptedLister) hook(onCall func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.onCall = onCall
}

func (l *scriptedLister) callCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.calls
}

type retractFixture struct {
	t         *testing.T
	ctx       context.Context
	c         *Component
	store     *flakyStore
	authority entityid.Authority
	lister    *scriptedLister

	sends    chan graph.LifecycleRunRequest
	replies  chan error
	inFlight atomic.Int32
	maxIn    atomic.Int32

	afterCalls chan time.Duration
	ticks      chan time.Time
	stop       context.CancelFunc
}

func newRetractFixture(t *testing.T) *retractFixture {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())

	bodies, err := filestore.New(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	authority := entityid.Authority{Org: "acme", Platform: "test"}
	store := &flakyStore{
		memStore:   &memStore{objects: map[string][]byte{}, etags: map[string]string{}},
		unreadable: map[string]bool{},
	}
	h := objectstore.New(store, dochandler.New(dochandler.WithBodyStore(bodies, "objectstore-1")), authority)
	f := &retractFixture{
		t: t, ctx: ctx, store: store, authority: authority,
		lister:     &scriptedLister{},
		sends:      make(chan graph.LifecycleRunRequest),
		replies:    make(chan error),
		afterCalls: make(chan time.Duration, 16),
		ticks:      make(chan time.Time),
	}
	c := &Component{
		authority: authority,
		logger:    discardLogger(),
		handler:   h,
		system:    h.System("artifacts"),
		sourceCfg: &sourceCfg{url: objectstore.SourceURL("artifacts", "reports/")},
		docLister: f.lister,
		after: func(d time.Duration) <-chan time.Time {
			f.afterCalls <- d
			return f.ticks
		},
	}
	c.sendLifecycle = func(ctx context.Context, req graph.LifecycleRunRequest) error {
		n := f.inFlight.Add(1)
		defer f.inFlight.Add(-1)
		for {
			m := f.maxIn.Load()
			if n <= m || f.maxIn.CompareAndSwap(m, n) {
				break
			}
		}
		select {
		case f.sends <- req:
		case <-ctx.Done():
			return ctx.Err()
		}
		select {
		case err := <-f.replies:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.config.Org = "acme"
	c.config.Bucket = "artifacts"
	c.config.InstanceName = "objectstore-1"
	f.c = c
	t.Cleanup(func() {
		cancel()
		if f.stop != nil {
			f.stop() // the sender runs detached, as Stop cancels it
		}
		if err := c.workers.Wait(context.Background()); err != nil {
			t.Errorf("join sender: %v", err)
		}
	})
	return f
}

// pass runs one completed enumeration pass on the test goroutine.
func (f *retractFixture) pass() {
	f.t.Helper()
	if _, err := f.c.handler.IngestEntityStates(f.ctx, f.c.sourceCfg); err != nil {
		f.t.Fatalf("pass: %v", err)
	}
}

func (f *retractFixture) put(keys ...string) {
	for _, k := range keys {
		f.store.put(k, "# "+k+"\n\nBody of "+k+".\n")
	}
}

// doc is the graph's document for key, owned by owner.
func (f *retractFixture) doc(key, owner string) gtypes.EntityState {
	f.t.Helper()
	id, err := dochandler.DocumentEntityID(f.authority, f.c.system, key)
	if err != nil {
		f.t.Fatal(err)
	}
	return gtypes.EntityState{ID: id, Triples: []message.Triple{
		{Subject: id, Predicate: source.DocFilePath, Object: key},
		{Subject: id, Predicate: source.EntityLifecycleOwner, Object: owner},
	}}
}

func (f *retractFixture) owned(keys ...string) []gtypes.EntityState {
	out := make([]gtypes.EntityState, 0, len(keys))
	for _, k := range keys {
		out = append(out, f.doc(k, f.c.owner()))
	}
	return out
}

func (f *retractFixture) start() { f.stop = f.c.startRetractions(f.ctx) }

// nextSend waits for the sender's next request; the sender stays blocked
// until reply is called.
func (f *retractFixture) nextSend() graph.LifecycleRunRequest {
	f.t.Helper()
	select {
	case req := <-f.sends:
		return req
	case <-time.After(10 * time.Second):
		f.t.Fatal("no lifecycle request was sent")
		return graph.LifecycleRunRequest{}
	}
}

func (f *retractFixture) reply(err error) {
	f.t.Helper()
	select {
	case f.replies <- err:
	case <-time.After(10 * time.Second):
		f.t.Fatal("the sender was not waiting for a reply")
	}
}

// awaitRetry waits until the sender has armed its retry or confirmation
// timer, which it does only after deciding to send nothing more until the
// timer fires, and returns the wait it asked for.
func (f *retractFixture) awaitRetry() time.Duration {
	f.t.Helper()
	select {
	case d := <-f.afterCalls:
		return d
	case <-time.After(10 * time.Second):
		f.t.Fatal("the sender armed no retry")
		return 0
	}
}

func (f *retractFixture) tick() {
	f.t.Helper()
	select {
	case f.ticks <- time.Now():
	case <-time.After(10 * time.Second):
		f.t.Fatal("the sender was not waiting on its retry timer")
	}
}

func (f *retractFixture) noSendPending() {
	f.t.Helper()
	select {
	case req := <-f.sends:
		f.t.Fatalf("unexpected lifecycle request: %v", req.Absent)
	default:
	}
}

func assertAbsent(t *testing.T, req graph.LifecycleRunRequest, want ...string) {
	t.Helper()
	if req.Absent == nil {
		t.Fatalf("Absent is nil — that is the remove-source shape, not a liveness claim")
	}
	if want == nil {
		want = []string{}
	}
	if !slices.Equal(req.Absent, want) {
		t.Fatalf("Absent = %v, want %v", req.Absent, want)
	}
}

// spec: object-store-source / A retraction names each change the graph has not yet shown
func TestRetraction_ASecondDeletionKeepsTheFirstNamed(t *testing.T) {
	f := newRetractFixture(t)
	f.put("reports/a.md", "reports/b.md", "reports/c.md")
	f.pass()
	f.lister.script(listerReply{docs: f.owned("reports/a.md", "reports/b.md", "reports/c.md")})
	f.start()

	assertAbsent(t, f.nextSend())
	f.reply(nil)

	f.store.remove("reports/a.md")
	f.pass()
	assertAbsent(t, f.nextSend(), "reports/a.md")
	f.reply(nil)
	f.awaitRetry() // a's check

	// a's pass marked it; b goes while that check is pending. The change
	// waits for the check (at most one interval), which retires a.
	f.lister.script(listerReply{docs: append(f.owned("reports/b.md", "reports/c.md"),
		f.marked("reports/a.md", graph.LifecycleReasonFileDeleted))})
	f.store.remove("reports/b.md")
	f.pass()
	if d := f.awaitRetry(); d != time.Minute {
		t.Fatalf("a change during a check brings it to %v, want one poll interval", d)
	}
	f.noSendPending()
	f.tick()

	// main sent ["reports/a.md", "reports/b.md"] here: the full set (#891).
	assertAbsent(t, f.nextSend(), "reports/b.md")
	f.reply(nil)
}

// spec: object-store-source / A retraction names each change the graph has not yet shown
func TestRetraction_ABurstIsOneRequestWithOneInFlight(t *testing.T) {
	f := newRetractFixture(t)
	var keys []string
	for i := range 301 {
		keys = append(keys, fmt.Sprintf("reports/r%03d.md", i))
	}
	f.put(keys...)
	f.pass()
	f.lister.script(listerReply{docs: f.owned(keys...)})
	f.start()

	// The start-up request is held in flight while 300 objects go.
	assertAbsent(t, f.nextSend())
	burst := keys[:300]
	for _, k := range burst {
		f.store.remove(k)
	}
	f.pass()
	f.reply(nil)

	assertAbsent(t, f.nextSend(), burst...)
	f.reply(nil)
	f.awaitRetry()

	// The next request is the next change, not a repeat of the burst, once
	// the check sees the burst marked.
	var docs []gtypes.EntityState
	for _, k := range burst {
		docs = append(docs, f.marked(k, graph.LifecycleReasonFileDeleted))
	}
	f.lister.script(listerReply{docs: append(docs, f.owned(keys[300])...)})
	f.store.remove(keys[300])
	f.pass()
	f.awaitRetry()
	f.tick()
	assertAbsent(t, f.nextSend(), keys[300])
	f.reply(nil)

	if got := f.maxIn.Load(); got != 1 {
		t.Errorf("requests in flight at once = %d, want 1", got)
	}
}

// spec: object-store-source / A retraction names each change the graph has not yet shown
func TestRetraction_ARefusedRequestIsSentAgainWithoutWatching(t *testing.T) {
	f := newRetractFixture(t)
	f.c.config.WatchEnabled = false
	f.put("reports/a.md", "reports/b.md")
	f.pass()
	f.store.remove("reports/a.md")
	f.pass()
	f.lister.replies = []listerReply{{docs: f.owned("reports/a.md", "reports/b.md")}}
	f.start()

	assertAbsent(t, f.nextSend(), "reports/a.md")
	f.reply(errors.New("lifecycle queue full"))
	f.awaitRetry()
	f.noSendPending()

	// No pass runs between: the timer alone sends the same set again.
	f.tick()
	assertAbsent(t, f.nextSend(), "reports/a.md")
	f.reply(nil)
}

// spec: object-store-source / A retraction names each change the graph has not yet shown
func TestRetraction_StartUpReconcilesFromTheGraph(t *testing.T) {
	f := newRetractFixture(t)
	f.put("reports/y.md", "reports/v.md")
	f.pass()
	// x was deleted while the service was down; w was deleted and marked
	// before it stopped; v is listed but its document still carries the
	// marker of an earlier deletion; z is another bucket's document under the
	// same system slug (#286).
	f.lister.script(listerReply{docs: append(f.owned("reports/x.md", "reports/y.md"),
		f.marked("reports/w.md", graph.LifecycleReasonFileDeleted),
		f.marked("reports/v.md", graph.LifecycleReasonFileDeleted),
		f.doc("reports/z.md", graph.LifecycleOwner("objectstore-2", "other")))})
	f.start()

	req := f.nextSend()
	assertAbsent(t, req, "reports/x.md")
	if !slices.Equal(req.Present, []string{"reports/v.md"}) {
		t.Fatalf("Present = %v, want [reports/v.md]", req.Present)
	}
	f.reply(nil)
	f.awaitRetry()

	// The check sees x marked and v cleared; y's deletion is the only change.
	f.lister.script(listerReply{docs: append(f.owned("reports/y.md", "reports/v.md"),
		f.marked("reports/w.md", graph.LifecycleReasonFileDeleted),
		f.marked("reports/x.md", graph.LifecycleReasonFileDeleted))})
	f.store.remove("reports/y.md")
	f.pass()
	f.awaitRetry()
	f.tick()
	req = f.nextSend()
	assertAbsent(t, req, "reports/y.md")
	if len(req.Present) != 0 {
		t.Fatalf("Present = %v, want none", req.Present)
	}
	f.reply(nil)

	if got := f.lister.callCount(); got != 1 {
		t.Errorf("graph listings since the start-up read = %d, want 1 (the check)", got)
	}
}

// spec: object-store-source / A retraction names each change the graph has not yet shown
func TestRetraction_AnUnreadableOwnedObjectStillRetracts(t *testing.T) {
	f := newRetractFixture(t)
	f.put("reports/u.md", "reports/v.md")
	f.store.setUnreadable("reports/u.md", true)
	f.pass() // u is listed but never read: no token
	f.lister.replies = []listerReply{{docs: f.owned("reports/u.md", "reports/v.md")}}
	f.start()

	assertAbsent(t, f.nextSend())
	f.reply(nil)

	f.store.remove("reports/u.md")
	f.pass()
	assertAbsent(t, f.nextSend(), "reports/u.md")
	f.reply(nil)

	if got := f.lister.callCount(); got != 1 {
		t.Errorf("graph listings = %d, want 1 — membership must not need a second read", got)
	}
}

// spec: object-store-source / A retraction names each change the graph has not yet shown
func TestRetraction_NoRequestBeforeTheStartUpRead(t *testing.T) {
	f := newRetractFixture(t)
	f.c.reconcileLimit = 1
	f.put("reports/a.md")
	f.pass()
	f.lister.replies = []listerReply{
		{err: errors.New("no responders")},
		{docs: f.owned("reports/a.md", "reports/gone.md")}, // two documents past a budget of one
		{docs: f.owned("reports/gone.md")},
	}
	f.start()

	f.awaitRetry()
	f.noSendPending()

	f.tick()
	f.awaitRetry()
	f.noSendPending()

	f.tick()
	assertAbsent(t, f.nextSend(), "reports/gone.md")
	f.reply(nil)
}

// spec: object-store-source / A retraction names each change the graph has not yet shown
func TestRetraction_AReturnedObjectIsNamedPresent(t *testing.T) {
	f := newRetractFixture(t)
	f.put("reports/a.md")
	f.pass()
	f.lister.script(listerReply{docs: f.owned("reports/a.md")})
	f.start()
	assertAbsent(t, f.nextSend())
	f.reply(nil)

	f.store.remove("reports/a.md")
	f.pass()
	assertAbsent(t, f.nextSend(), "reports/a.md")
	f.reply(nil)
	f.awaitRetry()

	// a comes back before the check: the check runs when due, and the next
	// request names a present; a refusal of it is retried unchanged.
	f.lister.script(listerReply{docs: []gtypes.EntityState{f.marked("reports/a.md", graph.LifecycleReasonFileDeleted)}})
	f.put("reports/a.md")
	f.pass()
	f.awaitRetry()
	f.tick()
	assertPresent(t, f.nextSend(), "reports/a.md")
	f.reply(errors.New("supersession stopping"))
	f.awaitRetry()
	f.tick()
	assertPresent(t, f.nextSend(), "reports/a.md")
	f.reply(nil)
	f.awaitRetry()

	// The clear is seen; returning unreadable still leaves the set and stays
	// known, so its next deletion is retracted.
	f.lister.script(listerReply{docs: f.owned("reports/a.md")})
	f.tick()
	f.store.remove("reports/a.md")
	f.pass()
	assertAbsent(t, f.nextSend(), "reports/a.md")
	f.reply(nil)
	f.awaitRetry()
	f.lister.script(listerReply{docs: []gtypes.EntityState{f.marked("reports/a.md", graph.LifecycleReasonFileDeleted)}})
	f.tick()
	f.put("reports/a.md")
	f.store.setUnreadable("reports/a.md", true)
	f.pass()
	assertPresent(t, f.nextSend(), "reports/a.md")
	f.reply(nil)
	f.awaitRetry()
	f.lister.script(listerReply{docs: f.owned("reports/a.md")})
	f.tick()
	f.store.remove("reports/a.md")
	f.pass()
	assertAbsent(t, f.nextSend(), "reports/a.md")
	f.reply(nil)
}

func assertPresent(t *testing.T, req graph.LifecycleRunRequest, want ...string) {
	t.Helper()
	assertAbsent(t, req)
	if !req.ChangesOnly || !slices.Equal(req.Present, want) {
		t.Fatalf("ChangesOnly = %v, Present = %v, want %v", req.ChangesOnly, req.Present, want)
	}
}
