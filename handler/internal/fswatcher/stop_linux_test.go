package fswatcher

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/internal/workerjoin"
)

// Stop returns although fsnotify is sending an error that nothing else
// receives, which it does while holding the lock its Close needs (#768): the
// watcher was cancelled, or never started.
//
// spec: entity-staleness / An unavailable docs root does not hold back its siblings
func TestStop_ReturnsWhileAnErrorIsPending(t *testing.T) {
	for _, started := range []bool{true, false} {
		root := filepath.Join(t.TempDir(), "docs")
		file := filepath.Join(root, "a.md")
		if err := os.Mkdir(root, 0o755); err != nil {
			t.Fatal(err)
		}
		w, err := New(WatchConfig{Enabled: true}, root)
		if err != nil {
			t.Fatal(err)
		}
		if started {
			ctx, cancel := context.WithCancel(context.Background())
			if err := w.Start(ctx); err != nil {
				t.Fatal(err)
			}
			cancel()
			// Closed once nothing reads fsnotify any more.
			if err := workerjoin.Channel(t.Context(), w.Events()); err != nil {
				t.Fatal(err)
			}
		} else if err := w.addWatch(root); err != nil {
			t.Fatal(err)
		}

		// fsnotify cannot get past a.md's event until it is received below. By
		// then the renamed directory is gone, and with it the kernel's watch,
		// so removing that watch fails.
		if err := os.WriteFile(file, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		old := root + "-old"
		if err := os.Rename(root, old); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(old); err != nil {
			t.Fatal(err)
		}
		deadline := time.After(10 * time.Second)
		for buf := make([]byte, 1<<20); !strings.Contains(string(buf[:runtime.Stack(buf, true)]), "sendError"); {
			select {
			case <-w.watcher.Events:
			case <-deadline:
				t.Fatal("fsnotify never sent an error; the fixture is vacuous")
			default:
				runtime.Gosched()
			}
		}

		stopped := make(chan error, 1)
		go func() { stopped <- w.Stop() }()
		select {
		case err := <-stopped:
			if err != nil {
				t.Errorf("started = %v: Stop: %v", started, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("started = %v: Stop did not return", started)
		}
	}
}
