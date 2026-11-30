package ast

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/c360studio/semsource/internal/testutil"
)

// TestWatcher_WatchesARootReachedThroughALink: a watched repository root that
// is a symbolic link to a directory is watched like the directory; a change
// is reported relative to the root and parsed under the root's own spelling,
// at the top and one level down.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestWatcher_WatchesARootReachedThroughALink(t *testing.T) {
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "real", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	via := filepath.Join(base, "via")
	if err := os.Symlink("real", via); err != nil {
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
}
