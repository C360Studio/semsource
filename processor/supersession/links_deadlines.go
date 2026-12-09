package supersession

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/c360studio/semsource/graph"
)

// linksDue tracks every accepted links-only admission, apart from the queue,
// from its acceptance until a pass that began after it succeeds or its
// deadline passes (one-shot-relationship-links D5). Its deadlines are what
// the watcher, a retry and the worker read, so neither a merge in the queue,
// a pass waiting for the run gate nor a running pass can hide or move one
// (review rounds 3 and 4, finding 3).
type linksDue struct {
	mu sync.Mutex
	// seq numbers admissions; a pass that reads seq n after its dequeue
	// began reading after every admission up to n, so its success covers
	// them (review rounds 1 and 2, finding 6).
	seq uint64
	// entries are the unserved admissions, ordered by deadline. Admissions
	// whose deadlines fall in the same linksDueGrain share one entry, which
	// keeps the later deadline and the higher number.
	entries []linksAdmission
	// retries counts the outstanding links-only retries by what their failed
	// pass covered; their admissions stay until the retry has run.
	retries map[uint64]int
	wake    chan struct{}
}

// linksAdmission is an unserved admission, or several within linksDueGrain:
// the deadline it is reported at, and the highest number it holds.
type linksAdmission struct {
	deadline time.Time
	seq      uint64
}

// linksDueGrain bounds the tracker to one entry per grain of the bound (1,800
// for 30 minutes) whatever the admission rate. An admission sharing an entry
// keeps its whole budget; the earlier one in it is reported at most a grain
// late.
const linksDueGrain = time.Second

// wakeLocked returns the deadline watcher's wake-up channel; d.mu must be
// held.
func (d *linksDue) wakeLocked() chan struct{} {
	if d.wake == nil {
		d.wake = make(chan struct{}, 1)
	}
	return d.wake
}

// admit runs push, the request's admission to the queue, and records the
// admission with deadline when push accepts it. push runs under d.mu, so a
// pass dequeued after it reads a number that covers it.
func (d *linksDue) admit(deadline time.Time, push func() (bool, error)) (merged bool, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if merged, err = push(); err != nil {
		return merged, err
	}
	d.seq++
	a := linksAdmission{deadline: deadline, seq: d.seq}
	i, _ := slices.BinarySearchFunc(d.entries, a, func(x, y linksAdmission) int { return x.deadline.Compare(y.deadline) })
	bucket := deadline.Truncate(linksDueGrain)
	switch {
	case i > 0 && d.entries[i-1].deadline.Truncate(linksDueGrain).Equal(bucket):
		d.entries[i-1] = linksAdmission{deadline: deadline, seq: d.seq}
	case i < len(d.entries) && d.entries[i].deadline.Truncate(linksDueGrain).Equal(bucket):
		d.entries[i].seq = d.seq
	default:
		d.entries = slices.Insert(d.entries, i, a)
	}
	select {
	case d.wakeLocked() <- struct{}{}:
	default:
	}
	return merged, nil
}

// forPass returns what a pass dequeued now covers and the latest unserved
// deadline, which bounds it; zero when every admission is served or reported.
func (d *linksDue) forPass() (covers uint64, deadline time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if n := len(d.entries); n > 0 {
		deadline = d.entries[n-1].deadline
	}
	return d.seq, deadline
}

// earliest returns the earliest unserved deadline, zero when none.
func (d *linksDue) earliest() time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.entries) == 0 {
		return time.Time{}
	}
	return d.entries[0].deadline
}

// pending reports whether any admission is unserved.
func (d *linksDue) pending() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.entries) > 0
}

// cover removes the admissions up to covers, which a successful pass served,
// and runs settled under d.mu, so no expiry is reported after it for them.
func (d *linksDue) cover(covers uint64, settled func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.entries = slices.DeleteFunc(d.entries, func(a linksAdmission) bool { return a.seq <= covers })
	settled()
}

// failed removes the admissions up to covers whose work ended at a pass that
// failed for good, and runs report under d.mu, ordered against cover and
// expire. Admissions an outstanding retry still holds, and those admitted
// after the pass's dequeue, stay (review round 5).
func (d *linksDue) failed(covers uint64, report func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var held uint64
	for c := range d.retries {
		held = max(held, c)
	}
	d.entries = slices.DeleteFunc(d.entries, func(a linksAdmission) bool { return a.seq > held && a.seq <= covers })
	report()
}

// retrying records an outstanding retry of a pass that covered covers; the
// returned func ends it, once the retry has run or been abandoned.
func (d *linksDue) retrying(covers uint64) (done func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.retries == nil {
		d.retries = map[uint64]int{}
	}
	d.retries[covers]++
	var once sync.Once
	return func() {
		once.Do(func() {
			d.mu.Lock()
			defer d.mu.Unlock()
			if d.retries[covers]--; d.retries[covers] <= 0 {
				delete(d.retries, covers)
			}
		})
	}
}

// expire removes the admissions whose deadline is not after now and, when
// there were any, runs report under d.mu, ordered against cover. It returns
// how many entries expired.
func (d *linksDue) expire(now time.Time, report func()) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for n < len(d.entries) && !now.Before(d.entries[n].deadline) {
		n++
	}
	if n > 0 {
		d.entries = slices.Delete(d.entries, 0, n)
		report()
	}
	return n
}

// reset forgets every admission, as Start and Stop discard the queue.
func (d *linksDue) reset() {
	d.mu.Lock()
	d.entries, d.retries = nil, nil
	d.mu.Unlock()
}

// admitLinksOnly queues a normalized links-only request and records its
// admission, deadline the bound after now.
func (c *Component) admitLinksOnly(req graph.LifecycleRunRequest) (merged bool, err error) {
	return c.links.admit(c.clock().Add(c.linksOnlyBound()), func() (bool, error) { return c.lifecycle.push(req) })
}

// runQueuedPass runs one dequeued request and settles its outcome: health, a
// links-only retry, or the admissions a links-only success served. It reports
// false when ctx ended, as Stop does.
func (c *Component) runQueuedPass(ctx context.Context, req graph.LifecycleRunRequest) bool {
	passCtx := ctx
	var (
		covers       uint64
		passDeadline time.Time
	)
	if req.LinksOnly {
		// Covered or reported admissions leave nothing to run: such a
		// request is dropped before it scans (review round 2 finding 6).
		// Otherwise the pass gets the latest unserved deadline's time left,
		// and each earlier admission is still reported at its own deadline
		// by the watcher while this pass waits for the gate or runs.
		covers, passDeadline = c.links.forPass()
		if passDeadline.IsZero() {
			return true
		}
		left := passDeadline.Sub(c.clock())
		if left <= 0 {
			c.expireLinks(req, nil)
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
	case req.LinksOnly && err != nil && passCtx.Err() != nil:
		// The pass ran out of the latest deadline it was given, so every
		// admission due by then has passed.
		c.links.expire(passDeadline, func() { c.linksPastBound(req, err) })
	case req.LinksOnly && retryableLinksOnly(err):
		// The index catches up, and writes stop, by themselves: ask again
		// later, off the gate and the queue (one-shot-relationship-links D5).
		c.logger.Info("links-only lifecycle pass waits for the graph index; retrying",
			"org", req.Org, "error", err)
		c.retryLinksOnly(ctx, req, covers)
	case req.LinksOnly && err != nil:
		// A failure no retry follows ends the work of the admissions this
		// pass covered: they are reported with it, not again at their
		// deadline.
		c.links.failed(covers, func() {
			c.lifecycleFailing.Enter(c.logger,
				"staleness lifecycle pass is failing — retractions may linger, or doc links lag",
				"org", req.Org, "links_only", true, "error", err)
		})
	case err != nil:
		// The requester was told "accepted" and learns of a failure only
		// here. Edge-triggered (ADR-0011): a run of failures is one WARN.
		c.lifecycleFailing.Enter(c.logger,
			"staleness lifecycle pass is failing — retractions may linger, or doc links lag",
			"org", req.Org, "systems", req.Systems, "reason", req.Reason, "root_path", req.RootPath, "error", err)
	case req.LinksOnly:
		c.links.cover(covers, func() { c.lifecycleFailing.Clear(c.logger, "staleness lifecycle pass recovered") })
	default:
		c.lifecycleFailing.Clear(c.logger, "staleness lifecycle pass recovered")
	}
	return true
}

// expireLinks reports the admissions whose deadline has passed, once; err is
// the failure that ended the last pass, if any.
func (c *Component) expireLinks(req graph.LifecycleRunRequest, err error) int {
	return c.links.expire(c.clock(), func() { c.linksPastBound(req, err) })
}

// watchLinksDeadlines reports each links-only admission at its own deadline
// if no pass has served it, whether its request is queued, waiting for the
// run gate or running (review rounds 2 to 4, finding 3). It runs beside the
// worker on the run context.
func (c *Component) watchLinksDeadlines(ctx context.Context) {
	c.links.mu.Lock()
	wake := c.links.wakeLocked()
	c.links.mu.Unlock()
	for {
		now := c.clock()
		if c.links.expire(now, func() { c.linksPastBound(graph.LinksOnlyRequest(c.authority.Org), nil) }) > 0 {
			if hook := c.onLinksExpired; hook != nil {
				hook()
			}
		}
		var timer <-chan time.Time
		if next := c.links.earliest(); !next.IsZero() {
			timer = c.deadlineAfterFn()(max(0, next.Sub(now)))
		}
		if hook := c.onLinksWatched; hook != nil {
			hook(now)
		}
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-timer:
		}
	}
}

// retryLinksOnly queues req again after linksOnlyRetryWait, or at the latest
// unserved deadline if sooner, unless ctx (the run context Stop cancels) ends
// first. On waking it reports the admissions past their deadline and queues
// req again only if any admission is still unserved. The wait holds neither
// the run gate nor the queue.
func (c *Component) retryLinksOnly(ctx context.Context, req graph.LifecycleRunRequest, covers uint64) {
	_, last := c.links.forPass()
	wait := max(0, min(linksOnlyRetryWait, last.Sub(c.clock())))
	done := c.links.retrying(covers)
	c.workers.Go(func() {
		defer done()
		select {
		case <-ctx.Done():
			return
		case <-c.afterFn()(wait):
		}
		done() // the requeued pass, not this retry, holds its admissions now
		expired := c.expireLinks(req, nil)
		outcome := "queued"
		switch {
		case !c.links.pending() && expired > 0:
			outcome = "expired"
		case !c.links.pending():
			outcome = "covered"
			c.logger.Debug("links-only retry covered by a later pass", "org", req.Org)
		default:
			if _, err := c.lifecycle.push(req); errors.Is(err, errLifecycleQueueFull) {
				c.lifecycleFailing.Enter(c.logger,
					"links-only lifecycle retry dropped on a full queue — doc links stay unwritten",
					"org", req.Org, "error", err)
			} else if err != nil {
				c.logger.Debug("links-only retry not queued", "error", err)
			}
		}
		if hook := c.onLinksRetry; hook != nil {
			hook(outcome)
		}
	})
}

// linksPastBound reports a links-only request whose deadline passed before a
// pass of it succeeded.
func (c *Component) linksPastBound(req graph.LifecycleRunRequest, err error) {
	c.lifecycleFailing.Enter(c.logger,
		"links-only lifecycle pass did not succeed within its bound — doc links stay unwritten",
		"org", req.Org, "bound", c.linksOnlyBound(), "error", err)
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

// deadlineAfterFn is the deadline watcher's timer; nil means time.After.
func (c *Component) deadlineAfterFn() func(time.Duration) <-chan time.Time {
	if c.deadlineAfter != nil {
		return c.deadlineAfter
	}
	return time.After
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
