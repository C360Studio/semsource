package videosource

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	videohandler "github.com/c360studio/semsource/handler/video"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/rootlifecycle"
)

// A file whose ID cannot fit even hashed publishes nothing, so the status
// report's error count is the only place its refusal shows. The seed counts
// it once; a watch event that re-reads such a file counts again.
//
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestVideoSourceStatusCountsOverLongIDRefusals(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// 141 bytes of org+platform (the authority budget) and an 80-byte system
	// leave 20 bytes for the instance; the hashed form needs 66.
	authority := entityid.Authority{Org: strings.Repeat("o", 70), Platform: strings.Repeat("p", 71)}
	root := filepath.Join(t.TempDir(), strings.Repeat("s", 80))
	writeFile(t, filepath.Join(root, "a-very-long-cover-name.mp4"), []byte("bytes"))

	pub, err := entitypub.New(&recordingStream{}, logger)
	if err != nil {
		t.Fatal(err)
	}
	pub.Start(ctx)
	t.Cleanup(func() { _ = pub.Stop(context.Background()) })
	sc := &sourceCfg{paths: []string{root}, watchEnabled: true}
	c := &Component{
		authority: authority,
		publisher: pub,
		distinct:  entitypub.NewDistinctTracker(),
		logger:    logger,
		handler:   videohandler.New(videohandler.WithAuthority(authority), videohandler.WithLogger(logger)),
		sourceCfg: sc,
	}
	c.lifecycle = rootlifecycle.New(rootlifecycle.Config{
		Instance: "video-source", Org: authority.Org, Paths: sc.paths, Watching: true,
		System: entityid.SystemSlug, Logger: logger, Workers: &c.workers,
	})

	if err := c.ingestOnce(ctx); err != nil {
		t.Fatalf("ingestOnce: %v", err)
	}
	if got := c.buildStatusReport("watching").ErrorCount; got != 1 {
		t.Errorf("after the seed ErrorCount = %d, want 1 (the refused file)", got)
	}

	events, err := c.handler.Watch(ctx, sc)
	if err != nil || events == nil {
		t.Fatalf("start watch: %v", err)
	}
	second := filepath.Join(root, "b-very-long-cover-name.mp4")
	writeFile(t, second, []byte("more bytes"))
	waitForEvent(t, events, second)
	if got := c.buildStatusReport("watching").ErrorCount; got < 2 {
		t.Errorf("after the watch event ErrorCount = %d, want at least 2", got)
	}
}

// writeFile writes data beside path and renames it into place, so a watcher
// sees the file complete.
func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(filepath.Dir(path), ".tmp-write")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

// waitForEvent returns once the watcher has emitted an event for path; the
// handler enriches, and so counts, an event before it emits it.
func waitForEvent(t *testing.T, events <-chan handler.ChangeEvent, path string) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("watch channel closed")
			}
			if ev.Path == path {
				return
			}
		case <-deadline:
			t.Fatalf("no watch event for %s", path)
		}
	}
}
