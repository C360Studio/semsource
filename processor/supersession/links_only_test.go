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
		after: func(d time.Duration) <-chan time.Time {
			lastRetryWait.Store(int64(d))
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

// lastRetryWait is the duration the latest links-only retry slept for.
var lastRetryWait atomic.Int64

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
	retried := make(chan string, 1)
	c.onLinksRetry = func(outcome string) { retried <- outcome }
	// The index catches up one second after the bound, as the retry comes due.
	w.notReached = 0
	clock.Store(int64(linksOnlyBound + time.Second))
	timer <- time.Time{}
	if outcome := <-retried; outcome != "expired" {
		t.Fatalf("retry past the bound: %s, want expired", outcome)
	}
	if len(results) != 0 {
		t.Fatal("a retry past its bound ran a pass")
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
	// The fixture's clock stays at the arrival, so the request is never
	// expired before its pass starts; the pass's own context still ends in
	// real time, 50 ms in, while the listing runs.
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
// passage, its sole target or the target's qualifier left out, and the store
// written meanwhile or either head read around the listing failed, the pass
// does not succeed; its retry, with two equal head reads, links.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestALinksOnlyListingTheStoreWroteUnderIsRetried(t *testing.T) {
	const (
		p      = sysSvc + "web.chunk.p"
		target = sysSvc + "golang.method.c-go-Client-Close"
		client = sysSvc + "golang.struct.c-go-Client"
	)
	type headMode struct {
		name string
		read func(n int, w *linkWorld) (uint64, error)
	}
	modes := []headMode{
		{"moved", func(n int, w *linkWorld) (uint64, error) {
			if n == 2 { // the store took a write while the first pass listed
				w.rev++
			}
			return w.rev, nil
		}},
		// A failed read proves nothing even with the right value beside it.
		{"first read failed", func(n int, w *linkWorld) (uint64, error) {
			if n == 1 {
				return w.rev, errors.New("head unreadable")
			}
			return w.rev, nil
		}},
		{"second read failed", func(n int, w *linkWorld) (uint64, error) {
			if n == 2 {
				return w.rev, errors.New("head unreadable")
			}
			return w.rev, nil
		}},
	}
	for _, mode := range modes {
		for _, omitted := range []string{p, target, client} {
			t.Run(mode.name+"/"+omitted, func(t *testing.T) {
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
					return mode.read(reads, w)
				}

				sendLinksOnly(t, c)
				if r := <-results; !errors.Is(r.err, errListingMoved) {
					t.Fatalf("pass with its listing unproven: %v, want errListingMoved", r.err)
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
	retried := make(chan string, 1)
	c.onLinksRetry = func(outcome string) { retried <- outcome }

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
	if outcome := <-retried; outcome != "covered" || w.listings != listings {
		t.Fatalf("A's retry after B's covering success: %s, listings %d -> %d; want covered", outcome, listings, w.listings)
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
	// One unserved admission, far from its deadline.
	c.links.entries = []linksAdmission{{deadline: time.Now().Add(time.Hour), seq: 1}}
	timer <- time.Time{}
	c.retryLinksOnly(context.Background(), graph.LinksOnlyRequest("acme"), 1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.workers.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if !c.lifecycleFailing.Active() {
		t.Fatal("a links-only retry dropped on a full queue left no failing condition")
	}
}

// TestALinksOnlyRetryAsleepAtItsDeadlineIsReported: a retry armed with less
// than the retry wait left sleeps only until the deadline, and on waking past
// it is reported, not queued.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestALinksOnlyRetryAsleepAtItsDeadlineIsReported(t *testing.T) {
	w := newLinkWorld(fn(sysSvc+"golang.function.a-go-NewController", "NewController", "a.go", "svc"),
		passageWith(sysSvc+"web.chunk.p", "NewController"))
	w.notReached = 1 << 20
	var clock atomic.Int64
	var waits atomic.Int32
	timer := make(chan time.Time)
	c, results, _ := linksOnlyComponent(t, w, &clock, &waits, timer)
	retried := make(chan string, 2)
	c.onLinksRetry = func(outcome string) { retried <- outcome }

	sendLinksOnly(t, c)
	<-results
	clock.Store(int64(linksOnlyBound - 10*time.Second))
	timer <- time.Time{}
	if outcome := <-retried; outcome != "queued" {
		t.Fatalf("first retry: %s, want queued", outcome)
	}
	<-results // its pass fails again, ten seconds before the deadline
	clock.Store(int64(linksOnlyBound))
	timer <- time.Time{} // received only once the retry has armed its sleep
	if got := time.Duration(lastRetryWait.Load()); got != 10*time.Second {
		t.Fatalf("second retry slept %v, want 10s (the time left)", got)
	}
	if outcome := <-retried; outcome != "expired" || !c.lifecycleFailing.Active() || c.Health().Status != "degraded" {
		t.Fatalf("retry at its deadline: %s, failing %v, health %q; want expired and degraded",
			outcome, c.lifecycleFailing.Active(), c.Health().Status)
	}
}

// TestALinksOnlyRetryQueuedAtItsDeadlineIsReported: a retry queued behind a
// long regular pass when its deadline passes is reported at the deadline,
// while that pass still runs, and never runs.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestALinksOnlyRetryQueuedAtItsDeadlineIsReported(t *testing.T) {
	w := newLinkWorld(fn(sysSvc+"golang.function.a-go-NewController", "NewController", "a.go", "svc"),
		passageWith(sysSvc+"web.chunk.p", "NewController"))
	w.notReached = 1 << 20
	var clock atomic.Int64
	var waits atomic.Int32
	timer := make(chan time.Time)
	c, results, _ := linksOnlyComponent(t, w, &clock, &waits, timer)
	retried := make(chan string, 1)
	expired := make(chan struct{}, 1)
	deadline := make(chan time.Time, 1)
	c.onLinksRetry = func(outcome string) { retried <- outcome }
	c.onLinksExpired = func() { expired <- struct{}{} }
	armed := make(chan time.Duration, 8)
	c.deadlineAfter = func(d time.Duration) <-chan time.Time {
		armed <- d
		return deadline
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	c.workers.Go(func() { c.watchLinksDeadlines(ctx) })

	sendLinksOnly(t, c)
	<-results
	listing, release := make(chan struct{}), make(chan struct{})
	var held atomic.Bool
	w.beforeList = func(context.Context) error {
		if held.CompareAndSwap(false, true) {
			close(listing)
			<-release
		}
		return nil
	}
	if _, err := send(t, c, lifecycleReq("svc")); err != nil {
		t.Fatal(err)
	}
	<-listing // the regular pass holds the worker
	clock.Store(int64(linksOnlyBound - 5*time.Second))
	timer <- time.Time{}
	if outcome := <-retried; outcome != "queued" {
		t.Fatalf("retry: %s, want queued", outcome)
	}
	clock.Store(int64(linksOnlyBound + time.Second))
	deadline <- time.Time{}
	select {
	case <-expired:
	case <-time.After(5 * time.Second):
		t.Fatal("a queued retry past its deadline was not reported at the deadline")
	}
	if !c.lifecycleFailing.Active() || c.Health().Status != "degraded" {
		t.Fatalf("while the pass ahead ran: failing %v; want reported", c.lifecycleFailing.Active())
	}
	close(release)
	<-results // the regular pass
	if r := <-results; !errors.Is(r.err, errNoPass) {
		t.Fatalf("the reported retry at dequeue: %v, want dropped without a pass", r.err)
	}
}

// TestAFreshArrivalMergedWithARetryKeepsBothDeadlines: A fails on index lag
// and its retry queues behind a long regular pass; five seconds before A's
// deadline B arrives and merges with it. A is reported at its own deadline,
// health degraded, while B stays queued with its own budget, and B's success
// restores health (review round 3, finding 3).
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestAFreshArrivalMergedWithARetryKeepsBothDeadlines(t *testing.T) {
	w := newLinkWorld(fn(sysSvc+"golang.function.a-go-NewController", "NewController", "a.go", "svc"),
		passageWith(sysSvc+"web.chunk.p", "NewController"))
	w.notReached = 1 << 20
	var clock atomic.Int64
	var waits atomic.Int32
	timer := make(chan time.Time)
	c, results, _ := linksOnlyComponent(t, w, &clock, &waits, timer)
	retried := make(chan string, 1)
	c.onLinksRetry = func(outcome string) { retried <- outcome }
	armed, deadline, expired := watchDeadlines(t, c)
	var listing, release chan struct{}
	awaitArmed := func(want time.Duration) {
		t.Helper()
		for {
			select {
			case d := <-armed:
				if d == want {
					return
				}
			case <-time.After(5 * time.Second):
				close(release)
				t.Fatalf("the watcher never armed a %v deadline", want)
			}
		}
	}
	sendLinksOnly(t, c) // A, at 0
	if r := <-results; !retryableLinksOnly(r.err) {
		t.Fatalf("A: %v, want index lag", r.err)
	}
	listing, release = holdFirstListing(w)
	if _, err := send(t, c, lifecycleReq("svc")); err != nil {
		t.Fatal(err)
	}
	<-listing // the regular pass holds the worker
	clock.Store(int64(linksOnlyBound - 10*time.Second))
	timer <- time.Time{}
	if outcome := <-retried; outcome != "queued" {
		t.Fatalf("A's retry: %s, want queued", outcome)
	}
	clock.Store(int64(linksOnlyBound - 5*time.Second))
	sendLinksOnly(t, c) // B merges with A's queued retry
	if n := c.lifecycle.size(); n != 1 {
		t.Fatalf("%d queued, want one links-only request", n)
	}
	awaitArmed(5 * time.Second) // still A's deadline, not B's

	clock.Store(int64(linksOnlyBound + time.Second))
	deadline <- time.Time{}
	select {
	case <-expired:
	case <-time.After(5 * time.Second):
		t.Fatal("A was not reported at its own deadline after B merged with it")
	}
	awaitArmed(linksOnlyBound - 6*time.Second) // B's deadline, its budget kept
	if !c.lifecycleFailing.Active() || c.Health().Status != "degraded" || c.lifecycle.size() != 1 {
		t.Fatalf("at A's deadline: failing %v, health %q, %d queued; want degraded and B still queued",
			c.lifecycleFailing.Active(), c.Health().Status, c.lifecycle.size())
	}

	w.notReached = 0
	close(release)
	<-results // the regular pass
	if r := <-results; r.err != nil || !r.req.LinksOnly {
		t.Fatalf("B: %v (links-only %v), want its own pass to succeed", r.err, r.req.LinksOnly)
	}
	if len(expired) != 0 || c.lifecycleFailing.Active() || c.Health().Status != "running" {
		t.Fatalf("after B's success: %d more expiries, health %q; want A reported once and health restored",
			len(expired), c.Health().Status)
	}
}

// holdGateAfter makes the worker take the run gate for the test after the
// first settled request that settledHold matches, before it dequeues the next,
// and sends the gate's release on the returned channel. It must be called
// before the requests it watches are sent.
func holdGateAfter(c *Component, settledHold func(graph.LifecycleRunRequest) bool) chan func() {
	held := make(chan func(), 1)
	var done atomic.Bool
	prev := c.onLifecycleSettled
	c.onLifecycleSettled = func(req graph.LifecycleRunRequest) {
		if !done.Load() && settledHold(req) {
			done.Store(true)
			release, _ := c.runGate.acquire(context.Background())
			held <- release
		}
		prev(req)
	}
	return held
}

// TestAnAdmissionIsReportedAfterTheFailedPassThatCoveredIt: B is running when
// A's retry queues behind a regular request; B fails on index lag, and the
// regular pass then waits for the gate. A is still reported at its own
// deadline, and the links are written once the passes run (review round 4,
// path 1).
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestAnAdmissionIsReportedAfterTheFailedPassThatCoveredIt(t *testing.T) {
	w := newLinkWorld(fn(sysSvc+"golang.function.a-go-NewController", "NewController", "a.go", "svc"),
		passageWith(sysSvc+"web.chunk.p", "NewController"))
	w.notReached = 1 << 20
	var clock atomic.Int64
	var waits atomic.Int32
	timer := make(chan time.Time)
	c, results, _ := linksOnlyComponent(t, w, &clock, &waits, timer)
	retried := make(chan string, 1)
	c.onLinksRetry = func(outcome string) { retried <- outcome }
	armed, deadline, expired := watchDeadlines(t, c)

	sendLinksOnly(t, c) // A, at 0
	<-results
	listing, release := holdFirstListing(w)
	var bSeen atomic.Bool
	gate := holdGateAfter(c, func(req graph.LifecycleRunRequest) bool { return req.LinksOnly && bSeen.Load() })
	clock.Store(int64(linksOnlyBound - 20*time.Second))
	bSeen.Store(true)
	sendLinksOnly(t, c) // B, running
	<-listing
	awaitArmed(t, armed, 20*time.Second) // A's deadline, not B's
	if _, err := send(t, c, lifecycleReq("svc")); err != nil {
		t.Fatal(err)
	}
	clock.Store(int64(linksOnlyBound - 15*time.Second))
	timer <- time.Time{} // A's retry queues behind the regular request
	if outcome := <-retried; outcome != "queued" {
		t.Fatalf("A's retry: %s, want queued", outcome)
	}
	clock.Store(int64(linksOnlyBound - 5*time.Second))
	close(release) // B fails on index lag, five seconds before A is due
	if r := <-results; !retryableLinksOnly(r.err) {
		t.Fatalf("B: %v, want index lag", r.err)
	}
	releaseGate := <-gate // the regular pass now waits for the gate

	clock.Store(int64(linksOnlyBound + time.Second))
	deadline <- time.Time{}
	select {
	case <-expired:
	case <-time.After(5 * time.Second):
		releaseGate()
		t.Fatal("A was not reported at its deadline after the pass covering it failed")
	}
	if c.Health().Status != "degraded" {
		t.Fatalf("at A's deadline: health %q, want degraded", c.Health().Status)
	}
	w.notReached = 0
	releaseGate()
	<-results // the regular pass
	if r := <-results; r.err != nil || !r.req.LinksOnly {
		t.Fatalf("the queued links-only request: %v, want its pass to succeed for B", r.err)
	}
	if got := w.links(sysSvc + "web.chunk.p"); len(got) == 0 || c.Health().Status != "running" {
		t.Fatalf("links %v, health %q; want the link and health restored", got, c.Health().Status)
	}
}

// TestMergedWorkWaitingForTheRunGateKeepsEachDeadline: A's retry and B are
// merged in the queue, and the pass running them waits for the run gate. A is
// reported at its own deadline while the pass waits; B keeps its budget, and
// the pass links once the gate is free (review round 4, path 2).
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestMergedWorkWaitingForTheRunGateKeepsEachDeadline(t *testing.T) {
	w := newLinkWorld(fn(sysSvc+"golang.function.a-go-NewController", "NewController", "a.go", "svc"),
		passageWith(sysSvc+"web.chunk.p", "NewController"))
	w.notReached = 1 << 20
	var clock atomic.Int64
	var waits atomic.Int32
	timer := make(chan time.Time)
	c, results, _ := linksOnlyComponent(t, w, &clock, &waits, timer)
	retried := make(chan string, 1)
	c.onLinksRetry = func(outcome string) { retried <- outcome }
	armed, deadline, expired := watchDeadlines(t, c)
	gate := holdGateAfter(c, func(req graph.LifecycleRunRequest) bool { return !req.LinksOnly })

	sendLinksOnly(t, c) // A, at 0
	<-results
	listing, release := holdFirstListing(w)
	if _, err := send(t, c, lifecycleReq("svc")); err != nil {
		t.Fatal(err)
	}
	<-listing // the regular pass holds the worker
	clock.Store(int64(linksOnlyBound - 10*time.Second))
	timer <- time.Time{}
	if outcome := <-retried; outcome != "queued" {
		t.Fatalf("A's retry: %s, want queued", outcome)
	}
	clock.Store(int64(linksOnlyBound - 5*time.Second))
	sendLinksOnly(t, c)                 // B merges with A's retry
	awaitArmed(t, armed, 5*time.Second) // A's deadline, not B's
	close(release)
	<-results             // the regular pass
	releaseGate := <-gate // the merged pass, dequeued, waits for the gate
	clock.Store(int64(linksOnlyBound + time.Second))
	deadline <- time.Time{}
	select {
	case <-expired:
	case <-time.After(5 * time.Second):
		releaseGate()
		t.Fatal("A was not reported at its deadline while its pass waited for the gate")
	}
	if c.Health().Status != "degraded" {
		t.Fatalf("at A's deadline: health %q, want degraded", c.Health().Status)
	}
	w.notReached = 0
	releaseGate()
	if r := <-results; r.err != nil || !r.req.LinksOnly {
		t.Fatalf("the merged pass: %v, want it to succeed within B's budget", r.err)
	}
	if got := w.links(sysSvc + "web.chunk.p"); len(got) == 0 || c.Health().Status != "running" || len(expired) != 0 {
		t.Fatalf("links %v, health %q, %d more expiries; want the link, health restored, A reported once",
			got, c.Health().Status, len(expired))
	}
}

// TestAnAcceptedBurstKeepsItsLatestAdmission: 256 admissions are merged into
// one pending request and a 257th arrives five seconds before they expire.
// The old ones are reported at their deadline; the 257th keeps its budget,
// and its pass runs and links (review round 4, path 3).
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestAnAcceptedBurstKeepsItsLatestAdmission(t *testing.T) {
	w := newLinkWorld(fn(sysSvc+"golang.function.a-go-NewController", "NewController", "a.go", "svc"),
		passageWith(sysSvc+"web.chunk.p", "NewController"))
	var clock atomic.Int64
	var waits atomic.Int32
	c, results, _ := linksOnlyComponent(t, w, &clock, &waits, make(chan time.Time))
	_, deadline, expired := watchDeadlines(t, c)
	gate := holdGateAfter(c, func(req graph.LifecycleRunRequest) bool { return !req.LinksOnly })
	listing, release := holdFirstListing(w)
	if _, err := send(t, c, lifecycleReq("svc")); err != nil {
		t.Fatal(err)
	}
	<-listing // the regular pass holds the worker
	for range lifecycleQueueLimit {
		sendLinksOnly(t, c)
	}
	if n := c.lifecycle.size(); n != 1 {
		t.Fatalf("%d queued, want the burst merged into one request", n)
	}
	clock.Store(int64(linksOnlyBound - 5*time.Second))
	sendLinksOnly(t, c) // the 257th
	close(release)
	<-results // the regular pass
	releaseGate := <-gate
	clock.Store(int64(linksOnlyBound + time.Second)) // the burst's deadline has passed
	deadline <- time.Time{}
	select {
	case <-expired:
	case <-time.After(5 * time.Second):
		releaseGate()
		t.Fatal("the burst was not reported at its deadlines")
	}
	if !c.links.pending() || c.Health().Status != "degraded" {
		t.Fatalf("after the burst expired: 257th pending %v, health %q; want it kept and health degraded",
			c.links.pending(), c.Health().Status)
	}
	releaseGate()
	if r := <-results; r.err != nil || !r.req.LinksOnly {
		t.Fatalf("the 257th's pass: %v, want it to run and succeed", r.err)
	}
	if got := w.links(sysSvc + "web.chunk.p"); len(got) == 0 || c.Health().Status != "running" {
		t.Fatalf("links %v, health %q; want the link and health restored", got, c.Health().Status)
	}
}

// TestATerminalLinksOnlyFailureStaysRecovered: a links-only pass that fails
// for good is reported then, not again at its admission's deadline: after a
// regular pass repairs the link and restores health, the old deadline leaves
// the link and health as they are (review round 5).
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestATerminalLinksOnlyFailureStaysRecovered(t *testing.T) {
	const p = sysSvc + "web.chunk.p"
	w := newLinkWorld(fn(sysSvc+"golang.function.a-go-NewController", "NewController", "a.go", "svc"),
		passageWith(p, "NewController"))
	w.lookupErr = errors.New("lookup broken")
	var clock atomic.Int64
	var waits atomic.Int32
	c, results, _ := linksOnlyComponent(t, w, &clock, &waits, make(chan time.Time))
	watched := make(chan time.Time, 64)
	c.onLinksWatched = func(at time.Time) { watched <- at }
	_, deadline, expired := watchDeadlines(t, c)

	sendLinksOnly(t, c)
	if r := <-results; r.err == nil || retryableLinksOnly(r.err) || c.Health().Status != "degraded" {
		t.Fatalf("links-only pass: %v, health %q; want a terminal failure, degraded", r.err, c.Health().Status)
	}
	w.lookupErr = nil
	if _, err := send(t, c, lifecycleReq("svc")); err != nil {
		t.Fatal(err)
	}
	if r := <-results; r.err != nil || len(w.links(p)) == 0 || c.Health().Status != "running" {
		t.Fatalf("regular pass: %v, links %v, health %q; want the link repaired and health restored",
			r.err, w.links(p), c.Health().Status)
	}
	past := time.Unix(0, int64(linksOnlyBound+time.Second))
	clock.Store(past.UnixNano())
	deadline <- time.Time{}
	wakeWatcher(c)
	for at := range watched { // an evaluation at the old deadline
		if !at.Before(past) {
			break
		}
	}
	if len(expired) != 0 || len(w.links(p)) == 0 || c.Health().Status != "running" {
		t.Fatalf("at the old deadline: %d expiries, links %v, health %q; want none, the link, running",
			len(expired), w.links(p), c.Health().Status)
	}
}

// TestALinksOnlyRetryWakingBeforeOrDuringACoveringPass: A fails and waits; B
// is admitted. A waking while B lists is queued with its own admission and,
// once B succeeds, dropped at dequeue with no scan and no report. A waking
// before B is admitted runs its own pass, and B, admitted after that pass
// began, still runs.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestALinksOnlyRetryWakingBeforeOrDuringACoveringPass(t *testing.T) {
	setup := func(t *testing.T) (*linkWorld, *Component, chan passResult, chan time.Time, chan string, *atomic.Int64) {
		w := newLinkWorld(fn(sysSvc+"golang.function.a-go-NewController", "NewController", "a.go", "svc"),
			passageWith(sysSvc+"web.chunk.p", "NewController"))
		w.notReached = 1 << 20
		clock := new(atomic.Int64)
		var waits atomic.Int32
		timer := make(chan time.Time)
		c, results, _ := linksOnlyComponent(t, w, clock, &waits, timer)
		retried := make(chan string, 1)
		c.onLinksRetry = func(outcome string) { retried <- outcome }
		sendLinksOnly(t, c) // A
		if r := <-results; !indexBehindOnly(r.err) {
			t.Fatalf("A: %v, want the index behind", r.err)
		}
		w.notReached = 0
		return w, c, results, timer, retried, clock
	}

	t.Run("during", func(t *testing.T) {
		w, c, results, timer, retried, _ := setup(t)
		listing, release := make(chan struct{}), make(chan struct{})
		var held atomic.Bool
		w.beforeList = func(context.Context) error {
			if held.CompareAndSwap(false, true) {
				close(listing)
				<-release
			}
			return nil
		}
		sendLinksOnly(t, c) // B
		<-listing
		timer <- time.Time{} // A wakes while B lists
		if outcome := <-retried; outcome != "queued" {
			t.Fatalf("A during B: %s, want queued", outcome)
		}
		close(release)
		if r := <-results; r.err != nil {
			t.Fatalf("B: %v, want success", r.err)
		}
		listings := w.listings
		if r := <-results; !errors.Is(r.err, errNoPass) {
			t.Fatalf("A after B's success: %v, want dropped without a pass", r.err)
		}
		if w.listings != listings || c.lifecycleFailing.Active() || c.Health().Status != "running" {
			t.Fatalf("A's covered retry: listings %d -> %d, failing %v; want no scan and no report",
				listings, w.listings, c.lifecycleFailing.Active())
		}
	})

	t.Run("during, past its own deadline", func(t *testing.T) {
		// A's deadline passes while B, admitted later, still lists: A is
		// reported at its deadline, and B's success restores health and
		// drops A's queued retry without a pass.
		w, c, results, timer, retried, clock := setup(t)
		watched, expired := make(chan time.Time, 64), make(chan struct{}, 1)
		deadline := make(chan time.Time, 1)
		c.onLinksWatched = func(at time.Time) { watched <- at }
		c.onLinksExpired = func() { expired <- struct{}{} }
		c.deadlineAfter = func(time.Duration) <-chan time.Time { return deadline }
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		c.workers.Go(func() { c.watchLinksDeadlines(ctx) })
		listing, release := make(chan struct{}), make(chan struct{})
		var held atomic.Bool
		w.beforeList = func(context.Context) error {
			if held.CompareAndSwap(false, true) {
				close(listing)
				<-release
			}
			return nil
		}
		clock.Store(int64(linksOnlyBound - 10*time.Second))
		sendLinksOnly(t, c) // B, whose deadline is later than A's
		<-listing
		timer <- time.Time{} // A wakes while B lists
		if outcome := <-retried; outcome != "queued" {
			t.Fatalf("A during B: %s, want queued", outcome)
		}
		past := time.Unix(0, int64(linksOnlyBound+time.Second))
		clock.Store(past.UnixNano()) // A's deadline passes, B still listing
		wakeWatcher(c)
		for at := range watched { // an evaluation judged by the new clock
			if !at.Before(past) {
				break
			}
		}
		if len(expired) != 1 || c.Health().Status != "degraded" {
			t.Fatalf("A past its deadline while B runs: expired %d, health %q; want reported", len(expired), c.Health().Status)
		}
		close(release)
		if r := <-results; r.err != nil {
			t.Fatalf("B: %v, want success", r.err)
		}
		if r := <-results; !errors.Is(r.err, errNoPass) || len(expired) != 1 || c.Health().Status != "running" {
			t.Fatalf("A after B: %v, expired %d, health %q; want dropped, reported once, health restored",
				r.err, len(expired), c.Health().Status)
		}
	})

	t.Run("before", func(t *testing.T) {
		w, c, results, timer, retried, _ := setup(t)
		timer <- time.Time{} // A wakes before B is admitted
		if outcome := <-retried; outcome != "queued" {
			t.Fatalf("A: %s, want queued", outcome)
		}
		if r := <-results; r.err != nil {
			t.Fatalf("A's own pass: %v, want success", r.err)
		}
		listings := w.listings
		sendLinksOnly(t, c) // B, admitted after A's pass began
		if r := <-results; r.err != nil || w.listings != listings+1 {
			t.Fatalf("B: %v, listings %d -> %d; want its own pass", r.err, listings, w.listings)
		}
	})
}

// wakeWatcher makes the deadline watcher evaluate again.
func wakeWatcher(c *Component) {
	c.links.mu.Lock()
	wake := c.links.wakeLocked()
	c.links.mu.Unlock()
	select {
	case wake <- struct{}{}:
	default:
	}
}

// watchDeadlines starts c's deadline watcher on a timer the test fires:
// armed receives each duration it arms, a send on deadline fires it, and
// expired receives each expiry it reports.
func watchDeadlines(t *testing.T, c *Component) (armed chan time.Duration, deadline chan time.Time, expired chan struct{}) {
	t.Helper()
	armed, deadline, expired = make(chan time.Duration, 64), make(chan time.Time, 1), make(chan struct{}, 4)
	c.onLinksExpired = func() { expired <- struct{}{} }
	c.deadlineAfter = func(d time.Duration) <-chan time.Time {
		select { // a test that reads armed reads the first few
		case armed <- d:
		default:
		}
		return deadline
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	c.workers.Go(func() { c.watchLinksDeadlines(ctx) })
	return armed, deadline, expired
}

// holdFirstListing makes w's next listing close listing and wait for release.
func holdFirstListing(w *linkWorld) (listing, release chan struct{}) {
	listing, release = make(chan struct{}), make(chan struct{})
	var held atomic.Bool
	w.beforeList = func(context.Context) error {
		if held.CompareAndSwap(false, true) {
			close(listing)
			<-release
		}
		return nil
	}
	return listing, release
}

// awaitArmed waits for the deadline watcher to arm want.
func awaitArmed(t *testing.T, armed chan time.Duration, want time.Duration) {
	t.Helper()
	for {
		select {
		case d := <-armed:
			if d == want {
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("the watcher never armed a %v deadline", want)
		}
	}
}
