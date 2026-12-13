package supersession

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semsource/graph"
)

// wantLinksState asserts o's snapshot state, and whether it carries a reason.
func wantLinksState(t *testing.T, o *linksOwed, step, state string, withReason bool) {
	t.Helper()
	got := o.snapshot()
	if got.State != state {
		t.Fatalf("%s: state = %q, want %q", step, got.State, state)
	}
	if (got.Reason != "") != withReason {
		t.Fatalf("%s: reason = %q, want reason present = %v", step, got.Reason, withReason)
	}
}

// TestLinksSnapshotTransitions walks the staleness service's links states:
// none_requested from Start, pending once a request is accepted, retrying
// while a failed pass waits, reconciled once a success covers everything,
// gave_up at the stop, and a later request reopening work without itself
// reconciling.
// spec: ingestion-readiness / Status reports whether doc-to-code links have landed
func TestLinksSnapshotTransitions(t *testing.T) {
	const bound, wait = 30 * time.Minute, 30 * time.Second
	t0 := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	accept := func() (bool, error) { return false, nil }
	ev := linksClockEvents{alarm: func() {}, stop: func() {}, push: func() error { return nil }}

	var o linksOwed
	wantLinksState(t, &o, "start", graph.LinksNoneRequested, false)

	if _, err := o.admit(t0, accept); err != nil {
		t.Fatal(err)
	}
	wantLinksState(t, &o, "accepted", graph.LinksPending, true)

	if _, ok := o.take(bound); !ok {
		t.Fatal("take: nothing owed")
	}
	o.failed(t0.Add(time.Minute), true, func() {})
	wantLinksState(t, &o, "failed pass", graph.LinksRetrying, true)

	o.tick(t0.Add(time.Minute), bound, wait, ev) // the retry is queued again
	wantLinksState(t, &o, "retry queued", graph.LinksPending, true)

	o.take(bound)
	o.covered(func() {})
	wantLinksState(t, &o, "covered", graph.LinksReconciled, false)

	// A request accepted while a pass runs stays owed after that pass.
	o.admit(t0.Add(2*time.Minute), accept)
	o.take(bound)
	o.admit(t0.Add(3*time.Minute), accept)
	o.covered(func() {})
	wantLinksState(t, &o, "covered with later request owed", graph.LinksPending, true)

	// Retrying stops at the newest request plus the bound.
	o.take(bound)
	o.failed(t0.Add(4*time.Minute), true, func() {})
	o.tick(t0.Add(3*time.Minute+bound), bound, wait, ev)
	wantLinksState(t, &o, "stopped", graph.LinksGaveUp, true)

	// The next accepted request reopens work; it does not reconcile.
	o.admit(t0.Add(time.Hour), accept)
	wantLinksState(t, &o, "accepted after stop", graph.LinksPending, true)
	o.take(bound)
	o.covered(func() {})
	wantLinksState(t, &o, "covered after stop", graph.LinksReconciled, false)

	o.reset()
	wantLinksState(t, &o, "restart", graph.LinksNoneRequested, false)
}

// TestLinksStatusReply: the request/reply handler answers with the snapshot.
// spec: ingestion-readiness / Status reports whether doc-to-code links have landed
func TestLinksStatusReply(t *testing.T) {
	c := &Component{}
	c.links.admit(time.Now(), func() (bool, error) { return false, nil })
	raw, err := c.handleLinksStatus(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got graph.LinksStatus
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	if got.State != "pending" || got.Reason == "" {
		t.Fatalf("reply = %s, want state pending with a reason", raw)
	}
}

// linksStateVia reads the state the status surface receives, through the
// request/reply handler.
func linksStateVia(t *testing.T, c *Component) string {
	t.Helper()
	raw, err := c.handleLinksStatus(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var st graph.LinksStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	return st.State
}

// TestLinksStatusFollowsTheIndexLag: a links-only pass refused because the
// index is behind reads retrying, and the passage has no link; the retry that
// succeeds writes the link, and only then does the state read reconciled.
// spec: ingestion-readiness / Status reports whether doc-to-code links have landed
func TestLinksStatusFollowsTheIndexLag(t *testing.T) {
	w, f, p := linkedWorld()
	w.notReached = 1 << 20
	r := newLinksRig(t, w, nil)
	if got := linksStateVia(t, r.c); got != "none_requested" {
		t.Fatalf("before any request: %q, want none_requested", got)
	}
	sendLinksOnly(t, r.c)
	if res := r.next(); !indexBehindOnly(res.err) {
		t.Fatalf("first pass err = %v, want the index behind", res.err)
	}
	if got := linksStateVia(t, r.c); got != "retrying" {
		t.Fatalf("index behind: %q, want retrying", got)
	}
	if got := w.links(p); len(got) != 0 {
		t.Fatalf("links while retrying = %v, want none", got)
	}
	w.notReached = 0
	r.advance(linksOnlyRetryWait)
	if res := r.next(); res.err != nil {
		t.Fatalf("retried pass err = %v, want success", res.err)
	}
	wantLink(t, w, p, f)
	if got := linksStateVia(t, r.c); got != "reconciled" {
		t.Fatalf("after the success: %q, want reconciled", got)
	}
}

// TestLinksStatusAfterTheStop: retrying stopped at the bound reads gave_up;
// the next accepted request reads pending until its pass covers it.
// spec: ingestion-readiness / Status reports whether doc-to-code links have landed
func TestLinksStatusAfterTheStop(t *testing.T) {
	r, w, _, _ := lagging(t)
	r.advance(bound)
	r.next()
	r.advance(bound + 10*time.Second)
	if got := linksStateVia(t, r.c); got != "gave_up" {
		t.Fatalf("after the stop: %q, want gave_up", got)
	}
	// The run gate holds the new request's pass, so it is read before any
	// pass could cover it.
	release, err := r.c.runGate.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	w.notReached = 0
	sendLinksOnly(t, r.c)
	if got := linksStateVia(t, r.c); got != "pending" {
		t.Fatalf("a request after the stop: %q, want pending", got)
	}
	release()
	if res := r.next(); res.err != nil {
		t.Fatalf("the new request's pass: %v, want success", res.err)
	}
	if got := linksStateVia(t, r.c); got != "reconciled" {
		t.Fatalf("covered after the stop: %q, want reconciled", got)
	}
}

// TestALateSuccessDoesNotUndoTheStop: a links-only pass succeeds before the
// bound but settles only after the clock has stopped retrying. The state stays
// gave_up and health stays degraded until a new request is accepted; that
// request reads pending until a pass covers it (#693 review round 1). The
// wrong behaviour: the late settlement writing reconciled and clearing health
// for work the stop had given up on.
// spec: ingestion-readiness / Status reports whether doc-to-code links have landed
func TestALateSuccessDoesNotUndoTheStop(t *testing.T) {
	w, f, p := linkedWorld()
	succeeded, release := make(chan struct{}), make(chan struct{})
	var held atomic.Bool
	r := newLinksRig(t, w, func(c *Component) {
		prev := c.onLifecyclePass
		c.onLifecyclePass = func(req graph.LifecycleRunRequest, resp graph.LifecycleRunResponse, err error) {
			prev(req, resp, err)
			if req.LinksOnly && err == nil && held.CompareAndSwap(false, true) {
				close(succeeded)
				<-release // returned successfully; not yet settled
			}
		}
	})
	sendLinksOnly(t, r.c)
	<-succeeded
	wantLink(t, w, p, f)
	r.advance(bound) // the stop, while the pass waits to settle
	if got := linksStateVia(t, r.c); got != "gave_up" {
		t.Fatalf("at the stop: %q, want gave_up", got)
	}
	close(release)
	if res := r.next(); res.err != nil {
		t.Fatalf("held pass: %v, want success", res.err)
	}
	if got := linksStateVia(t, r.c); got != "gave_up" {
		t.Fatalf("settled after the stop, no admission: %q, want gave_up", got)
	}
	r.health("degraded", 1)

	gate, err := r.c.runGate.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sendLinksOnly(t, r.c)
	if got := linksStateVia(t, r.c); got != "pending" {
		t.Fatalf("a new request: %q, want pending", got)
	}
	gate()
	if res := r.next(); res.err != nil {
		t.Fatalf("the new request's pass: %v, want success", res.err)
	}
	if got := linksStateVia(t, r.c); got != "reconciled" {
		t.Fatalf("covered: %q, want reconciled", got)
	}
	r.health("running", 1)
}
