package fswatcher_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/handler/internal/fswatcher"
	"github.com/c360studio/semsource/internal/testutil"
)

// TestFSWatcher_SkipsALinkThatLeavesTheRoot: creating a link to a file outside
// the watched root emits no change event. Two regular files are the
// synchronization points: the second is written only after the first's event
// arrives, so it flushes after any pass that could have carried the link.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestFSWatcher_SkipsALinkThatLeavesTheRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside.md")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte(testutil.OutsideMarker), 0o644); err != nil {
		t.Fatal(err)
	}
	logs := testutil.CaptureDefaultLog(t)

	w, err := fswatcher.New(fswatcher.WatchConfig{Enabled: true, DebounceDelay: "10ms", FileExtensions: []string{".md"}}, root)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = w.Stop() })
	if err := w.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	leak := filepath.Join(root, "leak.md")
	if err := os.Symlink(outside, leak); err != nil {
		t.Fatal(err)
	}
	var seen []handler.ChangeEvent
	awaitPath := func(path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("regular"), 0o644); err != nil {
			t.Fatal(err)
		}
		for {
			ev, ok := testutil.ReceiveWithin(t, w.Events(), 10*time.Second)
			if !ok {
				t.Fatalf("no event for %s", path)
			}
			seen = append(seen, ev)
			if ev.Path == path {
				return
			}
		}
	}
	awaitPath(filepath.Join(root, "first.md"))
	awaitPath(filepath.Join(root, "second.md"))

	for _, ev := range seen {
		if ev.Path == leak {
			t.Errorf("a change event was emitted for the outward link: %+v", ev)
		}
	}
	want := []map[string]string{{"root": root, "skipped": "1"}}
	if got := logs.Attrs(testutil.SkippedLinksMessage); !reflect.DeepEqual(got, want) {
		t.Errorf("skip reports = %v, want %v", got, want)
	}
}
