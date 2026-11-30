package fswatcher_test

import (
	"context"
	"log/slog"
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
// the watched root emits no change event. The skip report is the
// synchronization point: the pass that skips the link writes it after every
// event that pass sends. A regular file written afterwards proves the watcher
// still emits, and its event bounds the window in which a link event would show.
// Waiting on regular files alone raced (#520): kqueue can report the link after
// a sibling, so the link's pass may be the last one awaited, and the test then
// read the log before that pass wrote its report.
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
	signal := &reportSignal{Handler: slog.Default().Handler(), reported: make(chan struct{}, 1)}
	slog.SetDefault(slog.New(signal))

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
	if _, ok := testutil.ReceiveWithin(t, signal.reported, 10*time.Second); !ok {
		t.Fatal("no skip report for the outward link")
	}
	awaitPath(filepath.Join(root, "regular.md"))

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

// reportSignal forwards every record to the wrapped handler and signals
// reported once the handler has kept a skip report, so a test can wait on the
// report itself.
type reportSignal struct {
	slog.Handler
	reported chan struct{}
}

// Handle implements slog.Handler.
func (h *reportSignal) Handle(ctx context.Context, rec slog.Record) error {
	err := h.Handler.Handle(ctx, rec)
	if rec.Message == testutil.SkippedLinksMessage {
		select {
		case h.reported <- struct{}{}:
		default:
		}
	}
	return err
}
