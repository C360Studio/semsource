package ast

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/c360studio/semsource/internal/testutil"
)

// A first build creates target/ before its tag, so the watcher may already
// watch the directory: what is written there still gives no event.
// spec: rust-symbol-extraction / Cargo build output is not source
func TestWatcher_SkipsCargoOutput(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"src", "target/debug", "src/target"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	parser := &recordingParser{}
	w, err := NewWatcherWithParser(WatcherConfig{RepoRoot: root, DebounceDelay: 10 * time.Millisecond, FileExtensions: []string{".rs"}}, parser)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Stop(context.Background()) })

	// The tag arrives after the watch; then one generated file and, last, two
	// real ones. The last event proves the generated file's was dropped.
	for _, rel := range []string{"target/CACHEDIR.TAG", "target/debug/gen.rs", "src/target/mod.rs", "src/last.rs"} {
		if err := os.WriteFile(filepath.Join(root, rel), []byte("fn f() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	for !seen["src/last.rs"] || !seen["src/target/mod.rs"] {
		ev, ok := testutil.ReceiveWithin(t, w.Events(), 10*time.Second)
		if !ok {
			t.Fatalf("events so far: %v", seen)
		}
		seen[ev.Path] = true
	}
	if seen["target/debug/gen.rs"] {
		t.Error("an event for Cargo output")
	}
	if w.AdmitsDir("target/debug") || !w.AdmitsDir("src/target") {
		t.Error("AdmitsDir disagrees with the watch")
	}
}
