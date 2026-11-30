package astsource

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/entitypub"
)

// spec: entity-publish-integrity / A cancelled producer stops publishing
func TestStopWithEndedContextStillStopsPublisher(t *testing.T) {
	pub, err := entitypub.New(stopTransport{}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	pub.Start(context.Background())
	t.Cleanup(func() { _ = pub.Stop(context.Background()) })
	c := &Component{running: true, logger: slog.Default(), publisher: pub}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Stop(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Stop error = %v, want the ended context reported", err)
	}
	// The publisher was stopped anyway: its admission is sealed.
	if err := pub.Send(context.Background(), &graph.EntityPayload{ID: "acme.test.docs.web.doc.late", IndexingProfileHint: graph.IndexingProfileContent}); err == nil {
		t.Fatal("publisher still admits entities after the source's Stop")
	}
	c.mu.RLock()
	running := c.running
	c.mu.RUnlock()
	if !running {
		t.Fatal("a failed Stop marked the source stopped")
	}
}

// spec: entity-publish-integrity / A cancelled producer stops publishing
func TestStopLeavesWatchersToASeedStillRunning(t *testing.T) {
	pub, err := entitypub.New(stopTransport{}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	c := &Component{running: true, logger: slog.Default(), publisher: pub, config: DefaultConfig()}
	entered, release := make(chan struct{}), make(chan struct{})
	c.seed.Start(context.Background(), nil, func(seedCtx context.Context) error {
		close(entered)
		<-seedCtx.Done()
		// The seed writes c.watchers after Stop has given up joining it.
		err := c.initializeWatchers()
		<-release
		return err
	})
	<-entered

	expired, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Stop(expired); err == nil || !strings.Contains(err.Error(), "join seed") {
		t.Fatalf("Stop error = %v, want the unjoined seed reported", err)
	}
	if err := pub.Send(context.Background(), &graph.EntityPayload{ID: "acme.test.docs.web.doc.late", IndexingProfileHint: graph.IndexingProfileContent}); err == nil {
		t.Fatal("publisher still admits entities after an expired Stop")
	}

	close(release)
	// A retry, once the seed can join, finishes the teardown it left.
	if err := c.Stop(context.Background()); err != nil {
		t.Fatalf("retry Stop: %v", err)
	}
	c.mu.RLock()
	running := c.running
	c.mu.RUnlock()
	if running {
		t.Fatal("a successful retry Stop left the source running")
	}
}
