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
// Exclusions apply to the root's own name, as seeding applies them, so a
// visible root backed by a hidden directory is watched too.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestFSWatcher_WatchesARootReachedThroughALink(t *testing.T) {
	for _, target := range []string{"real", ".versions"} {
		t.Run(target, func(t *testing.T) {
			base := t.TempDir()
			if err := os.MkdirAll(filepath.Join(base, target, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			via := filepath.Join(base, "via")
			if err := os.Symlink(target, via); err != nil {
				t.Fatal(err)
			}
			w := startMarkdownWatcher(t, via)

			writeAndAwait(t, w, filepath.Join(via, "top.md"))
			writeAndAwait(t, w, filepath.Join(via, "sub", "deep.md"))
		})
	}
}

// TestFSWatcher_DoesNotDescendALinkedDirectory: a symbolic link to a
// directory outside the root, created while the watcher runs, is not
// watched, so a file written in that directory emits no event and is never
// read. Regular files are the synchronization points: the link exists before
// the first is written, the outside file before the second, and the third is
// written only after the second's event arrives, so it flushes after any pass
// that could have carried the outside file.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestFSWatcher_DoesNotDescendALinkedDirectory(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	for _, dir := range []string{root, outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w := startMarkdownWatcher(t, root)

	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	seen := writeAndAwait(t, w, filepath.Join(root, "first.md"))
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte(testutil.OutsideMarker), 0o644); err != nil {
		t.Fatal(err)
	}
	seen = append(seen, writeAndAwait(t, w, filepath.Join(root, "second.md"))...)
	seen = append(seen, writeAndAwait(t, w, filepath.Join(root, "third.md"))...)

	for _, ev := range seen {
		switch ev.Path {
		case filepath.Join(root, "first.md"), filepath.Join(root, "second.md"), filepath.Join(root, "third.md"):
		default:
			t.Errorf("an event was emitted for a file in the linked directory: %+v", ev)
		}
	}
}
