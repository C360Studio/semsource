package audiosource

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	audiohandler "github.com/c360studio/semsource/handler/audio"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/rootlifecycle"
)

// Under the widest authority Validate accepts and an 80-byte system, a file
// whose name is too long to encode is published under its hashed ID by the
// seed and by a watch event, and the status report counts no error (#516).
//
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestAudioSourceLongNameUnderTheWidestAuthorityIsHashedNotRefused(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// 83 bytes of org+platform and an 80-byte system leave 78 bytes for the
	// instance: the encoded name needs 106 and the hashed form 66.
	authority := entityid.Authority{Org: strings.Repeat("o", entityid.MaxOrgLen), Platform: strings.Repeat("p", entityid.MaxAuthorityPairLen-entityid.MaxOrgLen)}
	root := filepath.Join(t.TempDir(), strings.Repeat("s", 80))
	writeFile(t, filepath.Join(root, strings.Repeat("a", 100)+".mp3"), []byte("bytes"))

	stream := &recordingStream{}
	pub, err := entitypub.New(stream, logger)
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
		handler:   audiohandler.New(audiohandler.WithAuthority(authority), audiohandler.WithLogger(logger)),
		sourceCfg: sc,
	}
	c.lifecycle = rootlifecycle.New(rootlifecycle.Config{
		Instance: "audio-source", Org: authority.Org, Paths: sc.paths, Watching: true,
		System: entityid.SystemSlug, Publish: (&triggerRecorder{}).publish, Logger: logger, Workers: &c.workers,
	})

	if err := c.ingestOnce(ctx); err != nil {
		t.Fatalf("ingestOnce: %v", err)
	}
	waitSettled(ctx, t, pub)
	assertOneHashedSubject(t, stream, "seed")
	if got := c.buildStatusReport("watching").ErrorCount; got != 0 {
		t.Errorf("after the seed ErrorCount = %d, want 0", got)
	}

	events, err := c.handler.Watch(ctx, sc)
	if err != nil || events == nil {
		t.Fatalf("start watch: %v", err)
	}
	stream.reset()
	second := filepath.Join(root, strings.Repeat("b", 100)+".mp3")
	writeFile(t, second, []byte("more bytes"))
	c.handleChangeEvent(ctx, waitForEvent(t, events, second))
	waitSettled(ctx, t, pub)
	assertOneHashedSubject(t, stream, "watch event")
	if got := c.buildStatusReport("watching").ErrorCount; got != 0 {
		t.Errorf("after the watch event ErrorCount = %d, want 0", got)
	}
	// The create's staleness pass runs on a worker; join it before the
	// temp dir is removed.
	joinCtx, joinCancel := context.WithTimeout(ctx, 10*time.Second)
	defer joinCancel()
	if err := c.workers.Wait(joinCtx); err != nil {
		t.Fatalf("join workers: %v", err)
	}
}

// assertOneHashedSubject checks that what was published since the last reset
// is one audio under its hashed ID, within the 256-byte limit.
func assertOneHashedSubject(t *testing.T, stream *recordingStream, when string) {
	t.Helper()
	stream.mu.Lock()
	msgs := append([][]byte(nil), stream.msgs...)
	stream.mu.Unlock()
	subjects := map[string]bool{}
	for _, m := range msgs {
		var v any
		if err := json.Unmarshal(m, &v); err != nil {
			t.Fatalf("decode published message: %v", err)
		}
		walkTriples(v, func(subject, _ string, _ any) { subjects[subject] = true })
	}
	if len(subjects) != 1 {
		t.Fatalf("%s published subjects %v, want one audio", when, subjects)
	}
	for id := range subjects {
		if len(id) > 256 || !strings.Contains(id, ".media.audio.0h") {
			t.Errorf("%s published %q (len %d), want the hashed form within 256 bytes", when, id, len(id))
		}
	}
}

func waitSettled(ctx context.Context, t *testing.T, pub *entitypub.Publisher) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pub.WaitSettled(ctx); err != nil {
		t.Fatalf("publisher did not settle: %v", err)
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

// waitForEvent returns the first watch event for path that carries entity
// states; the handler enriches an event before it emits it.
func waitForEvent(t *testing.T, events <-chan handler.ChangeEvent, path string) handler.ChangeEvent {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("watch channel closed")
			}
			if ev.Path == path && len(ev.EntityStates) > 0 {
				return ev
			}
		case <-deadline:
			t.Fatalf("no watch event with entity states for %s", path)
		}
	}
}
