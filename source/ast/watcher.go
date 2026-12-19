package ast

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/buildoutput"
	"github.com/c360studio/semsource/internal/gitboundary"
	"github.com/c360studio/semsource/internal/inroot"
	"github.com/fsnotify/fsnotify"
)

const (
	// eventChannelBuffer is the size of the watch event channel.
	// Increased from 100 to handle bursts during large refactoring operations.
	eventChannelBuffer = 1000
)

// WatcherConfig configures the file watcher
type WatcherConfig struct {
	// RepoRoot is the root directory to watch
	RepoRoot string

	// Authority is the effective deployment identity for entity IDs.
	Authority entityid.Authority

	// Project is the project name for entity IDs
	Project string

	// DebounceDelay is how long to wait for more changes before processing
	DebounceDelay time.Duration

	// Logger for logging events
	Logger *slog.Logger

	// FileExtensions to watch (e.g., ".go", ".ts", ".tsx")
	// If empty, defaults to [".go"]
	FileExtensions []string

	// ExcludeDirs are directory names to skip (e.g., "vendor", "node_modules")
	// If empty, defaults to ["vendor"]
	ExcludeDirs []string
}

// WatchEvent represents a file change event
type WatchEvent struct {
	// Path is the file path relative to repo root
	Path string

	// Operation is the type of change
	Operation WatchOperation

	// Result is the parse result (nil for delete operations)
	Result *ParseResult

	// Error if parsing failed
	Error error
}

// WatchOperation indicates the type of file operation
type WatchOperation string

// OpCreate, OpModify, and OpDelete enumerate the types of file watch operation.
const (
	OpCreate WatchOperation = "create"
	OpModify WatchOperation = "modify"
	OpDelete WatchOperation = "delete"
)

// FileParser is the interface for language-specific parsers
type FileParser interface {
	ParseFile(ctx context.Context, filePath string) (*ParseResult, error)
}

// Watcher watches for source file changes and emits parse results
type Watcher struct {
	config     WatcherConfig
	parser     FileParser
	watcher    *fsnotify.Watcher
	logger     *slog.Logger
	extensions map[string]bool // set of watched extensions
	excludes   map[string]bool // set of excluded directory names

	// physical is the directory watches are registered under: RepoRoot, or
	// its target when RepoRoot is a link (inroot.Physical). Set by Start
	// before the event goroutine runs; event paths are mapped back to
	// RepoRoot's spelling.
	physical string

	// Debouncing: collect changes before processing
	pendingMu sync.Mutex
	pending   map[string]fsnotify.Op // path → most recent operation

	// State tracking for change detection
	hashMu sync.RWMutex
	hashes map[string]string // path → content hash

	// Output channel
	events chan WatchEvent

	// The event producer owns output closure; Stop cancels and joins it.
	lifecycleMu sync.Mutex
	started     bool
	stopping    bool
	cancel      context.CancelFunc
	done        chan struct{}
	finishOnce  sync.Once
	closeOnce   sync.Once
	closeErr    error

	// Metrics
	droppedEvents atomic.Int64
}

// NewWatcher creates a new file watcher
func NewWatcher(config WatcherConfig) (*Watcher, error) {
	return NewWatcherWithParser(config, nil)
}

// NewWatcherWithParser creates a new file watcher with a custom parser
func NewWatcherWithParser(config WatcherConfig, parser FileParser) (*Watcher, error) {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	logger := config.Logger
	if logger == nil {
		logger = slog.Default()
	}

	debounce := config.DebounceDelay
	if debounce == 0 {
		debounce = 100 * time.Millisecond
	}

	if debounce < 0 {
		_ = fsw.Close()
		return nil, fmt.Errorf("watcher debounce must be positive")
	}
	config.DebounceDelay = debounce

	// Build extension set
	extensions := make(map[string]bool)
	if len(config.FileExtensions) == 0 {
		extensions[".go"] = true
	} else {
		for _, ext := range config.FileExtensions {
			extensions[ext] = true
		}
	}

	// Build exclude set
	excludes := make(map[string]bool)
	if len(config.ExcludeDirs) == 0 {
		excludes["vendor"] = true
	} else {
		for _, dir := range config.ExcludeDirs {
			excludes[dir] = true
		}
	}

	// Default to Go parser if none provided (uses registry)
	if parser == nil {
		var err error
		parser, err = DefaultRegistry.CreateParser("go", config.Authority, config.Project, config.RepoRoot)
		if err != nil {
			_ = fsw.Close()
			return nil, err
		}
	}

	return &Watcher{
		config:     config,
		parser:     parser,
		watcher:    fsw,
		logger:     logger,
		extensions: extensions,
		excludes:   excludes,
		pending:    make(map[string]fsnotify.Op),
		hashes:     make(map[string]string),
		events:     make(chan WatchEvent, eventChannelBuffer),
		done:       make(chan struct{}),
	}, nil
}

// Events returns the channel of watch events
func (w *Watcher) Events() <-chan WatchEvent {
	return w.events
}

// deliveryExcludes reports whether the event filter drops a file at the
// repo-relative path rel: an excluded name followed by a separator anywhere in
// it, so "myvendor/dep.go" is dropped for the "vendor" exclusion although
// addWatches watches myvendor.
func (w *Watcher) deliveryExcludes(rel string) bool {
	for excludeDir := range w.excludes {
		if strings.Contains(rel, excludeDir+"/") {
			return true
		}
	}
	return false
}

// AdmitsDir reports whether this watcher delivers events for files in the
// repo-relative directory dir: no segment excluded or hidden, and no nested
// git root on the way down (the rules addWatches applies), and no path the
// event filter drops (deliveryExcludes). A parser resolving declarations in other
// directories uses it so a watch event never targets a package the watch skips.
func (w *Watcher) AdmitsDir(dir string) bool {
	dir = filepath.Clean(dir)
	if dir == "." {
		return true
	}
	if w.deliveryExcludes(dir + "/") { // e.g. myvendor/: watched, never delivered
		return false
	}
	cur := w.config.RepoRoot
	for _, seg := range strings.Split(filepath.ToSlash(dir), "/") {
		if w.excludes[seg] || strings.HasPrefix(seg, ".") {
			return false
		}
		cur = filepath.Join(cur, seg)
		if gitboundary.IsBoundary(cur) || buildoutput.IsCargoTarget(cur) {
			return false
		}
	}
	return true
}

// Start begins watching the repository for changes
func (w *Watcher) Start(ctx context.Context) error {
	w.lifecycleMu.Lock()
	if w.started || w.stopping {
		w.lifecycleMu.Unlock()
		return fmt.Errorf("watcher is one-shot: already started or stopped")
	}
	w.started = true
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	w.cancel = cancel
	w.lifecycleMu.Unlock()
	// Stop can cancel traversal without waiting for filesystem I/O under a lock,
	// while Start's own ctx bounds the initial watch traversal (ADR-113).
	startCtx, startCancel := context.WithCancel(ctx)
	defer startCancel()
	stopForward := context.AfterFunc(runCtx, startCancel)
	defer stopForward()
	w.physical = inroot.Physical(w.config.RepoRoot)
	if err := w.addWatchesRecursive(startCtx, w.physical); err != nil {
		cancel()
		closeErr := w.closeNative()
		w.finish()
		return errors.Join(err, closeErr)
	}
	go func() {
		defer w.finish()
		defer w.closeNative()
		defer cancel()
		w.processEvents(runCtx)
	}()
	w.logger.Info("File watcher started", "root", w.config.RepoRoot, "debounce", w.config.DebounceDelay)
	return nil
}

// Stop cancels the exact event producer and joins it before output closure.
// A deadline leaves ownership intact so the caller can retry the join.
func (w *Watcher) Stop(ctx context.Context) error {
	w.lifecycleMu.Lock()
	w.stopping = true
	cancel, started := w.cancel, w.started
	w.lifecycleMu.Unlock()
	if cancel != nil {
		cancel()
	}
	closeErr := w.closeNative()
	if !started {
		w.finish()
	}
	select {
	case <-w.done:
		return closeErr
	default:
	}
	select {
	case <-w.done:
		return closeErr
	case <-ctx.Done():
		return errors.Join(closeErr, fmt.Errorf("join file watcher: %w", ctx.Err()))
	}
}

func (w *Watcher) closeNative() error {
	w.closeOnce.Do(func() { w.closeErr = w.watcher.Close() })
	return w.closeErr
}

func (w *Watcher) finish() {
	w.finishOnce.Do(func() {
		close(w.events)
		close(w.done)
	})
}

// SetHash records the hash for a file (used during initial indexing)
func (w *Watcher) SetHash(path, hash string) {
	w.hashMu.Lock()
	defer w.hashMu.Unlock()
	w.hashes[path] = hash
}

// GetHash returns the recorded hash for a file
func (w *Watcher) GetHash(path string) (string, bool) {
	w.hashMu.RLock()
	defer w.hashMu.RUnlock()
	hash, ok := w.hashes[path]
	return hash, ok
}

// addWatchesRecursive adds watches to all directories
func (w *Watcher) addWatchesRecursive(ctx context.Context, root string) error {
	return filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}

		// Only watch directories
		if !info.IsDir() {
			return nil
		}

		// Skip excluded and hidden directories. Exclusions judge the name
		// seeding sees: under a linked root that is the root's own name, not
		// its target's (a hidden backing directory must not leave a visible
		// root unwatched).
		base := filepath.Base(inroot.Logical(w.config.RepoRoot, w.physical, path))
		if w.excludes[base] || strings.HasPrefix(base, ".") {
			return filepath.SkipDir
		}

		// A nested git working tree is another source's scope.
		if path != root && (gitboundary.IsBoundary(path) || buildoutput.IsCargoTarget(path)) {
			return filepath.SkipDir
		}

		// Add watch
		if err := w.watcher.Add(path); err != nil {
			w.logger.Warn("Failed to watch directory",
				"path", path,
				"error", err)
		} else {
			w.logger.Debug("Watching directory", "path", path)
		}

		return nil
	})
}

// processEvents handles fsnotify events with debouncing
func (w *Watcher) processEvents(ctx context.Context) {
	ticker := time.NewTicker(w.config.DebounceDelay)
	defer ticker.Stop()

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
			w.logger.Error("Watcher error", "error", err)

		case <-ticker.C:
			w.flushPending(ctx)
		}
	}
}

// handleFSEvent processes a single fsnotify event
func (w *Watcher) handleFSEvent(event fsnotify.Event) {
	path := inroot.Logical(w.config.RepoRoot, w.physical, event.Name)

	// Check if it's a watched file extension
	ext := filepath.Ext(path)
	if !w.extensions[ext] {
		// But handle directory creation (for new watches). Lstat, so a link
		// to a directory is never watched: watching it would report files
		// beneath its target, wherever that is.
		if event.Has(fsnotify.Create) {
			if info, err := os.Lstat(path); err == nil && info.IsDir() {
				w.handleNewDirectory(path)
			}
		}
		return
	}

	// Skip files in excluded directories
	relPath, _ := filepath.Rel(w.config.RepoRoot, path)
	if w.deliveryExcludes(relPath) {
		return
	}

	// Accumulate pending changes
	w.pendingMu.Lock()
	w.pending[path] = event.Op
	w.pendingMu.Unlock()

	w.logger.Debug("File change detected",
		"path", relPath,
		"op", event.Op.String())
}

// handleNewDirectory adds a watch to a newly created directory
func (w *Watcher) handleNewDirectory(path string) {
	base := filepath.Base(path)
	if w.excludes[base] || strings.HasPrefix(base, ".") {
		return
	}
	if gitboundary.IsBoundary(path) || gitboundary.Under(w.config.RepoRoot, path) ||
		buildoutput.IsCargoTarget(path) || buildoutput.Under(w.config.RepoRoot, path) {
		return
	}

	if err := w.watcher.Add(path); err != nil {
		w.logger.Warn("Failed to watch new directory",
			"path", path,
			"error", err)
	} else {
		w.logger.Debug("Added watch for new directory", "path", path)
	}
}

// flushPending processes accumulated changes
func (w *Watcher) flushPending(ctx context.Context) {
	w.pendingMu.Lock()
	if len(w.pending) == 0 {
		w.pendingMu.Unlock()
		return
	}

	// Copy and clear pending
	toProcess := make(map[string]fsnotify.Op)
	for k, v := range w.pending {
		toProcess[k] = v
	}
	w.pending = make(map[string]fsnotify.Op)
	w.pendingMu.Unlock()

	// Process each change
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
		if gitboundary.Under(w.config.RepoRoot, path) || buildoutput.Under(w.config.RepoRoot, path) {
			continue
		}

		relPath, _ := filepath.Rel(w.config.RepoRoot, path)

		// A link that resolves outside the root is never parsed. Its cached
		// hash is dropped so a regular file later written there is new.
		if inroot.Escapes(w.config.RepoRoot, path) {
			skipped++
			w.hashMu.Lock()
			delete(w.hashes, relPath)
			w.hashMu.Unlock()
			continue
		}

		event := WatchEvent{Path: relPath}

		if op.Has(fsnotify.Remove) || op.Has(fsnotify.Rename) {
			// File deleted or renamed (treat rename as delete + create)
			event.Operation = OpDelete

			// Remove from hash cache
			w.hashMu.Lock()
			delete(w.hashes, relPath)
			w.hashMu.Unlock()

			w.sendEvent(event)
			continue
		}

		// Check if file still exists
		if _, err := os.Stat(path); os.IsNotExist(err) {
			event.Operation = OpDelete
			w.sendEvent(event)
			continue
		}

		w.parseAndSend(ctx, path, relPath, op, event)
	}
	inroot.Report(w.logger, w.config.RepoRoot, skipped)
}

// parseAndSend parses the changed file at path and sends its event: the parse
// error, or the result when its content hash changed.
func (w *Watcher) parseAndSend(ctx context.Context, path, relPath string, op fsnotify.Op, event WatchEvent) {
	result, err := w.parser.ParseFile(ctx, path)
	if err != nil {
		// The cached hash is dropped, so restoring the bytes that last
		// parsed is an event again: consumers that reacted to the
		// failure (a Go package's re-check) see the recovery.
		w.hashMu.Lock()
		delete(w.hashes, relPath)
		w.hashMu.Unlock()
		event.Error = err
		w.sendEvent(event)
		return
	}

	// Check if content actually changed
	oldHash, hadHash := w.GetHash(relPath)
	if hadHash && oldHash == result.Hash {
		return // content unchanged
	}
	w.SetHash(relPath, result.Hash)

	if op.Has(fsnotify.Create) || !hadHash {
		event.Operation = OpCreate
	} else {
		event.Operation = OpModify
	}
	event.Result = result
	w.sendEvent(event)
}

// sendEvent sends an event to the output channel
func (w *Watcher) sendEvent(event WatchEvent) {
	select {
	case w.events <- event:
		w.logger.Debug("Sent watch event",
			"path", event.Path,
			"op", event.Operation)
	default:
		dropped := w.droppedEvents.Add(1)
		w.logger.Warn("Event channel full, dropping event",
			"path", event.Path,
			"total_dropped", dropped)
	}
}

// DroppedEvents returns the number of events dropped due to channel overflow
func (w *Watcher) DroppedEvents() int64 {
	return w.droppedEvents.Load()
}
