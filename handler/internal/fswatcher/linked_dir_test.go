package fswatcher_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/handler/internal/fswatcher"
	"github.com/c360studio/semsource/internal/testutil"
)

// startMarkdownWatcher starts a watcher on root for .md files.
func startMarkdownWatcher(t *testing.T, root string) *fswatcher.FSWatcher {
	t.Helper()
	w, err := fswatcher.New(fswatcher.WatchConfig{Enabled: true, DebounceDelay: "10ms", FileExtensions: []string{".md"}}, root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = w.Stop() })
	if err := w.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return w
}

// writeAndAwait writes path and returns every event received up to and
// including the one for path.
func writeAndAwait(t *testing.T, w *fswatcher.FSWatcher, path string) []handler.ChangeEvent {
	t.Helper()
	if err := os.WriteFile(path, []byte("regular"), 0o644); err != nil {
		t.Fatal(err)
	}
	var seen []handler.ChangeEvent
	for {
		ev, ok := testutil.ReceiveWithin(t, w.Events(), 10*time.Second)
		if !ok {
			t.Fatalf("no event for %s; received %+v", path, seen)
		}
		seen = append(seen, ev)
		if ev.Path == path {
			return seen
		}
	}
}

// TestFSWatcher_WatchesARootReachedThroughALink: a watched root that is a
// symbolic link to a directory is watched like the directory, and a change
// is reported under the root's own spelling, at the top and one level down.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestFSWatcher_WatchesARootReachedThroughALink(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "real")
	if err := os.MkdirAll(filepath.Join(target, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	via := filepath.Join(base, "via")
	if err := os.Symlink("real", via); err != nil {
		t.Fatal(err)
	}
	w := startMarkdownWatcher(t, via)

	writeAndAwait(t, w, filepath.Join(via, "top.md"))
	writeAndAwait(t, w, filepath.Join(via, "sub", "deep.md"))
}
