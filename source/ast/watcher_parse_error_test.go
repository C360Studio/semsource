package ast

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/internal/testutil"
)

// contentParser fails on content holding "BROKEN" and hashes by content.
type contentParser struct{}

func (contentParser) ParseFile(_ context.Context, path string) (*ParseResult, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(b), "BROKEN") {
		return nil, errors.New("syntax error")
	}
	return &ParseResult{Path: path, Hash: string(b)}, nil
}

// TestWatcher_RestoringBytesAfterAParseErrorIsAnEvent: a file that fails to
// parse and then gets back the bytes that last parsed emits a change event
// again, so a consumer that reacted to the failure (a Go package re-check)
// sees the recovery (#716 review 1, finding 4). Two later files are the
// synchronization points.
//
// spec: code-call-graph / A Go watch edit reconciles its whole package
func TestWatcher_RestoringBytesAfterAParseErrorIsAnEvent(t *testing.T) {
	root := t.TempDir()
	logger, _ := testutil.NewLogRecorder()
	w, err := NewWatcherWithParser(WatcherConfig{
		RepoRoot: root, DebounceDelay: 10 * time.Millisecond, FileExtensions: []string{".go"}, Logger: logger,
	}, contentParser{})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Stop(context.Background()) })

	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	next := func(name string) WatchEvent {
		t.Helper()
		for {
			ev, ok := testutil.ReceiveWithin(t, w.Events(), 10*time.Second)
			if !ok {
				t.Fatalf("no event for %s", name)
			}
			if ev.Path == name {
				return ev
			}
		}
	}

	write("a.go", "package a // v1\n")
	if ev := next("a.go"); ev.Result == nil {
		t.Fatalf("first write: %+v, want a result", ev)
	}
	write("a.go", "package a // BROKEN\n")
	if ev := next("a.go"); ev.Error == nil {
		t.Fatalf("broken write: %+v, want the parse error", ev)
	}
	write("a.go", "package a // v1\n")
	// z1's event means the batch holding the restore has flushed; z2 is
	// written after it, so it flushes in a later batch.
	write("z1.go", "package a\n")
	restored := false
	collect := func(name string) {
		t.Helper()
		for {
			ev, ok := testutil.ReceiveWithin(t, w.Events(), 10*time.Second)
			if !ok {
				t.Fatalf("no event for %s", name)
			}
			if ev.Path == "a.go" && ev.Result != nil {
				restored = true
			}
			if ev.Path == name {
				return
			}
		}
	}
	collect("z1.go")
	write("z2.go", "package a\n")
	collect("z2.go")
	if !restored {
		t.Fatal("restoring a.go's last parsed bytes after a parse error emitted no event, want a.go with a result")
	}
}
