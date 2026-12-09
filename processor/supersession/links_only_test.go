package supersession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// linksOnlyComponent is a supersession component over w whose lifecycle worker
// runs on a context the test cancels (as Stop does), with the links-only
// retry's clock and timer under the test's control: now reads *clock, and
// every retry wait counts in waits and returns timer, which the test fires.
func linksOnlyComponent(t *testing.T, w *linkWorld, clock *atomic.Int64, waits *atomic.Int32, timer chan time.Time) (*Component, chan passResult, context.CancelFunc) {
	t.Helper()
	results := make(chan passResult, 64)
	runCtx, cancel := context.WithCancel(context.Background())
	c := &Component{
		authority: entityid.Authority{Org: "acme", Platform: "semsource"}, running: true, config: DefaultConfig(),
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		queryClient: &prefixQuerier{client: w}, mutClient: w,
		entityHead:     func(context.Context) (uint64, error) { return w.rev, nil },
		indexRetryWait: time.Millisecond,
		now:            func() time.Time { return time.Unix(0, clock.Load()) },
		after: func(time.Duration) <-chan time.Time {
			waits.Add(1)
			return timer
		},
	}
	c.lifecycle.open()
	// A result is delivered once the worker has settled the pass's outcome
	// (health, retry timer armed, cover recorded), so a test that reads it may
	// move the clock or read health (review round 1 finding 7). A request
	// refused before any pass ran is delivered with errNoPass.
	var last error
	ran := false
	c.onLifecyclePass = func(_ graph.LifecycleRunRequest, _ graph.LifecycleRunResponse, err error) {
		last, ran = err, true
	}
	c.onLifecycleSettled = func(req graph.LifecycleRunRequest) {
		err := last
		if !ran {
			err = errNoPass
		}
		last, ran = nil, false
		results <- passResult{req: req, err: err}
	}
	c.workers.Go(func() { c.runLifecycleQueue(runCtx) })
	t.Cleanup(func() {
		cancel()
		ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := c.workers.Wait(ctx); err != nil {
			t.Errorf("lifecycle workers not joined: %v", err)
		}
	})
	return c, results, cancel
}

// errNoPass is the result of a request settled without a pass.
var errNoPass = errors.New("no pass ran")

func sendLinksOnly(t *testing.T, c *Component) {
	t.Helper()
	data, err := json.Marshal(graph.LinksOnlyRequest("acme"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.handleLifecycleRun(context.Background(), data); err != nil {
		t.Fatalf("links-only request refused: %v", err)
	}
}

// TestLinksOnlyPassMarksNothing: a links-only pass leaves a missing owner's
// unmarked entity unmarked and a marked entity marked, and links the passage.
// A pass that judged its scope with no liveness oracle would mark the first;
// one that cleared would unmark the second.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestLinksOnlyPassMarksNothing(t *testing.T) {
	const (
		f      = sysSvc + "golang.function.a-go-subscribeQueries"
		marked = sysSvc + "golang.function.gone-go-Gone"
		p      = sysSvc + "web.chunk.p"
	)
	gone := fn(marked, "Gone", "gone.go", "svc")
	gone.Triples = append(gone.Triples, staleTriple(marked, graph.LifecycleReasonPathMissing))
	w := newLinkWorld(fn(f, "subscribeQueries", "a.go", "svc"), gone, passageWith(p, "subscribeQueries"))
	c := &Component{
		authority: entityid.Authority{Org: "acme", Platform: "semsource"}, running: true, config: DefaultConfig(),
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		queryClient: &prefixQuerier{client: w}, mutClient: w,
		entityHead: func(context.Context) (uint64, error) { return w.rev, nil },
	}
	if _, err := c.runLifecyclePass(context.Background(), graph.LinksOnlyRequest("acme")); err != nil {
		t.Fatal(err)
	}
	if isMarkedStale(w.entities[f].Triples) || !isMarkedStale(w.entities[marked].Triples) {
		t.Fatalf("markers changed: live marked %v, stale marked %v; want false, true",
			isMarkedStale(w.entities[f].Triples), isMarkedStale(w.entities[marked].Triples))
	}
	if got := w.links(p); !slices.Equal(got, []string{f}) {
		t.Fatalf("links = %v, want [%s]", got, f)
	}
}

// TestLinksOnlyRequestCarriesOnlyOrg: a links-only request with a reason or any
// marking scope, or another org, is refused and queues nothing; a bare one is
// accepted, and an identical waiting one merges into it.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestLinksOnlyRequestCarriesOnlyOrg(t *testing.T) {
	c := &Component{authority: entityid.Authority{Org: "acme", Platform: "semsource"},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	c.lifecycle.open()
	for name, mutate := range map[string]func(*graph.LifecycleRunRequest){
		"reason":    func(r *graph.LifecycleRunRequest) { r.Reason = graph.LifecycleReasonPathMissing },
		"systems":   func(r *graph.LifecycleRunRequest) { r.Systems = []string{"svc"} },
		"root path": func(r *graph.LifecycleRunRequest) { r.RootPath = "/repo" },
		"absent":    func(r *graph.LifecycleRunRequest) { r.Absent = []string{} },
		"owner":     func(r *graph.LifecycleRunRequest) { r.Owner = "o" },
		"deleted":   func(r *graph.LifecycleRunRequest) { r.Deleted = []string{"a.go"} },
		"org":       func(r *graph.LifecycleRunRequest) { r.Org = "other" },
	} {
		req := graph.LinksOnlyRequest("acme")
		mutate(&req)
		data, _ := json.Marshal(req)
		if _, err := c.handleLifecycleRun(context.Background(), data); err == nil {
			t.Errorf("%s: accepted, want refused", name)
		}
	}
	if n := c.lifecycle.size(); n != 0 {
		t.Fatalf("refused requests queued %d passes", n)
	}
	sendLinksOnly(t, c)
	sendLinksOnly(t, c)
	if n := c.lifecycle.size(); n != 1 {
		t.Fatalf("two identical links-only requests queued %d passes, want 1", n)
	}
}

// TestLinksOnlyRetriesIndexLagUntilASuccess: a links-only pass refused only
// because the index is behind runs again after the retry wait, without the
// failing condition; a success links and ends the request, even when unrelated
// entities are written after it.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestLinksOnlyRetriesIndexLagUntilASuccess(t *testing.T) {
	const (
		f = sysSvc + "golang.function.a-go-NewController"
		p = sysSvc + "web.chunk.p"
	)
	w := newLinkWorld(fn(f, "NewController", "a.go", "svc"), passageWith(p, "NewController"))
	w.notReached = 1 << 20
	var clock atomic.Int64
	var waits atomic.Int32
	timer := make(chan time.Time)
	c, results, _ := linksOnlyComponent(t, w, &clock, &waits, timer)

	sendLinksOnly(t, c)
	if r := <-results; r.err == nil || !indexBehindOnly(r.err) {
		t.Fatalf("first pass err = %v, want the index behind", r.err)
	}
	if c.lifecycleFailing.Active() {
		t.Fatal("a pass that will be retried entered the failing condition")
	}
	// The worker is idle and the retry waits on the timer: the world is the
	// test's until the timer fires.
	w.notReached = 0
	clock.Store(int64(10 * time.Minute))
	timer <- time.Time{}
	if r := <-results; r.err != nil {
		t.Fatalf("retried pass err = %v, want success", r.err)
	}
	if got := w.links(p); !slices.Equal(got, []string{f}) {
		t.Fatalf("links = %v, want [%s]", got, f)
	}
	// A success schedules nothing more, whatever is written later.
	w.put(fn(sysSvc+"golang.function.b-go-Other", "Other", "b.go", "svc"))
	if n := waits.Load(); n != 1 {
		t.Fatalf("retry waits = %d, want 1 (none after the success)", n)
	}
	if n := c.lifecycle.size(); n != 0 || c.lifecycleFailing.Active() {
		t.Fatalf("after the success: %d queued, failing %v; want 0, false", n, c.lifecycleFailing.Active())
	}
}

// TestLinksOnlyIndexLagPastTheBoundIsVisible: a links-only request whose
// retry comes due once it is 30 minutes old runs no pass, writes nothing even
// though the index has caught up, enters the failing condition, and shows as
// degraded health; a later request that succeeds clears it.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestLinksOnlyIndexLagPastTheBoundIsVisible(t *testing.T) {
	const p = sysSvc + "web.chunk.p"
	w := newLinkWorld(fn(sysSvc+"golang.function.a-go-NewController", "NewController", "a.go", "svc"),
		passageWith(p, "NewController"))
	w.notReached = 1 << 20
	var clock atomic.Int64
	var waits atomic.Int32
	timer := make(chan time.Time)
	c, results, _ := linksOnlyComponent(t, w, &clock, &waits, timer)

	sendLinksOnly(t, c)
	if r := <-results; !indexBehindOnly(r.err) {
		t.Fatalf("first pass err = %v, want the index behind", r.err)
	}
	// The index catches up one second after the bound, as the retry comes due.
	w.notReached = 0
	clock.Store(int64(linksOnlyBound + time.Second))
	timer <- time.Time{}
	if r := <-results; !errors.Is(r.err, errNoPass) {
		t.Fatalf("retry past the bound: %v, want no pass", r.err)
	}
	if got := w.links(p); len(got) != 0 {
		t.Fatalf("a request past its bound linked %v", got)
	}
	if n := waits.Load(); n != 1 {
		t.Fatalf("retry waits = %d, want 1 (none past the bound)", n)
	}
	if h := c.Health(); !c.lifecycleFailing.Active() || h.Status != "degraded" || h.LastError == "" {
		t.Fatalf("past the bound: failing %v, health %+v; want failing and degraded", c.lifecycleFailing.Active(), h)
	}
	sendLinksOnly(t, c)
	if r := <-results; r.err != nil {
		t.Fatalf("a fresh request: %v, want success", r.err)
	}
	if h := c.Health(); c.lifecycleFailing.Active() || h.Status != "running" {
		t.Fatalf("after a success: failing %v, health %+v; want recovered", c.lifecycleFailing.Active(), h)
	}
}

// TestALinksOnlyPassReadingAcrossItsDeadlineWritesNothing: a pass whose
// listing is still running when the request's deadline passes ends without
// linking and enters the failing condition.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestALinksOnlyPassReadingAcrossItsDeadlineWritesNothing(t *testing.T) {
	const p = sysSvc + "web.chunk.p"
	w := newLinkWorld(fn(sysSvc+"golang.function.a-go-NewController", "NewController", "a.go", "svc"),
		passageWith(p, "NewController"))
	var endedByDeadline atomic.Bool
	w.beforeList = func(ctx context.Context) error {
		select { // the listing outlasts the deadline
		case <-ctx.Done():
			endedByDeadline.Store(true)
			return ctx.Err()
		case <-time.After(10 * time.Second):
			return errors.New("the listing outlived its pass's deadline")
		}
	}
	var clock atomic.Int64
	var waits atomic.Int32
	c, results, _ := linksOnlyComponent(t, w, &clock, &waits, make(chan time.Time))
	c.now = nil // the deadline runs on the real clock here
	c.linksBound = 50 * time.Millisecond

	sendLinksOnly(t, c)
	if r := <-results; r.err == nil || !endedByDeadline.Load() {
		t.Fatalf("a pass that read across its deadline: %v, ended by the deadline %v; want ended by it", r.err, endedByDeadline.Load())
	}
	if got := w.links(p); len(got) != 0 || waits.Load() != 0 || !c.lifecycleFailing.Active() {
		t.Fatalf("links %v, retries %d, failing %v; want none, none, failing", got, waits.Load(), c.lifecycleFailing.Active())
	}
}

// TestALinksOnlyListingTheStoreWroteUnderIsRetried: a key overwritten while
// the pass lists can be left out of the listing (semengine#821). With the
// passage, its sole target or the target's qualifier left out and the store
// written meanwhile, the pass does not succeed; its retry, over a quiet store,
// links.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestALinksOnlyListingTheStoreWroteUnderIsRetried(t *testing.T) {
	const (
		p      = sysSvc + "web.chunk.p"
		target = sysSvc + "golang.method.c-go-Client-Close"
		client = sysSvc + "golang.struct.c-go-Client"
	)
	for _, omitted := range []string{p, target, client} {
		t.Run(omitted, func(t *testing.T) {
			w := newLinkWorld(linkCode(client, "struct", "Client", "c.go", "svc"),
				linkCode(target, "method", "Close", "c.go", "svc", ref(semsourceast.CodeReceiver, client)),
				passageWith(p, "Client.Close"))
			w.omit[omitted] = true
			var clock atomic.Int64
			var waits atomic.Int32
			timer := make(chan time.Time)
			c, results, _ := linksOnlyComponent(t, w, &clock, &waits, timer)
			reads := 0
			c.entityHead = func(context.Context) (uint64, error) {
				reads++
				if reads == 2 { // the store took a write while the first pass listed
					w.rev++
				}
				return w.rev, nil
			}

			sendLinksOnly(t, c)
			if r := <-results; !errors.Is(r.err, errListingMoved) {
				t.Fatalf("pass over a moving store: %v, want errListingMoved", r.err)
			}
			if got := w.links(p); len(got) != 0 {
				t.Fatalf("links after the moved pass = %v", got)
			}
			delete(w.omit, omitted)
			timer <- time.Time{}
			if r := <-results; r.err != nil {
				t.Fatalf("retry over a quiet store: %v", r.err)
			}
			if got := w.links(p); !slices.Equal(got, []string{target}) {
				t.Fatalf("links = %v, want [%s]", got, target)
			}
		})
	}
}

// TestALinksOnlySuccessCoversAnEarlierWaitingRetry: request A fails for index
// lag and waits; request B, admitted later, succeeds. A's retry comes due and
// is dropped: B's pass began after A's admission. A request admitted after
// B's pass began would still run.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestALinksOnlySuccessCoversAnEarlierWaitingRetry(t *testing.T) {
	const p = sysSvc + "web.chunk.p"
	w := newLinkWorld(fn(sysSvc+"golang.function.a-go-NewController", "NewController", "a.go", "svc"),
		passageWith(p, "NewController"))
	w.notReached = 1 << 20
	var clock atomic.Int64
	var waits atomic.Int32
	timer := make(chan time.Time)
	c, results, _ := linksOnlyComponent(t, w, &clock, &waits, timer)
	retried := make(chan bool, 1)
	c.onLinksRetry = func(queued bool) { retried <- queued }

	sendLinksOnly(t, c) // A
	if r := <-results; !indexBehindOnly(r.err) {
		t.Fatalf("A: %v, want the index behind", r.err)
	}
	w.notReached = 0
	sendLinksOnly(t, c) // B
	if r := <-results; r.err != nil {
		t.Fatalf("B: %v, want success", r.err)
	}
	listings := w.listings
	timer <- time.Time{}
	if queued := <-retried; queued || w.listings != listings {
		t.Fatalf("A's retry after B's covering success: queued %v, listings %d -> %d; want dropped", queued, listings, w.listings)
	}
	if c.lifecycle.size() != 0 || len(results) != 0 {
		t.Fatal("A's covered retry left work behind")
	}
}

// TestStopDropsAWaitingLinksOnlyRetry: cancelling the run context while a
// links-only retry waits ends the wait with nothing queued and no pass.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestStopDropsAWaitingLinksOnlyRetry(t *testing.T) {
	w := newLinkWorld(passageWith(sysSvc+"web.chunk.p", "NewController"),
		fn(sysSvc+"golang.function.a-go-NewController", "NewController", "a.go", "svc"))
	w.notReached = 1 << 20
	var clock atomic.Int64
	var waits atomic.Int32
	c, results, cancel := linksOnlyComponent(t, w, &clock, &waits, make(chan time.Time))

	sendLinksOnly(t, c)
	<-results
	cancel()
	ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	if err := c.workers.Wait(ctx); err != nil {
		t.Fatalf("workers not joined after cancel: %v", err)
	}
	if n := c.lifecycle.size(); n != 0 || len(results) != 0 {
		t.Fatalf("after cancel: %d queued, %d more passes; want none", n, len(results))
	}
}

// TestALinksOnlyRetryDroppedOnAFullQueueIsVisible: a links-only retry whose
// re-queue finds the queue full enters the failing condition rather than
// vanishing.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestALinksOnlyRetryDroppedOnAFullQueueIsVisible(t *testing.T) {
	timer := make(chan time.Time, 1)
	c := &Component{logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		after: func(time.Duration) <-chan time.Time { return timer }}
	for i := range lifecycleQueueLimit {
		c.lifecycle.pending = append(c.lifecycle.pending, graph.LifecycleRunRequest{Org: "acme", Reason: fmt.Sprint(i)})
	}
	timer <- time.Time{}
	c.retryLinksOnly(context.Background(), graph.LinksOnlyRequest("acme"), time.Time{}, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.workers.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if !c.lifecycleFailing.Active() {
		t.Fatal("a links-only retry dropped on a full queue left no failing condition")
	}
}
