package supersession

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"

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
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.sealed {
		return false, errLifecycleStopping
	}
	if req.Absent == nil && len(req.Deleted) == 0 {
		for i := range q.pending {
			if reflect.DeepEqual(q.pending[i], req) {
				return true, nil
			}
		}
	}
	if len(req.Deleted) > 0 {
		// Deleted records deletes already observed, so it may join only the
		// newest pending request of its scope: moved ahead of an older
		// snapshot of that scope (an Absent set, another root's view), the
		// snapshot would run after it and undo it (#458 review round 3,
		// finding 4). A contiguous burst still collapses into one pass.
		for i := len(q.pending) - 1; i >= 0; i-- {
			if !sameScope(q.pending[i], req) {
				continue
			}
			if sameButDeleted(q.pending[i], req) {
				q.pending[i].Deleted = unionPaths(q.pending[i].Deleted, req.Deleted)
				return true, nil
			}
			break
		}
	}
	if len(q.pending) >= lifecycleQueueLimit {
		return false, errLifecycleQueueFull
	}
	q.pending = append(q.pending, req)
	select {
	case q.wakeLocked() <- struct{}{}:
	default:
	}
	return false, nil
}

// next removes and returns the oldest pending request, waiting for one until
// ctx ends.
func (q *lifecycleQueue) next(ctx context.Context) (graph.LifecycleRunRequest, bool) {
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
			return graph.LifecycleRunRequest{}, false
		case <-wake:
		}
	}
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

// sameScope reports whether two requests judge the same entities: the same
// org, systems and owner.
func sameScope(a, b graph.LifecycleRunRequest) bool {
	return a.Org == b.Org && a.Owner == b.Owner && slices.Equal(a.Systems, b.Systems)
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
// D3). Stop cancels ctx, which ends the running pass, and the pending requests
// are discarded.
func (c *Component) runLifecycleQueue(ctx context.Context) {
	defer c.lifecycle.discard()
	for {
		req, ok := c.lifecycle.next(ctx)
		if !ok {
			return
		}
		resp, err := c.runLifecyclePass(ctx, req)
		if hook := c.onLifecyclePass; hook != nil {
			hook(req, resp, err)
		}
		if ctx.Err() != nil {
			return // stopping: a cancelled pass is not a failing one
		}
		if err != nil {
			// The requester was told "accepted" and learns of a failure only
			// here. Edge-triggered (ADR-0011): a run of failures is one WARN.
			c.lifecycleFailing.Enter(c.logger,
				"staleness lifecycle pass is failing — retractions may linger",
				"org", req.Org, "systems", req.Systems, "reason", req.Reason, "root_path", req.RootPath, "error", err)
			continue
		}
		c.lifecycleFailing.Clear(c.logger, "staleness lifecycle pass recovered")
	}
}
