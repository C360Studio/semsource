package supersession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// linksRig is a supersession component over w with its lifecycle worker and
// its links-only clock running on a context the test cancels, as Stop does.
// Time is the test's: now reads clock, the clock's own timer never fires, and
// advance moves time and waits for the clock to judge by it.
type linksRig struct {
	t       *testing.T
	c       *Component
	clock   atomic.Int64
	results chan passResult
	evals   chan clockEval
	warns   *linksWarns
}

// clockEval is one links-only clock evaluation: the time it judged by and
// when it evaluates next (zero: nothing owed).
type clockEval struct{ at, next time.Time }

// linksWarns counts the WARN records about links-only work.
type linksWarns struct{ n atomic.Int32 }

func (h *linksWarns) Enabled(context.Context, slog.Level) bool { return true }
func (h *linksWarns) Handle(_ context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn && strings.Contains(r.Message, "links-only") {
		h.n.Add(1)
	}
	return nil
}
func (h *linksWarns) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *linksWarns) WithGroup(string) slog.Handler      { return h }

// newLinksRig starts the rig; opts set seams before the worker and clock
// start. A pass's result is delivered once its outcome is settled, so a test
// that reads it may read health or move time; a request dropped before any
// pass ran is delivered with errNoPass.
func newLinksRig(t *testing.T, w *linkWorld, opts func(*Component)) *linksRig {
	t.Helper()
	r := &linksRig{t: t, results: make(chan passResult, 1024), evals: make(chan clockEval, 1<<14), warns: &linksWarns{}}
	runCtx, cancel := context.WithCancel(context.Background())
	c := &Component{
		authority: entityid.Authority{Org: "acme", Platform: "semsource"}, running: true, config: DefaultConfig(),
		logger:      slog.New(r.warns),
		queryClient: &prefixQuerier{client: w}, mutClient: w,
		entityHead:     func(context.Context) (uint64, error) { return w.rev, nil },
		indexRetryWait: time.Millisecond,
		now:            func() time.Time { return time.Unix(0, r.clock.Load()) },
		clockAfter:     func(time.Duration) <-chan time.Time { return nil },
		cancel:         cancel,
	}
	c.onLinksWatched = func(at, next time.Time) { r.evals <- clockEval{at, next} }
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
		r.results <- passResult{req: req, err: err}
	}
	if opts != nil {
		opts(c)
	}
	c.lifecycle.open()
	c.workers.Go(func() { c.runLifecycleQueue(runCtx) })
	c.workers.Go(func() { c.runLinksClock(runCtx) })
	r.c = c
	t.Cleanup(func() {
		cancel()
		ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		if err := c.workers.Wait(ctx); err != nil {
			t.Errorf("lifecycle workers not joined: %v", err)
		}
	})
	return r
}

// at sets the clock without waking it.
func (r *linksRig) at(d time.Duration) { r.clock.Store(int64(d)) }

// advance sets the clock to d and returns the first evaluation judged by it.
func (r *linksRig) advance(d time.Duration) clockEval {
	r.t.Helper()
	at := time.Unix(0, int64(d))
	r.at(d)
	wakeClock(r.c)
	for {
		select {
		case e := <-r.evals:
			if !e.at.Before(at) {
				return e
			}
		case <-time.After(5 * time.Second):
			r.t.Fatalf("the links-only clock never judged by %v", d)
		}
	}
}

// next returns the next settled pass, failing the test if none comes.
func (r *linksRig) next() passResult {
	r.t.Helper()
	select {
	case res := <-r.results:
		return res
	case <-time.After(5 * time.Second):
		r.t.Fatal("no pass settled")
		return passResult{}
	}
}

// health checks public health and the links-only WARN count.
func (r *linksRig) health(status component.HealthState, warns int32) {
	r.t.Helper()
	if got, n := r.c.Health().Status, r.warns.n.Load(); got != status || n != warns {
		r.t.Fatalf("health %q with %d links-only WARNs, want %q with %d", got, n, status, warns)
	}
}

// wakeClock makes the links-only clock evaluate again.
func wakeClock(c *Component) {
	c.links.mu.Lock()
	c.links.pokeLocked()
	c.links.mu.Unlock()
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

// linkedWorld is a function and a passage mentioning it.
func linkedWorld() (w *linkWorld, f, p string) {
	f, p = sysSvc+"golang.function.a-go-NewController", sysSvc+"web.chunk.p"
	return newLinkWorld(fn(f, "NewController", "a.go", "svc"), passageWith(p, "NewController")), f, p
}

// wantLink checks the passage's stored targets are exactly f.
func wantLink(t *testing.T, w *linkWorld, p, f string) {
	t.Helper()
	if got := w.links(p); !slices.Equal(got, []string{f}) {
		t.Fatalf("links = %v, want [%s]", got, f)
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

const bound = linksOnlyBound

// TestLinksOnlyRetriesIndexLagUntilASuccess: a links-only pass refused only
// because the index is behind warns nothing and runs again a retry wait
// later; a success links and leaves nothing owed, whatever is written after.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestLinksOnlyRetriesIndexLagUntilASuccess(t *testing.T) {
	w, f, p := linkedWorld()
	w.notReached = 1 << 20
	r := newLinksRig(t, w, nil)

	sendLinksOnly(t, r.c)
	if res := r.next(); !indexBehindOnly(res.err) {
		t.Fatalf("first pass err = %v, want the index behind", res.err)
	}
	r.health("running", 0)
	w.notReached = 0
	r.advance(linksOnlyRetryWait)
	if res := r.next(); res.err != nil {
		t.Fatalf("retried pass err = %v, want success", res.err)
	}
	wantLink(t, w, p, f)
	w.put(fn(sysSvc+"golang.function.b-go-Other", "Other", "b.go", "svc"))
	if e := r.advance(bound + time.Second); !e.next.IsZero() || r.c.lifecycle.size() != 0 {
		t.Fatalf("after the success: next %v, %d queued; want nothing owed", e.next, r.c.lifecycle.size())
	}
	r.health("running", 0)
}

// TestATransientFailureWarnsAtOnceAndStillLinks: a lookup error warns and
// degrades health at once, leaves the work owed, and the retry a retry wait
// later links and restores health.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestATransientFailureWarnsAtOnceAndStillLinks(t *testing.T) {
	w, f, p := linkedWorld()
	w.lookupErr = errors.New("lookup broken")
	r := newLinksRig(t, w, nil)

	sendLinksOnly(t, r.c)
	if res := r.next(); res.err == nil || indexBehindOnly(res.err) {
		t.Fatalf("first pass err = %v, want a lookup error", res.err)
	}
	r.health("degraded", 1)
	w.lookupErr = nil
	r.advance(linksOnlyRetryWait)
	if res := r.next(); res.err != nil {
		t.Fatalf("retry: %v, want success", res.err)
	}
	wantLink(t, w, p, f)
	r.health("running", 1)
}

// TestASuccessCoversRequestsAcceptedBeforeItsDequeue: requests accepted
// before a pass leaves the queue are covered by its success; one accepted
// while it runs stays owed from its own arrival and gets a pass of its own.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestASuccessCoversRequestsAcceptedBeforeItsDequeue(t *testing.T) {
	t.Run("before", func(t *testing.T) {
		w, f, p := linkedWorld()
		r := newLinksRig(t, w, nil)
		listing, release := holdFirstListing(w)
		if _, err := send(t, r.c, lifecycleReq("svc")); err != nil {
			t.Fatal(err)
		}
		<-listing // a regular pass holds the worker
		sendLinksOnly(t, r.c)
		r.at(10 * time.Second)
		sendLinksOnly(t, r.c) // merges with the first
		close(release)
		r.next() // the regular pass
		if res := r.next(); res.err != nil || !res.req.LinksOnly {
			t.Fatalf("links-only pass: %v, want success", res.err)
		}
		wantLink(t, w, p, f)
		if e := r.advance(10*time.Second + bound); !e.next.IsZero() || len(r.results) != 0 {
			t.Fatalf("next %v, %d more passes; want nothing owed after the one links-only pass", e.next, len(r.results))
		}
	})
	t.Run("during", func(t *testing.T) {
		w, f, p := linkedWorld()
		r := newLinksRig(t, w, nil)
		listing, release := holdFirstListing(w)
		sendLinksOnly(t, r.c) // A
		<-listing
		r.at(10 * time.Second)
		sendLinksOnly(t, r.c) // B, accepted while A's pass runs
		close(release)
		if res := r.next(); res.err != nil {
			t.Fatalf("A's pass: %v, want success", res.err)
		}
		if res := r.next(); res.err != nil || errors.Is(res.err, errNoPass) {
			t.Fatalf("B: %v, want a pass of its own that succeeds", res.err)
		}
		wantLink(t, w, p, f)
		if e := r.advance(10*time.Second + bound); !e.next.IsZero() {
			t.Fatalf("next %v, want nothing owed", e.next)
		}
		r.health("running", 0)
	})
}

// lagging starts a rig where A (at 0) and B (at 10 s, before A's retry is
// due) both failed on index lag, so the alarm (A's 30 minutes) comes 10 s
// before the stop (B's), and the shared retry is due at 40 s.
func lagging(t *testing.T) (*linksRig, *linkWorld, string, string) {
	t.Helper()
	w, f, p := linkedWorld()
	w.notReached = 1 << 20
	r := newLinksRig(t, w, nil)
	sendLinksOnly(t, r.c)
	r.next()
	r.at(10 * time.Second)
	sendLinksOnly(t, r.c)
	r.next()
	r.health("running", 0)
	return r, w, f, p
}

// TestTheAlarmComesAtTheOldestRequestsBound: index lag 30 minutes after the
// oldest uncovered request warns and degrades health then, whether the work
// is running, waiting for the run gate or queued; a later links-only success
// clears it and nothing is reported after.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestTheAlarmComesAtTheOldestRequestsBound(t *testing.T) {
	recovers := func(t *testing.T, r *linksRig, w *linkWorld, f, p string) {
		t.Helper()
		wantLink(t, w, p, f)
		r.health("running", 1)
		if e := r.advance(bound + 20*time.Minute); !e.next.IsZero() {
			t.Fatalf("after the success: next %v, want nothing owed", e.next)
		}
		r.health("running", 1)
	}
	t.Run("running", func(t *testing.T) {
		r, w, f, p := lagging(t)
		listing, release := holdFirstListing(w)
		r.advance(bound - time.Second) // the retry comes due and its pass lists
		<-listing
		r.advance(bound)
		r.health("degraded", 1)
		w.notReached = 0
		close(release)
		if res := r.next(); res.err != nil {
			t.Fatalf("pass: %v, want success", res.err)
		}
		recovers(t, r, w, f, p)
	})
	t.Run("gate", func(t *testing.T) {
		r, w, f, p := lagging(t)
		releaseGate, err := r.c.runGate.acquire(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		r.advance(bound - time.Second) // the retry is queued and waits for the gate
		r.advance(bound)
		r.health("degraded", 1)
		w.notReached = 0
		releaseGate()
		if res := r.next(); res.err != nil {
			t.Fatalf("pass: %v, want success", res.err)
		}
		recovers(t, r, w, f, p)
	})
	t.Run("queued", func(t *testing.T) {
		r, w, f, p := lagging(t)
		listing, release := holdFirstListing(w)
		if _, err := send(t, r.c, lifecycleReq("svc")); err != nil {
			t.Fatal(err)
		}
		<-listing
		r.advance(bound - time.Second) // the retry queues behind the regular pass
		r.advance(bound)
		r.health("degraded", 1)
		w.notReached = 0
		close(release)
		r.next() // the regular pass
		if res := r.next(); res.err != nil || !res.req.LinksOnly {
			t.Fatalf("links-only pass: %v, want success", res.err)
		}
		recovers(t, r, w, f, p)
	})
}

// TestTheAlarmIsRaisedOnce: after the oldest request's alarm, an ordinary
// success clears the condition; while the work is still owed, a later clock
// evaluation does not raise the same alarm again.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestTheAlarmIsRaisedOnce(t *testing.T) {
	r, w, _, _ := lagging(t)
	r.advance(bound) // the alarm; the retry due since 40 s fails again
	if res := r.next(); !indexBehindOnly(res.err) {
		t.Fatalf("retry: %v, want the index behind", res.err)
	}
	r.health("degraded", 1)
	w.notReached = 0
	if _, err := send(t, r.c, lifecycleReq("svc")); err != nil {
		t.Fatal(err)
	}
	if res := r.next(); res.err != nil {
		t.Fatalf("regular pass: %v", res.err)
	}
	r.health("running", 1)
	if e := r.advance(bound + 5*time.Second); e.next.IsZero() {
		t.Fatal("the work stopped being owed without a links-only success")
	}
	r.health("running", 1)
}

// TestAnAlarmAndACoveringSuccessAreOrdered: the alarm and a covering success
// are ordered under one lock (#662): a success just before the oldest bound
// leaves no alarm; an alarm just before a success is cleared by it, and
// nothing is reported after.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestAnAlarmAndACoveringSuccessAreOrdered(t *testing.T) {
	r, w, f, p := lagging(t)
	listing, release := holdFirstListing(w)
	r.advance(bound - time.Second)
	<-listing
	w.notReached = 0
	close(release)
	if res := r.next(); res.err != nil {
		t.Fatalf("pass: %v, want success", res.err)
	}
	if e := r.advance(bound); !e.next.IsZero() {
		t.Fatalf("at the oldest bound after a covering success: next %v, want nothing owed", e.next)
	}
	wantLink(t, w, p, f)
	r.health("running", 0)
}

// TestAYoungerRequestKeepsItsOwn30Minutes: the first request's pass is held
// in its listing while 255 more arrive at once and a 257th one second before
// their 30 minutes. The alarm comes at their 30 minutes; the index catches up
// 20 minutes later and the next pass links, restoring health.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestAYoungerRequestKeepsItsOwn30Minutes(t *testing.T) {
	w, f, p := linkedWorld()
	w.notReached = 1 << 20
	r := newLinksRig(t, w, nil)
	listing, release := holdFirstListing(w)
	sendLinksOnly(t, r.c)
	<-listing // the first pass has left the queue
	for range lifecycleQueueLimit - 1 {
		sendLinksOnly(t, r.c)
	}
	r.at(bound - time.Second)
	sendLinksOnly(t, r.c) // the 257th
	if n := r.c.lifecycle.size(); n != 1 {
		t.Fatalf("%d queued, want the later requests merged into one", n)
	}
	close(release)
	for range 2 { // the first pass, and the merged one after it
		if res := r.next(); !indexBehindOnly(res.err) {
			t.Fatalf("links-only pass: %v, want the index behind", res.err)
		}
	}
	r.advance(bound)
	r.health("degraded", 1)
	w.notReached = 0
	r.advance(bound + 20*time.Minute)
	if res := r.next(); res.err != nil {
		t.Fatalf("pass after the index caught up: %v, want success", res.err)
	}
	wantLink(t, w, p, f)
	r.health("running", 1)
}

// TestRetryingStops30MinutesAfterTheNewestRequest: still failing at the
// newest request's 30 minutes, the work is retired: no further pass, health
// stays degraded and no further WARN; a new request starts again.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestRetryingStops30MinutesAfterTheNewestRequest(t *testing.T) {
	r, w, _, _ := lagging(t)
	r.advance(bound) // the alarm; the retry due since 40 s runs
	if res := r.next(); !indexBehindOnly(res.err) {
		t.Fatalf("retry: %v, want the index behind", res.err)
	}
	r.health("degraded", 1)
	e := r.advance(bound + 10*time.Second)
	if !e.next.IsZero() || r.c.lifecycle.size() != 0 || len(r.results) != 0 {
		t.Fatalf("at the newest bound: next %v, %d queued, %d passes; want retired", e.next, r.c.lifecycle.size(), len(r.results))
	}
	r.health("degraded", 1)
	w.notReached = 0
	sendLinksOnly(t, r.c)
	if res := r.next(); res.err != nil {
		t.Fatalf("a new request: %v, want success", res.err)
	}
	r.health("running", 1)
}

// TestARetryMeetingAFullQueueTriesAgain: a retry that finds the queue full is
// tried again a retry wait later, reports nothing and moves no bound; a
// covering success in between leaves that retry nothing to run (#662).
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestARetryMeetingAFullQueueTriesAgain(t *testing.T) {
	w, f, p := linkedWorld()
	w.notReached = 1 << 20
	r := newLinksRig(t, w, nil)
	sendLinksOnly(t, r.c)
	r.next()
	listing, release := holdFirstListing(w)
	if _, err := send(t, r.c, lifecycleReq("held")); err != nil {
		t.Fatal(err)
	}
	<-listing
	for i := range lifecycleQueueLimit {
		if _, err := send(t, r.c, lifecycleReq(fmt.Sprint("s", i))); err != nil {
			t.Fatal(err)
		}
	}
	e := r.advance(linksOnlyRetryWait)
	if want := time.Unix(0, int64(2*linksOnlyRetryWait)); !e.next.Equal(want) {
		t.Fatalf("after a full queue: next %v, want the retry a retry wait later", e.next)
	}
	r.health("running", 0)
	w.notReached = 0
	close(release)
	for range lifecycleQueueLimit + 1 {
		r.next()
	}
	r.at(40 * time.Second)
	sendLinksOnly(t, r.c) // B covers A
	if res := r.next(); res.err != nil {
		t.Fatalf("B: %v, want success", res.err)
	}
	if e := r.advance(2 * linksOnlyRetryWait); !e.next.IsZero() || r.c.lifecycle.size() != 0 {
		t.Fatalf("A's retry after B's success: next %v, %d queued; want nothing to run", e.next, r.c.lifecycle.size())
	}
	wantLink(t, w, p, f)
	r.health("running", 0)
}

// TestStopJoinsAWaitingRetry: public Stop with a retry waiting on the clock
// returns after joining the clock and the worker, without panic; time moving
// on afterwards runs no pass and reports nothing.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestStopJoinsAWaitingRetry(t *testing.T) {
	w, _, _ := linkedWorld()
	w.notReached = 1 << 20
	r := newLinksRig(t, w, nil)
	sendLinksOnly(t, r.c)
	r.next()
	e := r.advance(time.Second) // the clock waits for the retry
	if e.next.IsZero() {
		t.Fatal("no retry waits on the clock")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.c.Stop(ctx); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := r.c.workers.Wait(ctx); err != nil {
		t.Fatalf("Stop returned before joining the clock and worker: %v", err)
	}
	r.at(bound + time.Hour)
	wakeClock(r.c)
	if len(r.results) != 0 || r.c.lifecycle.size() != 0 || r.warns.n.Load() != 0 {
		t.Fatalf("after Stop: %d passes, %d queued, %d WARNs; want none", len(r.results), r.c.lifecycle.size(), r.warns.n.Load())
	}
}

// TestOrdinaryLifecycleRequestsAreUnchanged: an ordinary request's failure
// warns and degrades health as before, the links-only clock never runs it
// again, and a later success clears it.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestOrdinaryLifecycleRequestsAreUnchanged(t *testing.T) {
	w, _, _ := linkedWorld()
	w.beforeList = func(context.Context) error { return errors.New("listing broken") }
	r := newLinksRig(t, w, nil)
	if _, err := send(t, r.c, lifecycleReq("svc")); err != nil {
		t.Fatal(err)
	}
	if res := r.next(); res.err == nil {
		t.Fatal("ordinary pass succeeded, want it to fail")
	}
	if r.c.Health().Status != "degraded" {
		t.Fatalf("health %q, want degraded", r.c.Health().Status)
	}
	if e := r.advance(bound + time.Hour); !e.next.IsZero() || r.c.lifecycle.size() != 0 || len(r.results) != 0 {
		t.Fatalf("next %v, %d queued, %d passes; want the clock to leave it alone", e.next, r.c.lifecycle.size(), len(r.results))
	}
	w.beforeList = nil
	if _, err := send(t, r.c, lifecycleReq("svc")); err != nil {
		t.Fatal(err)
	}
	if res := r.next(); res.err != nil || r.c.Health().Status != "running" {
		t.Fatalf("second pass: %v, health %q; want success and running", res.err, r.c.Health().Status)
	}
}

// TestALinksOnlyPassCutAtItsStopWritesNothing: a pass whose listing is still
// running when retrying stops ends without linking and without a WARN of its
// own; the clock reports the stop.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestALinksOnlyPassCutAtItsStopWritesNothing(t *testing.T) {
	w, _, p := linkedWorld()
	var endedByDeadline atomic.Bool
	w.beforeList = func(ctx context.Context) error {
		select { // the listing outlasts the stop
		case <-ctx.Done():
			endedByDeadline.Store(true)
			return ctx.Err()
		case <-time.After(10 * time.Second):
			return errors.New("the listing outlived its pass's stop")
		}
	}
	// The fake clock stays at the arrival; the pass's own context still ends
	// in real time, 50 ms in, while the listing runs.
	r := newLinksRig(t, w, func(c *Component) { c.linksBound = 50 * time.Millisecond })
	sendLinksOnly(t, r.c)
	if res := r.next(); res.err == nil || !endedByDeadline.Load() {
		t.Fatalf("a pass that read across its stop: %v, cut %v; want cut", res.err, endedByDeadline.Load())
	}
	r.health("running", 0)
	if e := r.advance(50 * time.Millisecond); !e.next.IsZero() {
		t.Fatalf("at the stop: next %v, want retired", e.next)
	}
	if got := w.links(p); len(got) != 0 {
		t.Fatalf("links %v, want none", got)
	}
	r.health("degraded", 1)
}

// TestRoundSixLostLinkHistories: A lags; a lookup error then fails a pass
// covering A, with another request already queued behind it, or with A's
// retry still waiting after B, accepted 400 ms after A, fails. The failure
// warns at once; once the lookup works again within the budget, the next pass
// writes A's exact NewController link and clears the failing condition.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestRoundSixLostLinkHistories(t *testing.T) {
	t.Run("queued", func(t *testing.T) {
		w, f, p := linkedWorld()
		w.notReached = 1 << 20
		r := newLinksRig(t, w, nil)
		sendLinksOnly(t, r.c) // A
		r.next()
		listing, release := holdFirstListing(w)
		r.advance(linksOnlyRetryWait) // A's retry pass runs
		<-listing
		r.at(linksOnlyRetryWait + 400*time.Millisecond)
		sendLinksOnly(t, r.c) // B, queued behind it
		if n := r.c.lifecycle.size(); n != 1 {
			t.Fatalf("%d queued, want B", n)
		}
		gate := holdGateAfter(r.c, func(req graph.LifecycleRunRequest) bool { return req.LinksOnly })
		w.notReached, w.lookupErr = 0, errors.New("lookup broken")
		close(release)
		if res := r.next(); res.err == nil || indexBehindOnly(res.err) {
			t.Fatalf("running pass: %v, want a lookup error", res.err)
		}
		r.health("degraded", 1)
		releaseGate := <-gate
		w.lookupErr = nil
		releaseGate()
		if res := r.next(); res.err != nil {
			t.Fatalf("queued request: %v, want success", res.err)
		}
		wantLink(t, w, p, f)
		r.health("running", 1)
	})
	t.Run("asleep", func(t *testing.T) {
		w, f, p := linkedWorld()
		w.notReached = 1 << 20
		r := newLinksRig(t, w, nil)
		sendLinksOnly(t, r.c) // A
		r.next()
		r.at(400 * time.Millisecond)
		w.notReached, w.lookupErr = 0, errors.New("lookup broken")
		sendLinksOnly(t, r.c) // B, while A's retry waits
		if res := r.next(); res.err == nil || indexBehindOnly(res.err) {
			t.Fatalf("B: %v, want a lookup error", res.err)
		}
		r.health("degraded", 1)
		w.lookupErr = nil
		r.advance(400*time.Millisecond + linksOnlyRetryWait)
		if res := r.next(); res.err != nil {
			t.Fatalf("retry: %v, want success", res.err)
		}
		wantLink(t, w, p, f)
		r.health("running", 1)
	})
}

// TestRoundFiveOrdinaryRecoveryStaysRecovered: one lookup error warns at
// once; a regular pass writes the link and restores health; the scheduled
// links-only retry succeeds; past the original 30 minutes the link remains,
// health stays running and no second WARN is logged.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestRoundFiveOrdinaryRecoveryStaysRecovered(t *testing.T) {
	w, f, p := linkedWorld()
	w.lookupErr = errors.New("lookup broken")
	r := newLinksRig(t, w, nil)
	sendLinksOnly(t, r.c)
	r.next()
	r.health("degraded", 1)
	w.lookupErr = nil
	if _, err := send(t, r.c, lifecycleReq("svc")); err != nil {
		t.Fatal(err)
	}
	if res := r.next(); res.err != nil {
		t.Fatalf("regular pass: %v", res.err)
	}
	wantLink(t, w, p, f)
	r.health("running", 1)
	r.advance(linksOnlyRetryWait)
	if res := r.next(); res.err != nil {
		t.Fatalf("scheduled retry: %v, want success", res.err)
	}
	if e := r.advance(bound + time.Second); !e.next.IsZero() {
		t.Fatalf("past the original deadline: next %v, want nothing owed", e.next)
	}
	wantLink(t, w, p, f)
	r.health("running", 1)
}

// TestACoveredRetryStartsNoScan: A fails on index lag and its retry is due
// at 30 s; B, accepted at 10 s, succeeds and covers A. When A's retry time
// comes, nothing is queued and nothing lists.
// spec: entity-staleness / A links-only lifecycle request links without judging
func TestACoveredRetryStartsNoScan(t *testing.T) {
	w, f, p := linkedWorld()
	w.notReached = 1 << 20
	r := newLinksRig(t, w, nil)
	sendLinksOnly(t, r.c) // A
	r.next()
	w.notReached = 0
	r.at(10 * time.Second)
	sendLinksOnly(t, r.c) // B
	if res := r.next(); res.err != nil {
		t.Fatalf("B: %v, want success", res.err)
	}
	listings := w.listings
	if e := r.advance(linksOnlyRetryWait); !e.next.IsZero() || r.c.lifecycle.size() != 0 || w.listings != listings {
		t.Fatalf("at A's retry time: next %v, %d queued, listings %d -> %d; want nothing", e.next, r.c.lifecycle.size(), listings, w.listings)
	}
	wantLink(t, w, p, f)
	r.health("running", 0)
}

// TestALinksOnlyListingTheStoreWroteUnderIsRetried: a key overwritten while
// the pass lists can be left out of the listing (semengine#821). With the
// passage, its sole target or the target's qualifier left out, and the store
// written meanwhile or either head read around the listing failed, the pass
// does not succeed and, not being index lag, warns at once; its retry, with
// two equal head reads, links and restores health.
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
				reads := 0
				r := newLinksRig(t, w, func(c *Component) {
					c.entityHead = func(context.Context) (uint64, error) {
						reads++
						return mode.read(reads, w)
					}
				})

				sendLinksOnly(t, r.c)
				if r := r.next(); !errors.Is(r.err, errListingMoved) {
					t.Fatalf("pass with its listing unproven: %v, want errListingMoved", r.err)
				}
				r.health("degraded", 1) // not index lag: no grace
				if got := w.links(p); len(got) != 0 {
					t.Fatalf("links after the moved pass = %v", got)
				}
				delete(w.omit, omitted)
				r.advance(linksOnlyRetryWait)
				if r := r.next(); r.err != nil {
					t.Fatalf("retry over a quiet store: %v", r.err)
				}
				wantLink(t, w, p, target)
				r.health("running", 1)
			})
		}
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
