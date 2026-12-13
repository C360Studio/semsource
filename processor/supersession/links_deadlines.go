package supersession

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/c360studio/semsource/graph"
)

// linksOwed is the links-only work the service owes (one-shot-relationship-
// links D5, option B). Every links-only request asks for the same
// authority-wide pass, so one record and one clock serve them all: no request
// or pass owns a retry. Acceptance, coverage and every report hold mu, so a
// stale alarm cannot follow the success that covered it.
type linksOwed struct {
	mu sync.Mutex
	// owedSince is the arrival of the oldest request no successful pass has
	// covered; zero when nothing is owed.
	owedSince time.Time
	// sincePass is the arrival of the first request accepted since the last
	// links-only dequeue: what a success of that pass leaves owed.
	sincePass time.Time
	// lastAdmit is the newest uncovered arrival; retrying stops at it plus
	// the bound. Only an accepted request moves it.
	lastAdmit time.Time
	// retryAt is when the clock queues the request again; zero when no
	// failed pass waits for one.
	retryAt time.Time
	// alarmed records that owedSince's alarm was raised.
	alarmed bool
	// idle is the outcome reported while nothing is owed (doc-links-status
	// D3): none_requested from Start (empty means that), gave_up once the
	// clock stops retrying, reconciled once a success leaves nothing owed. A
	// new admission makes work owed, which takes precedence.
	idle string
	wake chan struct{}
}

// Fixed reasons on the status surface (doc-links-status D3); the log line
// that settled each state carries its cause.
const (
	linksReasonPending  = "links-only pass owed, not yet run"
	linksReasonRetrying = "links pass failed, waiting for retry"
	linksReasonGaveUp   = "links-only retrying stopped at its bound; doc links stay unwritten until a new request"
)

// snapshot reports the links-only work for the status surface: retrying while
// a failed pass waits for its retry, pending while other work is owed, else
// the idle outcome.
func (o *linksOwed) snapshot() graph.LinksStatus {
	o.mu.Lock()
	defer o.mu.Unlock()
	switch {
	case !o.owedSince.IsZero() && !o.retryAt.IsZero():
		return graph.LinksStatus{State: graph.LinksRetrying, Reason: linksReasonRetrying}
	case !o.owedSince.IsZero():
		return graph.LinksStatus{State: graph.LinksPending, Reason: linksReasonPending}
	case o.idle == graph.LinksGaveUp:
		return graph.LinksStatus{State: graph.LinksGaveUp, Reason: linksReasonGaveUp}
	case o.idle == graph.LinksReconciled:
		return graph.LinksStatus{State: graph.LinksReconciled}
	default:
		return graph.LinksStatus{State: graph.LinksNoneRequested}
	}
}

// wakeLocked returns the clock's wake-up channel; o.mu must be held.
func (o *linksOwed) wakeLocked() chan struct{} {
	if o.wake == nil {
		o.wake = make(chan struct{}, 1)
	}
	return o.wake
}

// pokeLocked makes the clock evaluate again; o.mu must be held.
func (o *linksOwed) pokeLocked() {
	select {
	case o.wakeLocked() <- struct{}{}:
	default:
	}
}

// admit runs push, the request's admission to the queue, and records the
// request as owed from now when push accepts it, under o.mu so a pass
// dequeued after the push sees it.
func (o *linksOwed) admit(now time.Time, push func() (bool, error)) (merged bool, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if merged, err = push(); err != nil {
		return merged, err
	}
	if o.owedSince.IsZero() {
		o.owedSince, o.alarmed = now, false
	}
	if o.sincePass.IsZero() {
		o.sincePass = now
	}
	if now.After(o.lastAdmit) {
		o.lastAdmit = now
	}
	o.pokeLocked()
	return merged, nil
}

// take starts a links-only pass: it returns the time retrying stops, which
// bounds the pass, or false when nothing is owed, and the pass is dropped
// unscanned. The pass will cover every request accepted before now.
func (o *linksOwed) take(bound time.Duration) (stop time.Time, ok bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.owedSince.IsZero() {
		return time.Time{}, false
	}
	o.sincePass, o.retryAt = time.Time{}, time.Time{}
	return o.lastAdmit.Add(bound), true
}

// covered settles a successful links-only pass: what was accepted after its
// dequeue stays owed from its own arrival, and settled (clearing health) runs
// under o.mu. A pass settling after the clock stopped changes nothing. The clock is woken, since the oldest owed arrival, and so the
// alarm, has moved.
func (o *linksOwed) covered(settled func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.owedSince.IsZero() {
		// The clock stopped retrying while this pass was settling: the stop
		// is reported and stays (gave_up, degraded health) until a new
		// admission, as failed leaves it (doc-links-status D3, #693 review).
		return
	}
	o.owedSince, o.alarmed = o.sincePass, false
	if o.owedSince.IsZero() {
		o.lastAdmit, o.retryAt = time.Time{}, time.Time{}
		o.idle = graph.LinksReconciled
	}
	settled()
	o.pokeLocked()
}

// failed settles a failed links-only pass: the work stays owed and the clock
// queues the request again at retryAt. Unless grace, report runs at once,
// under o.mu.
func (o *linksOwed) failed(retryAt time.Time, grace bool, report func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.owedSince.IsZero() {
		return
	}
	o.retryAt = retryAt
	if !grace {
		report()
	}
	o.pokeLocked()
}

// linksClockEvents are what one clock evaluation does under linksOwed.tick.
type linksClockEvents struct {
	alarm, stop func() // reports, run under o.mu
	push        func() error
}

// tick is one clock evaluation at now: at lastAdmit + bound it reports and
// zeroes the record; at owedSince + bound it raises the alarm once; at
// retryAt it queues the request again, or on a full queue tries again a
// retry wait later. It returns when it must evaluate next, zero for never.
func (o *linksOwed) tick(now time.Time, bound, retryWait time.Duration, ev linksClockEvents) time.Time {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.owedSince.IsZero() {
		return time.Time{}
	}
	if !now.Before(o.lastAdmit.Add(bound)) {
		ev.stop()
		o.clearLocked()
		o.idle = graph.LinksGaveUp
		return time.Time{}
	}
	if !o.alarmed && !now.Before(o.owedSince.Add(bound)) {
		o.alarmed = true
		ev.alarm()
	}
	if !o.retryAt.IsZero() && !now.Before(o.retryAt) {
		o.retryAt = time.Time{}
		if err := ev.push(); errors.Is(err, errLifecycleQueueFull) {
			o.retryAt = now.Add(retryWait)
		}
	}
	next := o.lastAdmit.Add(bound)
	if !o.alarmed {
		next = earlier(next, o.owedSince.Add(bound))
	}
	if !o.retryAt.IsZero() {
		next = earlier(next, o.retryAt)
	}
	return next
}

// earlier returns the earlier of a and b.
func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// clearLocked forgets the record; o.mu must be held.
func (o *linksOwed) clearLocked() {
	o.owedSince, o.sincePass, o.lastAdmit, o.retryAt, o.alarmed = time.Time{}, time.Time{}, time.Time{}, time.Time{}, false
}

// reset forgets the record and the idle outcome, as Start discards the queue.
func (o *linksOwed) reset() {
	o.mu.Lock()
	o.clearLocked()
	o.idle = ""
	o.mu.Unlock()
}

// admitLinksOnly queues a normalized links-only request and records it owed.
func (c *Component) admitLinksOnly(req graph.LifecycleRunRequest) (merged bool, err error) {
	return c.links.admit(c.clock(), func() (bool, error) { return c.lifecycle.push(req) })
}

// runQueuedPass runs one dequeued request and settles its outcome. A
// links-only request runs only while work is owed, bounded by the time
// retrying stops; its failure leaves the work owed for the clock to retry. It
// reports false when ctx ended, as Stop does.
func (c *Component) runQueuedPass(ctx context.Context, req graph.LifecycleRunRequest) bool {
	passCtx := ctx
	if req.LinksOnly {
		stop, ok := c.links.take(c.linksOnlyBound())
		if !ok {
			return true // covered: dropped before it scans
		}
		left := stop.Sub(c.clock())
		if left <= 0 {
			return true // the clock reports the stop
		}
		var cancel context.CancelFunc
		passCtx, cancel = context.WithTimeout(ctx, left)
		defer cancel()
	}
	resp, err := c.runLifecyclePass(passCtx, req)
	if hook := c.onLifecyclePass; hook != nil {
		hook(req, resp, err)
	}
	if ctx.Err() != nil {
		return false // stopping: a cancelled pass is not a failing one
	}
	switch {
	case req.LinksOnly && err != nil:
		// Index lag alone, and a pass cut at the stop time, which the clock
		// reports, wait for the clock; any other failure, a listing the
		// store wrote under included, warns at once. All stay owed and run
		// again a retry wait later (D5, ruling 1(a)).
		grace := indexBehindOnly(err) || passCtx.Err() != nil
		c.logger.Info("links-only lifecycle pass failed; retrying", "org", req.Org,
			"retry_in", linksOnlyRetryWait, "error", err)
		c.links.failed(c.clock().Add(linksOnlyRetryWait), grace, func() {
			c.lifecycleFailing.Enter(c.logger,
				"links-only lifecycle pass is failing — doc links lag until it succeeds",
				"org", req.Org, "error", err)
		})
	case req.LinksOnly:
		c.links.covered(func() { c.lifecycleFailing.Clear(c.logger, "staleness lifecycle pass recovered") })
	case err != nil:
		// The requester was told "accepted" and learns of a failure only
		// here. Edge-triggered (ADR-0011): a run of failures is one WARN.
		c.lifecycleFailing.Enter(c.logger,
			"staleness lifecycle pass is failing — retractions may linger, or doc links lag",
			"org", req.Org, "systems", req.Systems, "reason", req.Reason, "root_path", req.RootPath, "error", err)
	default:
		c.lifecycleFailing.Clear(c.logger, "staleness lifecycle pass recovered")
	}
	return true
}

// runLinksClock is the one links-only clock (D5): it raises the alarm 30
// minutes after the oldest uncovered request, whatever holds the queue, the
// run gate or a pass; queues the request again when a failed pass's retry
// comes due; and stops retrying 30 minutes after the newest. It runs beside
// the worker on the run context, which Stop cancels before joining both.
func (c *Component) runLinksClock(ctx context.Context) {
	c.links.mu.Lock()
	wake := c.links.wakeLocked()
	c.links.mu.Unlock()
	req := graph.LinksOnlyRequest(c.authority.Org)
	ev := linksClockEvents{
		alarm: func() {
			c.lifecycleFailing.Enter(c.logger,
				"links-only work still owed 30 minutes after the oldest request — doc links lag",
				"org", req.Org, "bound", c.linksOnlyBound())
		},
		stop: func() {
			c.lifecycleFailing.Enter(c.logger,
				"links-only work not done within its bound — doc links stay unwritten",
				"org", req.Org, "bound", c.linksOnlyBound())
		},
		push: func() error {
			_, err := c.lifecycle.push(req)
			return err
		},
	}
	for {
		now := c.clock()
		next := c.links.tick(now, c.linksOnlyBound(), linksOnlyRetryWait, ev)
		if hook := c.onLinksWatched; hook != nil {
			hook(now, next)
		}
		var timer <-chan time.Time
		stopTimer := func() {}
		if !next.IsZero() {
			d := max(0, next.Sub(now))
			if c.clockAfter != nil {
				timer = c.clockAfter(d)
			} else {
				t := time.NewTimer(d)
				timer, stopTimer = t.C, func() { t.Stop() }
			}
		}
		select {
		case <-ctx.Done():
			stopTimer()
			return
		case <-wake:
		case <-timer:
		}
		stopTimer()
	}
}

// Links-only retry bounds (one-shot-relationship-links D5): a pass that fails
// only because the graph index is behind is asked again linksOnlyRetryWait
// later, until linksOnlyBound after the request arrived.
const (
	linksOnlyRetryWait = 30 * time.Second
	linksOnlyBound     = 30 * time.Minute
)

// linksOnlyBound is the links-only deadline's length; a test shortens it.
func (c *Component) linksOnlyBound() time.Duration {
	if c.linksBound > 0 {
		return c.linksBound
	}
	return linksOnlyBound
}

// indexBehindOnly reports whether every failure err joins is the graph index
// behind the asked revision or still building.
func indexBehindOnly(err error) bool {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		errs := joined.Unwrap()
		for _, e := range errs {
			if !indexBehindOnly(e) {
				return false
			}
		}
		return len(errs) > 0
	}
	return isIndexBehind(err)
}

// clock is the links-only bound's clock; nil now means time.Now.
func (c *Component) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// handleLinksStatus answers graph.LinksStatusSubject with the links-only work
// owed (doc-links-status D1); the request body is ignored.
func (c *Component) handleLinksStatus(_ context.Context, _ []byte) ([]byte, error) {
	return json.Marshal(c.links.snapshot())
}
