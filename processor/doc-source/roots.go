package docsource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/retry"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/graph/prefixlist"
	dochandler "github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/internal/workerjoin"
	source "github.com/c360studio/semsource/source/vocabulary"
	"github.com/c360studio/semsource/workspace"
)

// This file seeds, watches and sweeps each root of a watching source on its
// own (entity-staleness): an unavailable root holds nothing else back, and
// every available one gets a recurring staleness pass that depends on no
// watch event, no visible change and no earlier pass.

const (
	// rootTick is how often refused requests are sent again and unavailable
	// roots are tried again. A tick stats only the roots themselves.
	rootTick = time.Minute
	// sweepInterval bounds how long a missed change or a failed pass can
	// leave a wrong marker.
	//
	// shortcut: 2h because each pass lists the whole deployment, about 3
	// minutes on the dogfood host, and a shorter interval for its six docs
	// roots would keep the pass queue from ever emptying; shorten when #733
	// lets passes share a listing.
	sweepInterval = 2 * time.Hour
)

// exactReader reads one entity's stored state by exact ID.
type exactReader interface {
	ReadAuthoritative(ctx context.Context, id string) (*gtypes.ExactEntity, error)
}

// rootState is one configured root. The fields above mu belong to the one
// goroutine that runs the seed and then the ticks; the rest are also read by
// the workers that send a root's first sweep and its watch triggers.
type rootState struct {
	path string
	// indexed: the root was read and published, and is still there.
	indexed bool
	// dir is the watched directory as it was when its watch started, nil for a
	// single file; a directory put back in its place is not being watched.
	dir       os.FileInfo
	stopWatch context.CancelFunc

	mu sync.Mutex
	// deletedFile: the root is a single file this source indexed, now gone.
	deletedFile bool
	// sweeping: the root's seed has settled, so ticks may sweep it.
	sweeping bool
	// refused: the last request for the root was not accepted.
	refused bool
	// lastSweep is when the last accepted sweep was sent.
	lastSweep time.Time
}

// available reports whether ticks have nothing left to try for the root.
func (r *rootState) available() bool { return r.indexed || r.isDeletedFile() }

func (r *rootState) isDeletedFile() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.deletedFile
}

func (r *rootState) setDeletedFile(deleted bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deletedFile = deleted
}

// due reports whether the root's next sweep should be sent now.
func (r *rootState) due(now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sweeping && (r.refused || now.Sub(r.lastSweep) >= sweepInterval)
}

// rootSet is every configured root of a watching source.
type rootSet struct {
	ctx   context.Context // ends when the component stops
	roots []*rootState
	// seeded: every root has been available at least once, so the source has
	// reported its watching phase.
	seeded bool
}

// resend marks path's root for a sweep on the next tick.
func (s *rootSet) resend(path string) {
	if s == nil {
		return
	}
	for _, r := range s.roots {
		if r.path == path {
			r.mu.Lock()
			r.refused = true
			r.mu.Unlock()
		}
	}
}

func (c *Component) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// seedWatchedRoots seeds each root as soon as it is ready, keeping the startup
// wait for a late checkout, and then hands the roots to the ticks.
func (c *Component) seedWatchedRoots(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c.mu.Lock()
	c.cancelFuncs = append(c.cancelFuncs, cancel)
	c.mu.Unlock()
	set := &rootSet{ctx: runCtx}
	for _, p := range c.config.Paths {
		set.roots = append(set.roots, &rootState{path: p})
	}
	c.roots = set

	wait := retry.Persistent()
	if c.readiness != nil {
		wait = *c.readiness
	}
	err := retry.Do(ctx, wait, func() error {
		err := c.tryRoots(ctx)
		c.sweepDue(ctx)
		return err
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		c.tick(ctx) // the wait is over: a missing single file may now count as deleted
	}
	c.workers.Go(func() {
		ticks := c.sweepTicks
		if ticks == nil {
			ticker := time.NewTicker(rootTick)
			defer ticker.Stop()
			ticks = ticker.C
		}
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticks:
				c.tick(runCtx)
			}
		}
	})
	return nil
}

// tick runs once a minute after the startup wait: it notices roots that have
// gone, tries unavailable ones again, and sends the sweeps that are due.
func (c *Component) tick(ctx context.Context) {
	for _, r := range c.roots.roots {
		c.noticeGone(r)
		if !r.available() && c.isDeletedFile(ctx, r.path) {
			r.setDeletedFile(true)
			c.sweepWhenSettled(r)
		}
	}
	_ = c.tryRoots(ctx) // reported by tryRoots; the next tick tries again
	c.sweepDue(ctx)
}

// tryRoots starts every root that is not indexed and reports the outcome. The
// error names the roots still unavailable.
func (c *Component) tryRoots(ctx context.Context) error {
	var failed error
	for _, r := range c.roots.roots {
		if r.indexed {
			continue
		}
		if err := c.startRoot(ctx, r); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !r.isDeletedFile() {
				failed = errors.Join(failed, fmt.Errorf("docs root %s: %w", r.path, err))
			}
		}
	}
	if failed != nil {
		c.pathsUnavailable.Enter(c.logger,
			"a docs root is not available — its documents are not indexed or swept until it is",
			"error", failed)
		c.seed.RecordAttempt(failed)
		return failed
	}
	c.pathsUnavailable.Clear(c.logger, "every docs root is available")
	c.seed.RecordAttempt(nil)
	if !c.roots.seeded {
		c.roots.seeded = true
		c.logger.Info("Doc-source initial ingest complete",
			"paths", c.config.Paths, "entities_published", c.entitiesPublished.Load())
		c.publishStatusReport(ctx, "watching")
		c.reportWhenSettled(c.roots.ctx)
	}
	return nil
}

// startRoot indexes one root, then watches it, then sweeps it once its
// publishes have settled. An error leaves the root as it was, to be tried
// again; nothing here ever creates it.
func (c *Component) startRoot(ctx context.Context, r *rootState) error {
	if err := workspace.IsPathReady(r.path); err != nil {
		return err
	}
	if err := c.ingest(ctx, c.rootCfg(r.path)); err != nil {
		return fmt.Errorf("initial doc ingest failed: %w", err)
	}
	if err := c.watchRoot(r); err != nil {
		return err
	}
	r.indexed = true
	r.setDeletedFile(false)
	c.sweepWhenSettled(r)
	return nil
}

func (c *Component) rootCfg(root string) *sourceCfg {
	return &sourceCfg{paths: []string{root}, watchEnabled: c.sourceCfg.watchEnabled, coalesceMs: c.sourceCfg.coalesceMs}
}

// watchRoot starts the root's own watch, so one root's failure leaves its
// siblings watched. Only a root that has vanished is an error; any other
// failure is logged and the root is still swept. A single file is not watched
// (#739).
func (c *Component) watchRoot(r *rootState) error {
	info, err := os.Stat(r.path)
	if err != nil {
		return fmt.Errorf("docs root vanished before it was watched: %w", err)
	}
	if c.beforeWatch != nil {
		c.beforeWatch(r.path)
	}
	if !info.IsDir() {
		r.dir = nil
		return nil
	}
	watchCtx, cancel := context.WithCancel(c.roots.ctx)
	changes, err := c.handler.Watch(watchCtx, c.rootCfg(r.path))
	if err != nil {
		cancel()
		if errors.Is(err, fs.ErrNotExist) {
			if _, statErr := os.Stat(r.path); statErr != nil {
				return fmt.Errorf("docs root vanished before it was watched: %w", err)
			}
		}
		c.logger.Warn("Failed to start doc watcher, skipping watch", "path", r.path, "error", err)
		r.dir = info
		return nil
	}
	c.logger.Info("Doc-source fsnotify watching started", "path", r.path)
	r.dir, r.stopWatch = info, cancel
	c.workers.Go(func() {
		for {
			select {
			case <-watchCtx.Done():
				// Joined here rather than through JoinOnStop, whose barriers
				// must be registered before Stop: a root may return later.
				_ = workerjoin.Channel(context.Background(), changes)
				return
			case event, ok := <-changes:
				if !ok {
					return
				}
				c.handleChangeEvent(watchCtx, event)
			}
		}
	})
	return nil
}

// noticeGone takes an indexed root that is no longer there, or a watched
// directory that was replaced, back to unavailable: its watch saw only the
// old directory, so it is indexed and watched again on return.
//
// shortcut: a directory removed and recreated between two ticks that gets the
// same inode (ext4 may reuse it) looks unchanged and stays unwatched until a
// restart, though its sweeps go on; upgrade when FSWatcher reports its root's
// own removal (#739 reworks root watching).
func (c *Component) noticeGone(r *rootState) {
	if !r.indexed {
		return
	}
	info, err := os.Stat(r.path)
	if err == nil && (r.dir == nil || os.SameFile(r.dir, info)) {
		return
	}
	if r.stopWatch != nil {
		r.stopWatch()
		r.stopWatch = nil
	}
	r.indexed = false
	r.mu.Lock()
	r.sweeping = false
	r.mu.Unlock()
}

// isDeletedFile reports whether root is a single file this source indexed and
// that is now gone, rather than a directory that may be an unmounted disk. The
// evidence is the stored document: only a single-file root's has the path ".".
// A failed read is no evidence.
func (c *Component) isDeletedFile(ctx context.Context, root string) bool {
	if c.graph == nil || !missingFromParent(root) {
		return false
	}
	id, err := dochandler.DocumentEntityID(c.authority, dochandler.SystemSlug(c.config.Project, root), ".")
	if err != nil {
		return false
	}
	readCtx, cancel := context.WithTimeout(ctx, lifecycleTriggerTimeout)
	defer cancel()
	stored, err := c.graph.ReadAuthoritative(readCtx, id)
	if err != nil || stored == nil || stored.Entity == nil {
		return false
	}
	return hasFact(stored.Entity.Triples, source.DocFilePath, ".") &&
		hasFact(stored.Entity.Triples, source.EntityLifecycleOwner, c.lifecycleRoots().Owner(root))
}

func hasFact(triples []message.Triple, predicate, value string) bool {
	for i := range triples {
		if v, ok := triples[i].Object.(string); ok && triples[i].Predicate == predicate && v == value {
			return true
		}
	}
	return false
}

// missingFromParent reports whether root does not exist while the directory
// holding it does.
func missingFromParent(root string) bool {
	if _, err := os.Stat(root); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	parent, err := os.Stat(filepath.Dir(root))
	return err == nil && parent.IsDir()
}

// sweepWhenSettled sends the root's first sweep once everything published so
// far has settled, and lets the ticks sweep it from then on.
func (c *Component) sweepWhenSettled(r *rootState) {
	ctx := c.roots.ctx
	c.workers.Go(func() {
		// WaitSettled answers an idle publisher before it looks at ctx.
		if c.publisher.WaitSettled(ctx) != nil || ctx.Err() != nil {
			return
		}
		c.sweep(ctx, r)
		r.mu.Lock()
		r.sweeping = true
		r.mu.Unlock()
	})
}

// sweepDue sends every sweep that is due.
func (c *Component) sweepDue(ctx context.Context) {
	now := c.clock()
	for _, r := range c.roots.roots {
		if r.available() && r.due(now) {
			c.sweep(ctx, r)
		}
	}
}

// graphLists reports whether the graph answers the listing a pass starts with.
// Right after a boot a small seed settles before that responder is up; the
// staleness service accepts the request all the same, and its pass then fails
// with nothing to repeat it until the next sweep. Asking for one entity first
// turns that into a refusal, which the next tick sends again.
func (c *Component) graphLists(ctx context.Context) bool {
	var client prefixlist.Client = c.linkLister
	if client == nil {
		client = c.natsClient
	}
	data, err := json.Marshal(gtypes.PrefixQueryRequest{Prefix: c.authority.Org + "." + c.authority.Platform, Limit: 1})
	if err != nil {
		return false
	}
	_, err = client.RequestClassified(ctx, prefixlist.Subject, data, prefixlist.PageTimeout)
	if err != nil && !prefixlist.IsResponseTooLarge(err) {
		c.logger.Debug("graph does not answer a listing yet; the sweep waits for the next tick", "error", err)
		return false
	}
	return true
}

// sweep sends the root's staleness request unless the root is a directory
// that has gone, whose every document the pass would mark.
func (c *Component) sweep(ctx context.Context, r *rootState) {
	if _, err := os.Stat(r.path); err != nil && !(r.isDeletedFile() && missingFromParent(r.path)) {
		return
	}
	sentAt := c.clock()
	r.mu.Lock()
	r.refused = false // a trigger refused from here on marks it again
	r.mu.Unlock()
	accepted := c.graphLists(ctx) && c.requestPass(ctx, r.path, graph.LifecycleReasonPathMissing)
	r.mu.Lock()
	defer r.mu.Unlock()
	if !accepted {
		r.refused = true
		return
	}
	r.lastSweep = sentAt
}
