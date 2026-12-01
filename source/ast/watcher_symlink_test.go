package ast

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semsource/internal/testutil"
)

// recordingParser records every path it is asked to parse.
type recordingParser struct {
	mu    sync.Mutex
	paths []string
}

func (p *recordingParser) ParseFile(_ context.Context, path string) (*ParseResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paths = append(p.paths, path)
	return &ParseResult{Path: path, Hash: path}, nil
}

// TestWatcher_SkipsALinkThatLeavesTheRoot: creating a link to a source file
// outside the watched root emits no change event and the parser never reads
// it. Two regular files are the synchronization points: the second is written
// only after the first's event arrives, so it flushes after any pass that
// could have carried the link.
//
// spec: asset-ingestion-guards / A source never reads a file that resolves outside its root
func TestWatcher_SkipsALinkThatLeavesTheRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "outside.go")
	if err := os.WriteFile(outside, []byte("package main // "+testutil.OutsideMarker+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	logger, logs := testutil.NewLogRecorder()
	parser := &recordingParser{}
	w, err := NewWatcherWithParser(WatcherConfig{
		RepoRoot: root, DebounceDelay: 10 * time.Millisecond, FileExtensions: []string{".go"}, Logger: logger,
	}, parser)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Stop(context.Background()) })

	leak := filepath.Join(root, "leak.go")
	if err := os.Symlink(outside, leak); err != nil {
		t.Fatal(err)
	}
	var seen []WatchEvent
	awaitPath := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte("package main\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for {
			ev, ok := testutil.ReceiveWithin(t, w.Events(), 10*time.Second)
			if !ok {
				t.Fatalf("no event for %s", name)
			}
			seen = append(seen, ev)
			if ev.Path == name {
				return
			}
		}
	}
	awaitPath("first.go")
	awaitPath("second.go")

	for _, ev := range seen {
		if ev.Path == "leak.go" {
			t.Errorf("a change event was emitted for the outward link: %+v", ev)
		}
	}
	parser.mu.Lock()
	for _, p := range parser.paths {
		if p == leak {
			t.Errorf("the parser read the outward link %s", p)
		}
	}
	parser.mu.Unlock()
	want := []map[string]string{{"root": root, "skipped": "1"}}
	if got := logs.Attrs(testutil.SkippedLinksMessage); !reflect.DeepEqual(got, want) {
		t.Errorf("skip reports = %v, want %v", got, want)
	}
}
