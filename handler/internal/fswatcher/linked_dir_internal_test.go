package fswatcher

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fsnotify/fsnotify"
)

// TestHandleFSEvent_RegistersNoWatchOnALinkedDirectory: the create event for
// a symbolic link to a directory registers no watch, on the link or on its
// target, so nothing beneath the target is ever reported. The event is
// handed to the watcher directly, so the outcome does not depend on how the
// platform's notifier reports a new link.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestHandleFSEvent_RegistersNoWatchOnALinkedDirectory(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	for _, dir := range []string{root, outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	linked := filepath.Join(root, "linked")
	if err := os.Symlink(outside, linked); err != nil {
		t.Fatal(err)
	}
	w, err := New(WatchConfig{Enabled: true, DebounceDelay: "10ms", FileExtensions: []string{".md"}}, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Stop() })

	w.handleFSEvent(fsnotify.Event{Name: linked, Op: fsnotify.Create})

	if got := w.watcher.WatchList(); len(got) != 0 {
		t.Errorf("watches after a linked directory was created = %q, want none", got)
	}
}
