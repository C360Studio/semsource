// Package fswatcher provides a shared fsnotify-based file watcher for use by
// doc.Handler and ConfigHandler. It is adapted from the DocWatcher implementation
// in semspec's source-ingester package with these changes:
//   - WatchEvent/WatchOperation replaced with handler.ChangeEvent/ChangeOperation
//   - parser.ContentHash replaced with a local crypto/sha256 helper
//   - Renamed from DocWatcher to FSWatcher
//   - semspec schema struct tags removed
package fswatcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/gitboundary"
	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/internal/workerjoin"
	"github.com/fsnotify/fsnotify"
)

const (
	// eventChannelBuffer is the size of the watch event output channel.
	eventChannelBuffer = 500
)

// WatchConfig configures file watching behaviour for an FSWatcher.
type WatchConfig struct {
	// Enabled controls whether file watching is active.
	Enabled bool

	// DebounceDelay is how long to wait for more changes before processing.
	// Must be a valid Go duration string (e.g. "500ms"). Defaults to "500ms".
	DebounceDelay string

	// FileExtensions lists file extensions to watch (e.g. [".md", ".txt"]).
	// Extensions without a leading dot are accepted and normalized.
	FileExtensions []string

	// FileNames lists exact base names to watch besides FileExtensions, for
	// files that have no extension (e.g. ["Dockerfile"]).
	FileNames []string

	// ExistingRootOnly starts the watcher only on a root that exists: Start
	// returns an error for a missing root instead of creating it. A root that
	// vanished must not come back empty, or everything it held looks deleted.
	ExistingRootOnly bool
}

// GetDebounceDelay parses DebounceDelay and returns a time.Duration.
// Falls back to 500ms for empty or unparseable values.
func (c *WatchConfig) GetDebounceDelay() time.Duration {
	if c.DebounceDelay == "" {
		return 500 * time.Millisecond
	}
	d, err := time.ParseDuration(c.DebounceDelay)
	if err != nil {
		return 500 * time.Millisecond
	}
	return d
}

// WithCoalesceMs returns a copy of the WatchConfig with DebounceDelay overridden
// by the given millisecond value. If ms <= 0, the original config is returned unchanged.
func (c WatchConfig) WithCoalesceMs(ms int) WatchConfig {
	if ms > 0 {
		c.DebounceDelay = fmt.Sprintf("%dms", ms)
	}
	return c
}

// ContentHash returns the hex-encoded SHA-256 of content.
// Exported so callers can seed the initial hash cache before starting the watcher.
func ContentHash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// pendingEvent is a path's latest op and when it was first and last seen
// since its previous flush.
type pendingEvent struct {
	op          fsnotify.Op
	first, last time.Time
}

// rootCheck is how often a watcher compares its root directory with the one it
// watches (#881).
const rootCheck = time.Minute

// maxWaitFactor caps the debounce: a path pending this many delays since its
// first event flushes even while it is still being written (#419).
const maxWaitFactor = 5

// FSWatcher watches a directory tree, or a single file, for changes and emits
// handler.ChangeEvent values. It is safe for concurrent use.
//
// Lifecycle: New → Start → (receive Events) → Stop.
type FSWatcher struct {
	config  WatchConfig
	root    string
	watcher *fsnotify.Watcher
	// addWatch registers one directory: watcher.Add, replaced in tests.
	addWatch func(string) error
	logger   *slog.Logger

	// physical is the directory watches are registered under: root, or its
	// target when root is a link (inroot.Physical). Set by Start before the
	// event goroutine runs; event paths are mapped back to root's spelling.
	physical string
	// file, set by Start, is empty unless the root is a single file. Then it
	// holds the file's path and, for a link, its target's, as events name them.
	file []string
	// isFile records that Start found the root to be a single file.
	isFile bool
	// rootID is the directory rootDir names, as the watches were last
	// registered on it; rootEvery is how often it is compared.
	rootID    os.FileInfo
	rootEvery time.Duration
	// rootHeld records that the root's own directory was watched when its
	// watches were last registered: one never watched is not tried again.
	rootHeld bool

	extensions map[string]bool // normalised extensions → true

	// Debouncing: accumulate file → latest op until the file goes quiet.
	pendingMu sync.Mutex
	pending   map[string]pendingEvent
	now       func() time.Time

	// Hash-based dedup: emit only when content actually changes.
	hashMu sync.RWMutex
	hashes map[string]string // abs path → sha256 hex

	events chan handler.ChangeEvent
}

// New creates an FSWatcher that watches root according to cfg.
// logger may be nil; slog.Default() is used in that case.
func New(cfg WatchConfig, root string) (*FSWatcher, error) {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	extensions := make(map[string]bool)
	if len(cfg.FileExtensions) == 0 {
		extensions[".md"] = true
		extensions[".txt"] = true
	} else {
		for _, ext := range cfg.FileExtensions {
			if !strings.HasPrefix(ext, ".") {
				ext = "." + ext
			}
			extensions[strings.ToLower(ext)] = true
		}
	}

	return &FSWatcher{
		config:     cfg,
		root:       root,
		watcher:    fsw,
		addWatch:   fsw.Add,
		logger:     slog.Default(),
		extensions: extensions,
		pending:    make(map[string]pendingEvent),
		now:        time.Now,
		rootEvery:  rootCheck,
		hashes:     make(map[string]string),
		events:     make(chan handler.ChangeEvent, eventChannelBuffer),
	}, nil
}

// Events returns the read-only channel of change events.
// The channel is closed when the watcher shuts down.
func (w *FSWatcher) Events() <-chan handler.ChangeEvent {
	return w.events
}

// Start adds recursive directory watches, or for a root that is a single file
// a watch on its directory, and begins processing fsnotify events.
// It returns immediately after launching the background goroutine.
// ctx cancellation shuts the watcher down gracefully.
func (w *FSWatcher) Start(ctx context.Context) error {
	info, err := os.Stat(w.root)
	isFile := err == nil && !info.IsDir()
	if !isFile && !w.config.ExistingRootOnly {
		if err := os.MkdirAll(w.root, 0755); err != nil {
			return err
		}
	}
	w.physical = physicalRoot(w.root)
	w.isFile = isFile
	if isFile {
		w.watchFile()
	} else if err := w.addWatchesRecursive(w.physical); err != nil {
		return err
	}
	w.rootID, _ = os.Stat(w.rootDir())
	w.rootHeld = w.rootWatched()
	if len(w.watcher.WatchList()) == 0 {
		w.logger.Warn("FSWatcher: no directory is watched, changes will not be seen until a restart", "root", w.root)
	}
	go w.processEvents(ctx)
	return nil
}

// Stop closes the underlying fsnotify watcher, which causes processEvents to
// exit and close the Events channel.
//
// It reads errors until the close is over: on Linux fsnotify sends one while
// holding the lock Close needs, and once ctx is cancelled, or when Start
// failed, nothing else receives it (#768).
func (w *FSWatcher) Stop() error {
	// fsnotify closes Errors once it has stopped.
	go func() { _ = workerjoin.Channel(context.Background(), w.watcher.Errors) }()
	return w.watcher.Close()
}

// SetHash seeds the hash cache for a file, used to prime dedup before starting.
// path should be the absolute file path.
func (w *FSWatcher) SetHash(path, hash string) {
	w.hashMu.Lock()
	defer w.hashMu.Unlock()
	w.hashes[path] = hash
}

// GetHash returns the recorded hash for a file, if any.
func (w *FSWatcher) GetHash(path string) (string, bool) {
	w.hashMu.RLock()
	defer w.hashMu.RUnlock()
	hash, ok := w.hashes[path]
	return hash, ok
}

// watchFile watches the directory holding the root file and, when the root is
// a link, the one holding its target: a save by rename replaces the file and
// would end a watch on the file itself. The directories are resolved, because
// on Linux one directory has one watch, which names its events by the first
// spelling it was added under.
//
// shortcut: a linked root pointed at another target while running is read again, but later edits of the new target are not seen until a restart; upgrade when someone reports it.
func (w *FSWatcher) watchFile() {
	for _, path := range []string{w.root, w.physical} {
		dir, err := inroot.Resolve(filepath.Dir(path))
		if err == nil {
			w.file = append(w.file, filepath.Join(dir, filepath.Base(path)))
			err = w.addWatch(dir)
		}
		if err != nil {
			w.logger.Warn("FSWatcher: failed to watch the directory of a file", "path", path, "error", err)
		}
	}
}

// physicalRoot is inroot.Physical cleaned: inotify lists a watch by its cleaned
// path (./checkout as checkout), kqueue as added, and rootWatched compares the
// two. A link spelled with a trailing slash (current/) reads as a directory,
// but cleaned it is the link again, which no walk descends, so it is resolved
// as spelled instead.
func physicalRoot(root string) string {
	physical := filepath.Clean(inroot.Physical(root))
	if info, err := os.Lstat(physical); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if resolved, err := inroot.Resolve(root); err == nil {
			return resolved
		}
	}
	return physical
}

// rootDir is the directory whose replacement ends every watch: the root, or a
// single-file root's directory.
//
// shortcut: a linked file root whose target's directory is replaced is not noticed, as in docs (#751); upgrade when someone reports it.
func (w *FSWatcher) rootDir() string {
	if w.isFile {
		return filepath.Dir(w.root)
	}
	return w.root
}

// checkRoot watches the root again when its directory was replaced since its
// watches were registered: a deploy that swaps in a new checkout by renames,
// removes the old one and moves a clone into place, or points a link at a new
// release (#881). Stat follows links, so a repointed link differs. A directory
// removed and recreated can reuse its identity, but its watch ended with it,
// so a root no longer in the watch list is watched again too. The files
// already there are queued; the content hash absorbs the unchanged ones.
//
// shortcut: a file missing from the new checkout is retracted only when its removal was seen (rm -rf), not after a swap by renames, until the next seed; upgrade when someone reports stale entities after a swap.
func (w *FSWatcher) checkRoot() {
	info, err := os.Stat(w.rootDir())
	if err != nil || !info.IsDir() {
		return // gone for now: compared again on the next check
	}
	physical := physicalRoot(w.root)
	if w.rootID != nil && os.SameFile(w.rootID, info) && physical == w.physical && (!w.rootHeld || w.rootWatched()) {
		return
	}
	w.logger.Info("FSWatcher: the root directory was replaced, watching it again", "root", w.root)
	for _, watched := range w.watcher.WatchList() {
		_ = w.watcher.Remove(watched) // fails only when it is already gone
	}
	w.dropStaleWatches(physical)
	w.rootID, w.physical = info, physical
	if w.isFile {
		w.file = nil
		w.watchFile()
		w.queue(w.root, fsnotify.Create)
	} else {
		w.rescan(w.physical)
	}
	w.rootHeld = w.rootWatched()
}

// dropStaleWatches ends the watches kqueue still holds for the files of the
// root's old directory. kqueue watches each file of a watched directory too,
// by path; when the directory is renamed away it drops the directory's watch
// but keeps its files', so adding the new directory skips a file of the same
// name, and a file restored later is taken for one already seen. Removing a
// directory ends its files' watches, whatever their names, so the directory
// is added and removed again. Elsewhere this only costs a watch added and
// removed.
func (w *FSWatcher) dropStaleWatches(physical string) {
	dirs := []string{physical}
	if w.isFile {
		dirs = dirs[:0]
		for _, file := range w.file {
			dirs = append(dirs, filepath.Dir(file))
		}
	}
	for _, dir := range dirs {
		if w.watcher.Add(dir) == nil {
			_ = w.watcher.Remove(dir)
		}
	}
}

// rootWatched reports whether the root's own directory is still watched.
func (w *FSWatcher) rootWatched() bool {
	dir := w.physical
	if w.isFile {
		if len(w.file) == 0 {
			return false
		}
		dir = filepath.Dir(w.file[0])
	}
	return slices.Contains(w.watcher.WatchList(), dir)
}

// addWatchesRecursive walks root and registers an fsnotify watch on every
// non-excluded directory.
func (w *FSWatcher) addWatchesRecursive(root string) error {
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return nil
		}
		// Exclusions judge the name seeding sees: under a linked root that
		// is the root's own name, not its target's.
		if skipsDir(inroot.Logical(w.root, w.physical, path)) {
			return filepath.SkipDir
		}
		if path != root && gitboundary.IsBoundary(path) {
			return filepath.SkipDir
		}
		if addErr := w.addWatch(path); addErr != nil {
			if w.config.ExistingRootOnly && path == root && errors.Is(addErr, fs.ErrNotExist) {
				return addErr // the root vanished after the walk saw it
			}
			w.logger.Warn("FSWatcher: failed to watch directory",
				"path", path, "error", addErr)
		}
		return nil
	})
}

// skipsDir reports whether a directory's own name keeps it unwatched. It is the
// rule docs and config seeding use, so a file they read is also refreshed.
// Media seeding skips no directory (#757).
func skipsDir(path string) bool {
	return handler.IsDefaultExcludedDir(filepath.Base(path))
}

// rescan watches dir and every directory below it, and queues the files
// already there, for which no event will come. Each directory is watched
// before it is listed, so a file written meanwhile is seen at least once; the
// pending map and the content hash absorb the second sighting.
func (w *FSWatcher) rescan(dir string) {
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // gone, or unreadable, since it was listed
		}
		logical := inroot.Logical(w.root, w.physical, path)
		if !d.IsDir() {
			w.queue(logical, fsnotify.Create)
			return nil
		}
		if skipsDir(logical) || path != w.physical && gitboundary.IsBoundary(path) {
			return filepath.SkipDir
		}
		if err := w.addWatch(path); err != nil {
			w.logger.Warn("FSWatcher: failed to watch directory", "path", path, "error", err)
		}
		return nil
	})
}

// processEvents is the main event loop. It runs in a dedicated goroutine until
// ctx is cancelled or the fsnotify watcher is closed.
func (w *FSWatcher) processEvents(ctx context.Context) {
	defer close(w.events)

	ticker := time.NewTicker(max(w.config.GetDebounceDelay()/4, 10*time.Millisecond))
	defer ticker.Stop()
	rootTicker := time.NewTicker(w.rootEvery)
	defer rootTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return

		case event, ok := <-w.watcher.Events:
			if !ok {
				return
			}
			w.handleFSEvent(event)

		case err, ok := <-w.watcher.Errors:
			if !ok {
				return
			}
			if errors.Is(err, fsnotify.ErrEventOverflow) {
				w.logger.Warn("FSWatcher: the system dropped file events, re-reading the root", "root", w.root)
				w.unwatch(w.root) // a lost event may have been a rename
				w.rescan(w.physical)
				continue
			}
			w.logger.Error("FSWatcher: fsnotify error", "error", err)

		case <-ticker.C:
			w.flushPending(ctx)

		case <-rootTicker.C:
			w.checkRoot()
		}
	}
}

// handleFSEvent inspects a raw fsnotify event. Matching files are accumulated
// in the pending map for debounced processing; new directories are registered,
// and renamed ones are no longer watched under their old path.
func (w *FSWatcher) handleFSEvent(event fsnotify.Event) {
	if len(w.file) > 0 {
		// The watched directory reports the root's neighbours too.
		if slices.Contains(w.file, event.Name) {
			w.queue(w.root, event.Op)
		}
		return
	}
	path := inroot.Logical(w.root, w.physical, event.Name)
	if event.Has(fsnotify.Create) || event.Has(fsnotify.Rename) {
		retired := event.Has(fsnotify.Rename) && w.unwatch(path)
		// A directory before its extension: one may be named like a document.
		// A renamed one may be back under its old name by now, so it is read
		// again too. Lstat, so a link to a directory is never watched:
		// watching it would report files beneath its target, wherever that is.
		if info, err := os.Lstat(path); err == nil && info.IsDir() {
			w.handleNewDirectory(path)
			return
		}
		if retired {
			w.forget(path)
		}
	}
	w.queue(path, event.Op)
}

// within reports whether path is dir or lies below it.
func within(dir, path string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// unwatch ends the watches on dir and everything below it, and reports whether
// there were any. A renamed directory needs it before its new path is watched:
// on Linux a watch belongs to the directory, not to its path, so watching the
// new path returns the old watch, which goes on reporting the old path.
func (w *FSWatcher) unwatch(dir string) bool {
	// Under a linked root a watch is registered in either spelling.
	physical := dir
	if rel, err := filepath.Rel(w.root, dir); err == nil && w.physical != "" {
		physical = filepath.Join(w.physical, rel)
	}
	found := false
	for _, watched := range w.watcher.WatchList() {
		if within(dir, watched) || within(physical, watched) {
			found = true
			_ = w.watcher.Remove(watched) // fails only when it is already gone
		}
	}
	return found
}

// forget drops the recorded content of every file below dir, so a directory
// moved back there is reported again.
func (w *FSWatcher) forget(dir string) {
	w.hashMu.Lock()
	defer w.hashMu.Unlock()
	for path := range w.hashes {
		if within(dir, path) {
			delete(w.hashes, path)
		}
	}
}

// queue makes op the pending change of path, if it is a watched kind of file.
func (w *FSWatcher) queue(path string, op fsnotify.Op) {
	if !w.extensions[strings.ToLower(filepath.Ext(path))] && !slices.Contains(w.config.FileNames, filepath.Base(path)) {
		return
	}
	// Skip files inside excluded directories.
	if rel, err := filepath.Rel(w.root, filepath.Dir(path)); err == nil && handler.IsDefaultExcludedPath(rel) {
		return
	}

	now := w.now()
	w.pendingMu.Lock()
	p, ok := w.pending[path]
	if !ok {
		p.first = now
	}
	p.op, p.last = op, now
	w.pending[path] = p
	w.pendingMu.Unlock()
}

// handleNewDirectory takes in a directory that appeared under the root,
// created or moved there, unless it is excluded or another repository.
func (w *FSWatcher) handleNewDirectory(path string) {
	if !gitboundary.Under(w.root, path) {
		w.rescan(path) // skips path itself when its name or a .git excludes it
	}
}

// flushPending emits ChangeEvent values for the pending paths that are ready:
// quiet for the debounce delay, or pending for maxWaitFactor delays. Paths
// still being written stay pending. It computes the content hash to avoid
// emitting spurious events when the file content has not actually changed.
// A path the output channel has no room for stays pending, its hash untouched,
// until a later tick: waiting here instead would stop reading the system's
// events, whose own queue then overflows.
func (w *FSWatcher) flushPending(ctx context.Context) {
	delay := w.config.GetDebounceDelay()
	now := w.now()
	w.pendingMu.Lock()
	// This goroutine is the channel's only sender, so the room cannot shrink.
	room := cap(w.events) - len(w.events)
	toProcess := make(map[string]fsnotify.Op)
	for path, p := range w.pending {
		if len(toProcess) == room {
			break
		}
		if now.Sub(p.last) >= delay || now.Sub(p.first) >= maxWaitFactor*delay {
			toProcess[path] = p.op
			delete(w.pending, path)
		}
	}
	w.pendingMu.Unlock()
	if len(toProcess) == 0 {
		return
	}

	skipped := 0
	for path, op := range toProcess {
		select {
		case <-ctx.Done():
			return
		default:
		}
		// Checked at flush, not accumulate: a materializing submodule gains
		// its .git gitlink only after its files are written, so this is the
		// first moment the boundary is reliably visible.
		if gitboundary.Under(w.root, path) {
			continue
		}
		// A linked root whose target is gone is deleted, not a link that leaves
		// the root.
		if len(w.file) > 0 {
			if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
				w.processOne(path, fsnotify.Remove)
				continue
			}
		}
		// A link that resolves outside the root is never read. Its cached
		// hash is dropped so a regular file later written there is new.
		if inroot.Escapes(w.root, path) {
			skipped++
			w.hashMu.Lock()
			delete(w.hashes, path)
			w.hashMu.Unlock()
			continue
		}
		w.processOne(path, op)
	}
	inroot.Report(w.logger, w.root, skipped)
}

// processOne resolves a single pending file change into at most one
// ChangeEvent and sends it on the output channel, which has room for it.
func (w *FSWatcher) processOne(path string, op fsnotify.Op) {
	if op.Has(fsnotify.Remove) || op.Has(fsnotify.Rename) {
		w.hashMu.Lock()
		delete(w.hashes, path)
		w.hashMu.Unlock()
		w.events <- handler.ChangeEvent{
			Path:      path,
			Operation: handler.OperationDelete,
		}
		return
	}

	// Stat — file might have been removed between the event and now.
	if _, err := os.Stat(path); os.IsNotExist(err) {
		w.events <- handler.ChangeEvent{
			Path:      path,
			Operation: handler.OperationDelete,
		}
		return
	}

	content, err := os.ReadFile(path)
	if err != nil {
		w.logger.Warn("FSWatcher: failed to read file", "path", path, "error", err)
		return
	}

	newHash := ContentHash(content)
	oldHash, hadHash := w.GetHash(path)
	if hadHash && oldHash == newHash {
		// Content unchanged — suppress the event.
		return
	}
	w.SetHash(path, newHash)

	var op2 handler.ChangeOperation
	if op.Has(fsnotify.Create) || !hadHash {
		op2 = handler.OperationCreate
	} else {
		op2 = handler.OperationModify
	}

	w.events <- handler.ChangeEvent{
		Path:      path,
		Operation: op2,
		// Entities are populated by the handler layer (doc.Handler/ConfigHandler)
		// after reading and parsing the file content.
	}
}
