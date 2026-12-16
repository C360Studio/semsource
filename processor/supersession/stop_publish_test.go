package supersession

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/entitypub"
)

// idleTransport accepts every publish; the tests below never start the
// publisher's drain, or only need it to settle nothing.
type idleTransport struct{}

func (idleTransport) PublishToStream(context.Context, string, []byte) error { return nil }
func (idleTransport) PublishToStreamWithMsgID(context.Context, string, []byte, string) error {
	return nil
}

// deadlineRequester answers the enumeration with two versions of one symbol
// and ends the request's context as it does, as a caller's deadline that
// expires while the pass publishes.
type deadlineRequester struct {
	end      context.CancelFunc
	entities []gtypes.EntityState
}

func (r deadlineRequester) RequestClassified(context.Context, string, []byte, time.Duration) ([]byte, error) {
	r.end()
	return json.Marshal(gtypes.PrefixQueryResponse{Entities: r.entities, Total: len(r.entities)})
}

func edgeEntity() *graph.EntityPayload {
	return &graph.EntityPayload{ID: "acme.semsource.golang.demo.function.fill", IndexingProfileHint: graph.IndexingProfileControl}
}

// spec: entity-publish-integrity / A cancelled producer stops publishing
func TestTriggeredPassEdgesOutliveTheRequestDeadline(t *testing.T) {
	// Never started and already full: every edge Send waits for space.
	pub, err := entitypub.New(idleTransport{}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		entitypub.WithCapacity(1), entitypub.WithSendTimeout(10*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if err := pub.Send(context.Background(), edgeEntity()); err != nil {
		t.Fatal(err)
	}
	reqCtx, endRequest := context.WithCancel(context.Background())
	defer endRequest()
	c := &Component{
		running:   true,
		config:    DefaultConfig(),
		logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		publisher: pub,
		queryClient: &prefixQuerier{client: deadlineRequester{end: endRequest, entities: []gtypes.EntityState{
			codeEntity("acme.semsource.demo-v1-9-0.golang.function.a-go-F", "demo", "v1.9.0", "a.go", "F", "function", "demo", "code:a", ""),
			codeEntity("acme.semsource.demo-v1-10-0.golang.function.a-go-F", "demo", "v1.10.0", "a.go", "F", "function", "demo", "code:b", ""),
		}}},
	}

	if _, err := c.runPass(reqCtx, context.Background()); err != nil {
		t.Fatal(err)
	}
	// The run context is live, so each edge waits out the send timeout and
	// is a counted drop; under the ended request context it would have been
	// refused with nothing counted.
	if got := pub.Dropped(); got != 2 {
		t.Fatalf("dropped=%d, want both lineage edges counted", got)
	}
}

// spec: entity-publish-integrity / A cancelled producer stops publishing
func TestStopWithHeldGateStillStopsPublisher(t *testing.T) {
	pub, err := entitypub.New(idleTransport{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	pub.Start(context.Background())
	t.Cleanup(func() { _ = pub.Stop(context.Background()) })
	c := &Component{running: true, logger: slog.New(slog.NewTextHandler(io.Discard, nil)), publisher: pub}
	// A projection still in flight holds the gate past the stop deadline.
	release, err := c.runGate.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = c.Stop(ctx)
	if err == nil || !strings.Contains(err.Error(), "join supersession projection") {
		t.Fatalf("Stop error = %v, want the projection join reported", err)
	}
	if err := pub.Send(context.Background(), edgeEntity()); err == nil {
		t.Fatal("publisher still admits entities: Stop did not stop it")
	}
	c.mu.RLock()
	running := c.running
	c.mu.RUnlock()
	if !running {
		t.Fatal("a failed Stop marked the component stopped")
	}
}
