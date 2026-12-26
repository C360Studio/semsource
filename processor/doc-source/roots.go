package docsource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/retry"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/graph/prefixlist"
	"github.com/c360studio/semsource/handler"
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
	// rootTick is how often unavailable roots are tried again. A tick stats
	// only the roots and their parents.
	rootTick = time.Minute
	// resendTick and listTimeout together keep a refused request's retry
	// within a minute of the refusal: the wait for the sender's next tick,
	// then the listing it checks first.
	resendTick  = 30 * time.Second
	listTimeout = 20 * time.Second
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

// rootKind is what a root was when it was last found available.
type rootKind int

const (
	rootUnavailable rootKind = iota
	rootDirectory
	rootFile
	// rootDeletedFile: a single file this source indexed, now gone.
	rootDeletedFile
)

// rootState is one configured root. The fields above mu belong to the one
// goroutine that runs the seed and then the ticks.
type rootState struct {
	path string
	// dir is the directory the root last was, nil when it last was a file. A
	// directory put back in its place is not being watched, and a root that
	// was a directory and has gone is no deleted file, whatever document an
	// earlier file of that name left in the graph.
	dir os.FileInfo
	// parent is the directory that held a file root when it was last watched,
	// nil for a directory root. The watch is on that directory, so a checkout
	// replaced around the file leaves it watching the old one (#751).
	parent os.FileInfo
	// cancelWatch and changes are the root's running watch; both nil without
	// one. The handler closes changes after its fsnotify watcher.
	cancelWatch context.CancelFunc
	changes     <-chan handler.ChangeEvent
	// wake tells the root's sender that a sweep is owed now.
	wake chan struct{}

	mu   sync.Mutex
	kind rootKind
	// era counts the times the root became available, so the settle wait of
	// an earlier one does not speak for a later one.
	era int
	// settled: the root's publishes have settled, so sweeps recur.
	settled bool
	// owed: a sweep is wanted whatever the interval says, because the root's
	// first one is due or its last request was not accepted.
	owed bool
	// lastSweep is when the last accepted sweep was sent.
	lastSweep time.Time
	// fileLost: the watch of a file root reported the file deleted. Its
	// directory may have gone with it, and a checkout cloned again in its
	// place can get the old directory's inode (ext4 reuses one at once), so
	// identity alone cannot show that the watch has lost it (#751).
	fileLost bool
}

// loseFile records that the watch of a file root reported the file deleted.
func (r *rootState) loseFile() {
	r.mu.Lock()
	r.fileLost = true
	r.mu.Unlock()
}

// takeFileLost reports and clears whether the file was reported deleted.
func (r *rootState) takeFileLost() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	lost := r.fileLost
	r.fileLost = false
	return lost
}

func (r *rootState) currentKind() rootKind {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.kind
}

// become records what the root is now and returns its era.
func (r *rootState) become(kind rootKind) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kind, r.settled, r.owed = kind, false, false // settling owes the first sweep
	r.fileLost = false
	r.era++
	return r.era
}

// endWatch ends the root's watch, if it has one, and returns once its watcher
// has closed or ctx ends. Until it has closed, a late inotify_rm_watch from it
// could hit the next watcher, which Linux gives the same descriptor number
// (#768).
func (r *rootState) endWatch(ctx context.Context) {
	if r.cancelWatch == nil {
		return
	}
	r.cancelWatch()
	_ = workerjoin.Channel(ctx, r.changes)
	r.cancelWatch, r.changes = nil, nil
}

func (r *rootState) owe() {
	r.mu.Lock()
	r.owed = true
	r.mu.Unlock()
}

// due reports whether the root's next sweep should be sent now.
func (r *rootState) due(now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.owed || r.settled && now.Sub(r.lastSweep) >= sweepInterval
}

// sweepable reports whether the root still is what it was found to be. A pass
// sent for a directory that has gone would mark every document under it.
func (r *rootState) sweepable() bool {
	kind := r.currentKind()
	if kind == rootDeletedFile {
		return missingFromParent(r.path)
	}
	info, err := os.Stat(r.path)
	return err == nil && (kind == rootDirectory && info.IsDir() || kind == rootFile && !info.IsDir())
}

// rootSet is every configured root of a watching source.
type rootSet struct {
	ctx   context.Context // ends when the component stops
	roots []*rootState
	// seeded: every root has been available at least once, so the source has
	// reported its watching phase.
	seeded bool
}

// resend marks path's root for a sweep on its sender's next tick.
func (s *rootSet) resend(path string) {
	if s == nil {
		return
	}
	for _, r := range s.roots {
		if r.path == path {
			r.owe()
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
		set.roots = append(set.roots, &rootState{path: p, wake: make(chan struct{}, 1)})
	}
	c.roots = set
	for _, r := range set.roots {
		c.workers.Go(func() { c.sendSweeps(runCtx, r) })
	}

	wait := retry.Persistent()
	if c.readiness != nil {
		wait = *c.readiness
	}
	err := retry.Do(ctx, wait, func() error { return c.tryRoots(ctx) })
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		c.tick(ctx) // the wait is over: a missing single file may now count as deleted
	}
	c.workers.Go(func() { c.everyTick(runCtx, "", rootTick, nil, func() { c.tick(runCtx) }) })
	return nil
}

// everyTick runs do every interval, and whenever wake fires, until ctx ends.
// loop names the root it serves, or is empty for the availability loop.
func (c *Component) everyTick(ctx context.Context, loop string, interval time.Duration, wake <-chan struct{}, do func()) {
	var ticks <-chan time.Time
	if c.sweepTicks != nil {
		ticks = c.sweepTicks(loop)
	} else {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
			do()
		case <-ticks:
			do()
			if c.afterTick != nil {
				c.afterTick(loop)
			}
		}
	}
}

// tick runs once a minute after the startup wait: it notices what has changed
// about the roots and tries the unavailable ones again.
func (c *Component) tick(ctx context.Context) {
	for _, r := range c.roots.roots {
		c.noticeChange(ctx, r)
		if r.currentKind() == rootUnavailable && r.dir == nil && c.isDeletedFile(ctx, r.path) {
			c.sweepWhenSettled(r, r.become(rootDeletedFile))
		}
	}
	_ = c.tryRoots(ctx) // reported by tryRoots; the next tick tries again
}

// tryRoots starts every root that is not indexed and reports the outcome. The
// error names the roots still unavailable.
func (c *Component) tryRoots(ctx context.Context) error {
	var failed error
	for _, r := range c.roots.roots {
		c.noticeChange(ctx, r)
		if ctx.Err() != nil {
			return ctx.Err() // the old watcher may still be open
		}
		if kind := r.currentKind(); kind == rootDirectory || kind == rootFile {
			continue
		}
		if err := c.startRoot(ctx, r); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if r.currentKind() != rootDeletedFile {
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
	kind, err := c.watchRoot(r)
	if err != nil {
		return err
	}
	c.sweepWhenSettled(r, r.become(kind))
	return nil
}

func (c *Component) rootCfg(root string) *sourceCfg {
	return &sourceCfg{paths: []string{root}, watchEnabled: c.sourceCfg.watchEnabled, coalesceMs: c.sourceCfg.coalesceMs}
}

// watchRoot starts the root's own watch, so one root's failure leaves its
// siblings watched, and returns what the root is. Only a root that has
// vanished is an error; any other failure is logged and the root is still
// swept.
func (c *Component) watchRoot(r *rootState) (rootKind, error) {
	info, err := os.Stat(r.path)
	if err != nil {
		return rootUnavailable, fmt.Errorf("docs root vanished before it was watched: %w", err)
	}
	kind := rootFile
	r.dir, r.parent = nil, nil
	if info.IsDir() {
		kind, r.dir = rootDirectory, info
	} else if parent, err := os.Stat(filepath.Dir(r.path)); err == nil {
		r.parent = parent
	}
	if c.beforeWatch != nil {
		c.beforeWatch(r.path)
	}
	watchCtx, cancel := context.WithCancel(c.roots.ctx)
	changes, err := c.handler.Watch(watchCtx, c.rootCfg(r.path))
	if err != nil {
		cancel()
		if errors.Is(err, fs.ErrNotExist) {
			if _, statErr := os.Stat(r.path); statErr != nil {
				return rootUnavailable, fmt.Errorf("docs root vanished before it was watched: %w", err)
			}
		}
		c.logger.Warn("Failed to start doc watcher, skipping watch", "path", r.path, "error", err)
		return kind, nil
	}
	c.logger.Info("Doc-source fsnotify watching started", "path", r.path)
	r.cancelWatch, r.changes = cancel, changes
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
				if kind == rootFile && event.Operation == handler.OperationDelete {
					r.loseFile()
				}
				c.handleChangeEvent(watchCtx, event)
			}
		}
	})
	return kind, nil
}

// noticeChange takes a root that is no longer what it was found to be back to
// unavailable, so it is indexed and watched again as what it is now: a root
// that has gone, a directory replaced by another (its watch saw only the old
// one), a file whose directory was replaced by another (a checkout cloned or
// swapped into place around it) or whose watch reported it deleted, a file
// replaced by a directory or the reverse, and a deleted file whose directory
// has gone too, which no longer shows that it was deleted.
//
// shortcut: a directory root removed and recreated between two ticks that
// gets the same inode (ext4 may reuse it) looks unchanged and stays unwatched
// until a restart, though its sweeps go on; upgrade when FSWatcher reports its
// root's own removal.
func (c *Component) noticeChange(ctx context.Context, r *rootState) {
	kind := r.currentKind()
	if kind == rootUnavailable {
		return
	}
	if r.sweepable() {
		switch {
		case kind == rootDirectory:
			if info, err := os.Stat(r.path); err == nil && os.SameFile(r.dir, info) {
				return
			}
		case kind == rootFile:
			// A file deleted and back is watched again even in its old
			// directory: one extra read after a save that deleted first.
			if r.takeFileLost() {
				break
			}
			if info, err := os.Stat(filepath.Dir(r.path)); r.parent == nil || err == nil && os.SameFile(r.parent, info) {
				return
			}
		default:
			return
		}
	}
	r.endWatch(ctx)
	r.become(rootUnavailable)
}

// isDeletedFile reports whether root is a single file this source indexed and
// that is now gone, rather than a directory that may be an unmounted disk. The
// evidence is the stored document: only a single-file root's has the path ".".
// A failed read is no evidence.
//
// A directory that replaced the file leaves that document too (#742). Its
// sweep marks the document, since a directory is not its file, and leaves the
// directory's own documents unmarked; a file indexed last is swept unmarked.
// So a marked document counts only when no other document of the root is
// unmarked. A file deleted while running is also marked, with every document
// a former directory left marked by the same sweep.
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
	owner := c.lifecycleRoots().Owner(root)
	if !hasFact(stored.Entity.Triples, source.DocFilePath, ".") ||
		!hasFact(stored.Entity.Triples, source.EntityLifecycleOwner, owner) {
		return false
	}
	return !hasPredicate(stored.Entity.Triples, source.EntityLifecycleStale) || !c.holdsUnmarkedChild(ctx, id, owner)
}

// holdsUnmarkedChild reports whether the graph holds an unmarked document of
// owner under the system of the root document id, which is marked, as are its
// passages. A failed listing counts as one: no evidence of a deleted file.
//
// shortcut: reads at most 500 of the root's entities and takes a directory
// whose first 500 were all deleted for a file; page on when a directory of
// mostly deleted documents is reported missing after a restart.
func (c *Component) holdsUnmarkedChild(ctx context.Context, id, owner string) bool {
	parts := strings.SplitN(id, ".", 4)
	if len(parts) < 4 {
		return true
	}
	var client prefixlist.Client = c.linkLister
	if client == nil {
		client = c.natsClient
	}
	prefix := strings.Join(parts[:3], ".")
	entities, _, err := prefixlist.All(ctx, client, gtypes.PrefixQueryRequest{Prefix: prefix}, prefix,
		func(e string) (bool, error) { return strings.HasPrefix(e, prefix+"."), nil }, 500)
	if err != nil {
		c.logger.Debug("cannot list a missing docs root's documents; it stays unavailable", "root_document", id, "error", err)
		return true
	}
	for _, e := range entities {
		if hasFact(e.Triples, source.EntityLifecycleOwner, owner) && !hasPredicate(e.Triples, source.EntityLifecycleStale) {
			return true
		}
	}
	return false
}

func hasPredicate(triples []message.Triple, predicate string) bool {
	for i := range triples {
		if triples[i].Predicate == predicate {
			return true
		}
	}
	return false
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

// sweepWhenSettled lets the root's sender sweep it, at once and then on the
// interval, when everything published so far has settled.
func (c *Component) sweepWhenSettled(r *rootState, era int) {
	ctx := c.roots.ctx
	c.workers.Go(func() {
		// WaitSettled answers an idle publisher before it looks at ctx.
		if c.publisher.WaitSettled(ctx) != nil || ctx.Err() != nil {
			return
		}
		r.mu.Lock()
		current := r.era == era
		if current {
			r.settled, r.owed = true, true
		}
		r.mu.Unlock()
		if !current {
			return
		}
		select {
		case r.wake <- struct{}{}:
		default:
		}
	})
}

// sendSweeps is the one sender of a root's sweeps. Each root has its own, so
// neither a sibling's indexing or graph reads nor a publisher still draining
// can hold a refused request past the next tick, and a root never has two
// sweeps on the way.
func (c *Component) sendSweeps(ctx context.Context, r *rootState) {
	c.everyTick(ctx, r.path, resendTick, r.wake, func() {
		if r.due(c.clock()) {
			c.sweep(ctx, r)
		}
	})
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
	_, err = client.RequestClassified(ctx, prefixlist.Subject, data, listTimeout)
	if err != nil && !prefixlist.IsResponseTooLarge(err) {
		c.logger.Debug("graph does not answer a listing yet; the sweep waits for the next tick", "error", err)
		return false
	}
	return true
}

// sweep sends the root's staleness request if the root is still there to be
// judged. The listing check can take a while, so it looks again after it.
func (c *Component) sweep(ctx context.Context, r *rootState) {
	if !r.sweepable() {
		return
	}
	sentAt := c.clock()
	r.mu.Lock()
	r.owed = false // a trigger refused from here on owes another
	r.mu.Unlock()
	if !c.graphLists(ctx) || !r.sweepable() || !c.requestPass(ctx, r.path, graph.LifecycleReasonPathMissing) {
		r.owe()
		return
	}
	r.mu.Lock()
	r.lastSweep = sentAt
	r.mu.Unlock()
}
