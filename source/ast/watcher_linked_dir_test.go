package ast

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/c360studio/semsource/internal/testutil"
)

// TestWatcher_WatchesARootReachedThroughALink: a watched repository root that
// is a symbolic link to a directory is watched like the directory; a change
// is reported relative to the root and parsed under the root's own spelling,
// at the top and one level down. Exclusions apply to the root's own name, as
// seeding applies them, so a visible root backed by a hidden directory is
// watched too.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestWatcher_WatchesARootReachedThroughALink(t *testing.T) {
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
			parser := &recordingParser{}
			w, err := NewWatcherWithParser(WatcherConfig{
				RepoRoot: via, DebounceDelay: 10 * time.Millisecond, FileExtensions: []string{".go"},
			}, parser)
			if err != nil {
				t.Fatal(err)
			}
			if err := w.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = w.Stop(context.Background()) })

			for _, rel := range []string{"top.go", "sub/deep.go"} {
				if err := os.WriteFile(filepath.Join(via, rel), []byte("package main\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				for {
					ev, ok := testutil.ReceiveWithin(t, w.Events(), 10*time.Second)
					if !ok {
						t.Fatalf("no event for %s", rel)
					}
					if ev.Path == rel {
						break
					}
				}
			}
			parser.mu.Lock()
			defer parser.mu.Unlock()
			for _, want := range []string{filepath.Join(via, "top.go"), filepath.Join(via, "sub", "deep.go")} {
				if !slices.Contains(parser.paths, want) {
					t.Errorf("parsed paths = %q, want %q among them", parser.paths, want)
				}
			}
		})
	}
}

// TestWatcher_RegistersNoWatchOnALinkedDirectory: the create event for a
// symbolic link to a directory registers no watch, on the link or on its
// target. The event is handed to the watcher directly, so the outcome does
// not depend on how the platform's notifier reports a new link.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestWatcher_RegistersNoWatchOnALinkedDirectory(t *testing.T) {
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
	w, err := NewWatcherWithParser(WatcherConfig{
		RepoRoot: root, DebounceDelay: 10 * time.Millisecond, FileExtensions: []string{".go"},
	}, &recordingParser{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Stop(context.Background()) })

	w.handleFSEvent(fsnotify.Event{Name: linked, Op: fsnotify.Create})

	if got := w.watcher.WatchList(); len(got) != 0 {
		t.Errorf("watches after a linked directory was created = %q, want none", got)
	}
}
