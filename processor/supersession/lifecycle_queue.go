package supersession

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/c360studio/semsource/graph"
)

// lifecycleQueueLimit bounds the pending lifecycle requests (design D2).
// Sources send at most one request per root per sweep or event, so a healthy
// deployment never reaches it; past it a request is refused, and the AST
// source retries a refused trigger on a later sweep.
const lifecycleQueueLimit = 256

var (
	errLifecycleQueueFull = errors.New("lifecycle queue full")
	// errLifecycleStopping refuses a request once Stop has sealed the queue:
	// accepted then, it would sit in a queue no worker will run. Refused, the
	// source retries it once supersession is back.
	errLifecycleStopping = errors.New("supersession stopping")
)

// lifecycleQueue is the FIFO of accepted lifecycle requests waiting for the
// one worker (design D2). The request being run is not in it, so a request
// identical to the running pass is queued rather than merged: that pass may
// already have read the state the new request is about.
//
// Stop seals it (close) and Start reopens it (open). Sealing and discarding
// happen under the same lock push takes, so no request is accepted after the
// discard: a push either lands before the seal, and is discarded with the
// rest, having been answered while the worker could still run it, or is
// refused.
type lifecycleQueue struct {
	mu      sync.Mutex
	pending []graph.LifecycleRunRequest
	wake    chan struct{}
	sealed  bool
	// linksArrived is when the pending links-only request arrived, the
	// latest arrival merged into it. Links-only requests carry only the org,
	// so at most one is ever pending (one-shot-relationship-links D5).
	linksArrived time.Time
	// linksSeq counts links-only admissions, merged ones included. A pass
	// dequeued at linksSeq n began reading after every admission up to n, so
	// its success covers them (one-shot-relationship-links, review round 1
	// finding 6).
	linksSeq uint64
}

// wakeLocked returns the worker's wake-up channel; q.mu must be held.
func (q *lifecycleQueue) wakeLocked() chan struct{} {
	if q.wake == nil {
		q.wake = make(chan struct{}, 1)
	}
	return q.wake
}

// push queues req, which must already be normalized. merged reports that an
// identical request was still pending, so nothing was added.
//
// Only a request without an Absent set merges. Such a request names an oracle
// that reads current state when its pass runs, so running it in the earlier
// slot loses nothing. An Absent set is the caller's state as of sending: merged
// into an earlier slot it would run before a different Absent request sent in
// between, which would then undo it (A{x}, B{y}, A{x} merged runs A, B, and B
// clears x).
func (q *lifecycleQueue) push(req graph.LifecycleRunRequest) (merged bool, err error) {
	return q.pushAt(req, time.Now())
}

// pushAt is push for a request that arrived at arrived: a links-only retry
// keeps its first arrival, which bounds its retries.
func (q *lifecycleQueue) pushAt(req graph.LifecycleRunRequest, arrived time.Time) (merged bool, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.sealed {
		return false, errLifecycleStopping
	}
	if req.Absent == nil && len(req.Deleted) == 0 {
		for i := range q.pending {
			if reflect.DeepEqual(q.pending[i], req) {
				if req.LinksOnly {
					q.linksSeq++
					if arrived.After(q.linksArrived) {
						q.linksArrived = arrived
					}
				}
				return true, nil
			}
		}
	}
	if len(req.Deleted) > 0 {
		// Deleted records deletes already observed, so it joins only the
		// newest pending request, and only one that already names deletes:
		// moved ahead of any other request (an Absent snapshot, another
		// root's view, overlapping systems), that request would run after it
		// and could undo it; merged into a request naming none, it would
		// change that request's own reason for unnamed paths (#458 review
		// round 3, finding 4). A contiguous burst still collapses into one.
		if n := len(q.pending); n > 0 && len(q.pending[n-1].Deleted) > 0 && sameButDeleted(q.pending[n-1], req) {
			q.pending[n-1].Deleted = unionPaths(q.pending[n-1].Deleted, req.Deleted)
			return true, nil
		}
	}
	if len(q.pending) >= lifecycleQueueLimit {
		return false, errLifecycleQueueFull
	}
	q.pending = append(q.pending, req)
	if req.LinksOnly {
		q.linksArrived = arrived
		q.linksSeq++
	}
	select {
	case q.wakeLocked() <- struct{}{}:
	default:
	}
	return false, nil
}

// dequeued is a request taken from the queue: when a links-only one arrived
// (the latest arrival merged into it) and the links-only admissions its pass
// will cover.
type dequeued struct {
	req     graph.LifecycleRunRequest
	arrived time.Time
	covers  uint64
}

// next removes and returns the oldest pending request, waiting for one until
// ctx ends.
func (q *lifecycleQueue) next(ctx context.Context) (dequeued, bool) {
	for {
		q.mu.Lock()
		if len(q.pending) > 0 {
			d := dequeued{req: q.pending[0]}
			q.pending = q.pending[1:]
			if d.req.LinksOnly {
				d.arrived, q.linksArrived = q.linksArrived, time.Time{}
				d.covers = q.linksSeq
			}
			q.mu.Unlock()
			return d, true
		}
		wake := q.wakeLocked()
		q.mu.Unlock()
		select {
		case <-ctx.Done():
			return dequeued{}, false
		case <-wake:
		}
	}
}

// discard drops every pending request. They are derived state: the next
// boot's sweep or the next event sends them again (design D4).
func (q *lifecycleQueue) discard() {
	q.mu.Lock()
	q.pending = nil
	q.linksArrived = time.Time{}
	q.mu.Unlock()
}

// close seals the queue against new requests and discards the pending ones,
// atomically with respect to push.
func (q *lifecycleQueue) close() {
	q.mu.Lock()
	q.sealed = true
	q.pending = nil
	q.linksArrived = time.Time{}
	q.mu.Unlock()
}

// open discards whatever a previous run left and accepts requests again.
func (q *lifecycleQueue) open() {
	q.mu.Lock()
	q.sealed = false
	q.pending = nil
	q.linksArrived = time.Time{}
	q.mu.Unlock()
}

func (q *lifecycleQueue) size() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.pending)
}

// normalizeLifecycleRequest makes requests that differ only in the order of
// their systems compare equal. It copies Systems rather than sorting the
// caller's slice.
func normalizeLifecycleRequest(req graph.LifecycleRunRequest) graph.LifecycleRunRequest {
	req.Systems = slices.Clone(req.Systems)
	slices.Sort(req.Systems)
	deleted := make([]string, len(req.Deleted))
	for i, p := range req.Deleted {
		deleted[i] = cleanDeleted(p)
	}
	req.Deleted = unionPaths(nil, deleted)
	return req
}

// sameButDeleted reports whether two requests are equal apart from Deleted.
// Merging Deleted into an earlier pending slot is safe, unlike Absent: it
// records deletes already observed, and the pass stats each path again when
// it runs, so a path recreated since is left alone.
func sameButDeleted(a, b graph.LifecycleRunRequest) bool {
	a.Deleted, b.Deleted = nil, nil
	return reflect.DeepEqual(a, b)
}

// unionPaths returns the sorted, de-duplicated union of a and b, nil when both
// are empty.
func unionPaths(a, b []string) []string {
	if len(a)+len(b) == 0 {
		return nil
	}
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}

// runLifecycleQueue is the one lifecycle worker: it runs queued passes in
// order on ctx, supersession's run context, with no other time limit (design
// D3), except a links-only pass's deadline (one-shot-relationship-links D5).
// Stop cancels ctx, which ends the running pass, and the pending requests are
// discarded.
func (c *Component) runLifecycleQueue(ctx context.Context) {
	defer c.lifecycle.discard()
	for {
		d, ok := c.lifecycle.next(ctx)
		if !ok {
			return
		}
		if !c.runQueuedPass(ctx, d) {
			return
		}
		if hook := c.onLifecycleSettled; hook != nil {
			hook(d.req)
		}
	}
}

// runQueuedPass runs one dequeued request and settles its outcome: health, a
// links-only retry, or what a links-only success covers. It reports false when
// ctx ended, as Stop does.
func (c *Component) runQueuedPass(ctx context.Context, d dequeued) bool {
	req := d.req
	passCtx, deadline := ctx, time.Time{}
	if req.LinksOnly {
		// The bound is a deadline from the request's arrival, held across
		// its wait for the gate, its retries and the pass's own reads: a pass
		// it would outlive is refused, never late (review round 1 finding 3).
		deadline = d.arrived.Add(c.linksOnlyBound())
		left := deadline.Sub(c.clock())
		if left <= 0 {
			c.linksPastBound(req, nil)
			return true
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
	case req.LinksOnly && err != nil && (passCtx.Err() != nil || !c.clock().Before(deadline)):
		c.linksPastBound(req, err)
	case req.LinksOnly && retryableLinksOnly(err):
		// The index catches up, and writes stop, by themselves: ask again
		// later, off the gate and the queue (one-shot-relationship-links D5).
		c.logger.Info("links-only lifecycle pass waits for the graph index; retrying",
			"org", req.Org, "retry_in", linksOnlyRetryWait, "error", err)
		c.retryLinksOnly(ctx, req, d.arrived, d.covers)
	case err != nil:
		// The requester was told "accepted" and learns of a failure only
		// here. Edge-triggered (ADR-0011): a run of failures is one WARN.
		c.lifecycleFailing.Enter(c.logger,
			"staleness lifecycle pass is failing — retractions may linger, or doc links lag",
			"org", req.Org, "systems", req.Systems, "reason", req.Reason, "root_path", req.RootPath, "error", err)
	default:
		if req.LinksOnly {
			c.coverLinksOnly(d.covers)
		}
		c.lifecycleFailing.Clear(c.logger, "staleness lifecycle pass recovered")
	}
	return true
}

// linksPastBound reports a links-only request whose deadline passed before a
// pass of it succeeded.
func (c *Component) linksPastBound(req graph.LifecycleRunRequest, err error) {
	c.lifecycleFailing.Enter(c.logger,
		"links-only lifecycle pass did not succeed within its bound — doc links stay unwritten",
		"org", req.Org, "bound", c.linksOnlyBound(), "error", err)
}

// coverLinksOnly records that a successful links-only pass covered every
// links-only admission up to covers.
func (c *Component) coverLinksOnly(covers uint64) {
	for {
		cur := c.linksCovered.Load()
		if covers <= cur || c.linksCovered.CompareAndSwap(cur, covers) {
			return
		}
	}
}

// retryableLinksOnly reports a links-only failure that resolves by itself:
// the graph index behind the asked revision, or a listing the store wrote
// under (errListingMoved).
func retryableLinksOnly(err error) bool {
	return err != nil && (indexBehindOnly(err) || errors.Is(err, errListingMoved))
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

// retryLinksOnly queues req again after linksOnlyRetryWait, keeping its
// arrival, unless ctx (the run context Stop cancels) ends first, or a
// links-only pass that began after req's admission succeeded meanwhile
// (covers): that pass read everything req asked about. The wait holds neither
// the run gate nor the queue.
func (c *Component) retryLinksOnly(ctx context.Context, req graph.LifecycleRunRequest, arrived time.Time, covers uint64) {
	c.workers.Go(func() {
		select {
		case <-ctx.Done():
			return
		case <-c.afterFn()(linksOnlyRetryWait):
		}
		if c.linksCovered.Load() >= covers {
			c.logger.Debug("links-only retry covered by a later pass", "org", req.Org)
			if hook := c.onLinksRetry; hook != nil {
				hook(false)
			}
			return
		}
		if hook := c.onLinksRetry; hook != nil {
			defer hook(true)
		}
		if _, err := c.lifecycle.pushAt(req, arrived); errors.Is(err, errLifecycleQueueFull) {
			c.lifecycleFailing.Enter(c.logger,
				"links-only lifecycle retry dropped on a full queue — doc links stay unwritten",
				"org", req.Org, "error", err)
		} else if err != nil {
			c.logger.Debug("links-only retry not queued", "error", err)
		}
	})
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

// afterFn is the links-only retry timer; nil after means time.After.
func (c *Component) afterFn() func(time.Duration) <-chan time.Time {
	if c.after != nil {
		return c.after
	}
	return time.After
}
