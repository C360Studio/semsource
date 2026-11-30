package astsource

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semengine/natsclient"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/entitypub"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// refusingTransport refuses every publish with a retryable error, as a GRAPH
// stream refusing writes does, and signals the first attempt.
type refusingTransport struct{ entered chan struct{} }

func (r refusingTransport) PublishToStream(ctx context.Context, subject string, data []byte) error {
	return r.PublishToStreamWithMsgID(ctx, subject, data, "")
}

func (r refusingTransport) PublishToStreamWithMsgID(context.Context, string, []byte, string) error {
	select {
	case r.entered <- struct{}{}:
	default:
	}
	return natsclient.ErrNotConnected
}

// spec: entity-publish-integrity / A cancelled producer stops publishing
// spec: entity-publish-integrity / A stop flush leaves the shared stop deadline to later components
func TestStopMidSeedAgainstRefusingGraph(t *testing.T) {
	const capacity = 4
	root := t.TempDir()
	// Far more entities than the buffer holds, so the seed cannot finish:
	// it is blocked in Send, or about to be, when Stop arrives.
	for i := 0; i < 20; i++ {
		src := fmt.Sprintf("export function a%d() {}\nexport function b%d() {}\n", i, i)
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%d.ts", i)), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	auth := entityid.Authority{Org: "acme", Platform: "test"}
	parser, err := semsourceast.DefaultRegistry.CreateParser("typescript", auth, "proj", root)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	transport := refusingTransport{entered: make(chan struct{}, 1)}
	// A send timeout far beyond the test: only cancellation can end a
	// blocked Send. The default retry backoff keeps the refused entity in
	// flight until the flush cutoff.
	pub, err := entitypub.New(transport, logger, entitypub.WithCapacity(capacity), entitypub.WithSendTimeout(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	pub.Start(context.Background())
	pw := &pathWatcher{
		root:         root,
		scopedSystem: "proj",
		owner:        "ast-source",
		config:       WatchPathConfig{Org: "acme", Project: "proj"},
		parsers:      map[string]semsourceast.FileParser{"typescript": parser},
		routes:       map[string]string{".ts": "typescript"},
		excludes:     map[string]bool{},
	}
	c := &Component{
		running:    true,
		authority:  auth,
		logger:     logger,
		bodyStore:  newFakeStore(),
		publisher:  pub,
		distinct:   entitypub.NewDistinctTracker(),
		fileHashes: make(map[string]string),
		watchers:   []*pathWatcher{pw},
	}
	c.seed.Start(context.Background(), logger, func(ctx context.Context) error {
		_, err := c.seedPath(ctx, pw)
		return err
	})
	<-transport.entered // the seed is publishing and GRAPH is refusing
	// A full buffer means the seed's next Send waits for space that cannot
	// come: only cancellation can end it.
	full := time.After(10 * time.Second)
	for pub.Pending() < capacity {
		select {
		case <-full:
			t.Fatalf("the buffer never filled: pending=%d", pub.Pending())
		default:
			runtime.Gosched()
		}
	}

	stopCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cutoff := time.Now().Add(time.Second)
	err = c.Stop(entitypub.WithFlushCutoff(stopCtx, cutoff))

	// A seed blocked in Send for its hour-long timeout would hold Stop to
	// the 20s deadline and skip the publisher entirely.
	if late := time.Since(cutoff); late > 3*time.Second {
		t.Fatalf("Stop returned %s after the flush cutoff", late)
	}
	if c.seed.Running() {
		t.Fatal("the seed was still running after Stop")
	}
	if err == nil || !strings.Contains(err.Error(), "undelivered entities") {
		t.Fatalf("Stop error = %v, want the undelivered entities reported", err)
	}
	if pub.Pending() != 0 || pub.Lost() == 0 {
		t.Fatalf("pending=%d lost=%d, want the buffer settled and its entities counted lost", pub.Pending(), pub.Lost())
	}
	if pub.Dropped() != 0 {
		t.Fatalf("dropped=%d, want the cancelled send not counted as a drop", pub.Dropped())
	}
	if err := pub.Send(context.Background(), &graph.EntityPayload{ID: "acme.test.proj.golang.function.late", IndexingProfileHint: graph.IndexingProfileContent}); err == nil {
		t.Fatal("the publisher still admits entities: Stop did not stop it")
	}
}
