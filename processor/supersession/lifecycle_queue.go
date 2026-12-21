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
	pending []pendingRequest
	wake    chan struct{}
	sealed  bool
}

// pendingRequest is one waiting request. listed records that a listing began
// after it, and everything merged into it, was accepted, so that listing covers
// the change it is about (#733).
type pendingRequest struct {
	graph.LifecycleRunRequest
	listed bool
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
//
// A merge into a request a listing covers uncovers it: the new request may be
// about a change made after that listing began.
func (q *lifecycleQueue) push(req graph.LifecycleRunRequest) (merged bool, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.sealed {
		return false, errLifecycleStopping
	}
	if req.Absent == nil && len(req.Deleted) == 0 {
		for i := range q.pending {
			if reflect.DeepEqual(q.pending[i].LifecycleRunRequest, req) {
				q.pending[i].listed = false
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
		if n := len(q.pending); n > 0 && len(q.pending[n-1].Deleted) > 0 && sameButDeleted(q.pending[n-1].LifecycleRunRequest, req) {
			q.pending[n-1].Deleted = unionPaths(q.pending[n-1].Deleted, req.Deleted)
			q.pending[n-1].listed = false
			return true, nil
		}
	}
	if len(q.pending) >= lifecycleQueueLimit {
		return false, errLifecycleQueueFull
	}
	q.pending = append(q.pending, pendingRequest{LifecycleRunRequest: req})
	select {
	case q.wakeLocked() <- struct{}{}:
	default:
	}
	return false, nil
}

// next removes and returns the oldest pending request, waiting for one until
// ctx ends.
func (q *lifecycleQueue) next(ctx context.Context) (pendingRequest, bool) {
	for {
		q.mu.Lock()
		if len(q.pending) > 0 {
			req := q.pending[0]
			q.pending = q.pending[1:]
			q.mu.Unlock()
			return req, true
		}
		wake := q.wakeLocked()
		q.mu.Unlock()
		select {
		case <-ctx.Done():
			return pendingRequest{}, false
		case <-wake:
		}
	}
}

// beginListing records that a listing begins now, so it covers every pending
// request but a links-only one, which makes its own. Call it before reading
// the listing's head.
func (q *lifecycleQueue) beginListing() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i := range q.pending {
		q.pending[i].listed = !q.pending[i].LinksOnly
	}
}

// anyListed reports whether a pending request is covered by the last listing.
func (q *lifecycleQueue) anyListed() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.ContainsFunc(q.pending, func(p pendingRequest) bool { return p.listed })
}

// discard drops every pending request. They are derived state: the next
// boot's sweep or the next event sends them again (design D4).
func (q *lifecycleQueue) discard() {
	q.mu.Lock()
	q.pending = nil
	q.mu.Unlock()
}

// close seals the queue against new requests and discards the pending ones,
// atomically with respect to push.
func (q *lifecycleQueue) close() {
	q.mu.Lock()
	q.sealed = true
	q.pending = nil
	q.mu.Unlock()
}

// open discards whatever a previous run left and accepts requests again.
func (q *lifecycleQueue) open() {
	q.mu.Lock()
	q.sealed = false
	q.pending = nil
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
	defer func() {
		c.lifecycle.discard()
		c.shared = nil
	}()
	for {
		next, ok := c.lifecycle.next(ctx)
		if !ok {
			return
		}
		if !next.listed {
			// Accepted after the kept listing began, or links-only, whose link
			// writes that listing would not show.
			c.shared = nil
		}
		req := next.LifecycleRunRequest
		if !c.runQueuedPass(ctx, req) {
			return
		}
		if hook := c.onLifecycleSettled; hook != nil {
			hook(req)
		}
	}
}

const (
	// graphPollInterval is how often the worker asks whether the graph answers.
	graphPollInterval = time.Second
	// graphAnswerGrace is how long after a start the graph may stay silent
	// before that is reported.
	graphAnswerGrace = time.Minute
)

// runLifecycleWorker runs the queue once the graph answers a listing, which
// every pass starts with. A small source asks for its seed sweep before a
// booting graph can answer one, and nothing repeats that sweep (#741).
// Requests are accepted and queued meanwhile.
func (c *Component) runLifecycleWorker(ctx context.Context, q *prefixQuerier) {
	if c.waitGraphLists(ctx, q) {
		c.runLifecycleQueue(ctx)
	}
}

// waitGraphLists waits until the graph answers a listing of one entity, and
// reports false when ctx ends first. It has no other bound, since no pass could
// succeed; after graphAnswerGrace it enters the failing condition, which the
// next successful pass clears.
func (c *Component) waitGraphLists(ctx context.Context, q *prefixQuerier) bool {
	prefix := c.authority.Org + "." + c.authority.Platform
	reportAt := time.Now().Add(graphAnswerGrace)
	for reported := false; ; {
		probeCtx, cancel := ctx, context.CancelFunc(func() {})
		if !reported {
			// A request still unanswered at reportAt must not delay the report.
			probeCtx, cancel = context.WithDeadline(ctx, reportAt)
		}
		_, _, err := q.queryPrefixAll(probeCtx, prefix, 1)
		cancel()
		if ctx.Err() != nil {
			return false
		}
		if err == nil || isResponseTooLarge(err) {
			return true
		}
		if !reported && !time.Now().Before(reportAt) {
			reported = true
			c.lifecycleFailing.Enter(c.logger,
				"the graph has answered no listing since the start — staleness passes wait until it does",
				"waited", graphAnswerGrace, "error", err)
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(graphPollInterval):
		}
	}
}
