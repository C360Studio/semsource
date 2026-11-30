package objectstoresource

import (
	"context"
	"errors"
	"log/slog"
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
