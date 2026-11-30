package urlsource

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/entitypub"
)

// gateTransport holds the first delivery until released, so the publisher
// cannot drain and the source's later Sends wait for buffer space.
type gateTransport struct {
	entered chan struct{}
	release chan struct{}
	calls   atomic.Int64
}

func (g *gateTransport) PublishToStream(ctx context.Context, subject string, data []byte) error {
	return g.PublishToStreamWithMsgID(ctx, subject, data, "")
}

func (g *gateTransport) PublishToStreamWithMsgID(context.Context, string, []byte, string) error {
	if g.calls.Add(1) == 1 {
		close(g.entered)
		<-g.release
	}
	return nil
}

// cancelMidIngest runs pass against a publisher whose first delivery is held
// and cancels the pass's context once that delivery is in flight. With a
// one-entity buffer and an hour-long send timeout, only cancellation can end
// the pass. It returns what the source logged, how many entities reached the
// stream once the hold was released, and the pass's error.
func cancelMidIngest(t *testing.T, c *Component, pass func(context.Context) error) (logs string, delivered int64, passErr error) {
	t.Helper()
	gate := &gateTransport{entered: make(chan struct{}), release: make(chan struct{})}
	pub, err := entitypub.New(gate, slog.New(slog.NewTextHandler(io.Discard, nil)),
		entitypub.WithCapacity(1), entitypub.WithSendTimeout(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	pub.Start(context.Background())
	var buf bytes.Buffer
	c.publisher = pub
	c.logger = slog.New(slog.NewTextHandler(&buf, nil))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- pass(ctx) }()
	guard := time.After(30 * time.Second)
	select {
	case <-gate.entered: // the pass is publishing; the stream holds its first entity
	case err := <-done:
		t.Fatalf("the pass ended before its first delivery: %v\n%s", err, buf.String())
	case <-guard:
		t.Fatal("the pass never delivered an entity")
	}
	cancel()
	select {
	case passErr = <-done:
	case <-guard:
		t.Fatal("the pass kept running after its context was cancelled")
	}
	logs = buf.String() // the pass has returned: nothing else writes to buf
	close(gate.release)
	if err := pub.Stop(context.Background()); err != nil {
		t.Fatalf("publisher stop: %v", err)
	}
	return logs, gate.calls.Load(), passErr
}

// syntheticStates returns n valid entity states for a watch event.
func syntheticStates(n int) []*handler.EntityState {
	states := make([]*handler.EntityState, n)
	for i := range states {
		states[i] = &handler.EntityState{
			ID:              fmt.Sprintf("acme.test.%s.e%d", "site.web.page", i),
			UpdatedAt:       time.Now(),
			IndexingProfile: graph.IndexingProfileContent,
		}
	}
	return states
}

// spec: entity-publish-integrity / A cancelled producer stops publishing
func TestCancelledPassStopsPublishing(t *testing.T) {
	cases := []struct {
		name string
		// setup returns the component and the pass to run. seed reports
		// whether the pass returns the cancellation (a seed does; a watch
		// event handler has no error to return).
		setup func(t *testing.T) (*Component, func(context.Context) error)
		seed  bool
	}{
		{name: "seed", seed: true, setup: func(t *testing.T) (*Component, func(context.Context) error) {
			f := newURLFixture(t)
			// Several URLs, so the pass has more to do after the cancel.
			f.c.config.URLs = []string{f.srv.URL, f.srv.URL + "/b", f.srv.URL + "/c", f.srv.URL + "/d", f.srv.URL + "/e"}
			return f.c, f.c.ingestAll
		}},
		{name: "watch", setup: func(t *testing.T) (*Component, func(context.Context) error) {
			f := newURLFixture(t)
			event := handler.ChangeEvent{Path: f.srv.URL, Operation: handler.OperationModify, EntityStates: syntheticStates(6)}
			return f.c, func(ctx context.Context) error { f.c.handleChangeEvent(ctx, event); return nil }
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, pass := tc.setup(t)
			logs, delivered, passErr := cancelMidIngest(t, c, pass)

			if tc.seed && !errors.Is(passErr, context.Canceled) {
				t.Errorf("pass error = %v, want the cancellation returned", passErr)
			}
			if n := c.ingestErrors.Load(); n != 0 {
				t.Errorf("ingest_errors = %d after a cancelled pass, want 0", n)
			}
			if strings.Contains(logs, "Failed to publish") {
				t.Errorf("a cancelled pass logged per-entity publish failures:\n%s", logs)
			}
			// Everything the source counted published reached the stream;
			// nothing was admitted after the cancellation.
			if published := c.entitiesPublished.Load(); published == 0 || published != delivered {
				t.Errorf("published=%d delivered=%d, want equal and non-zero", published, delivered)
			}
		})
	}
}
