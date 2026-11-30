package objectstoresource

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/handler/objectstore"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/storage/filestore"

	dochandler "github.com/c360studio/semsource/handler/doc"
)

// gateTransport holds the first delivery until released, so the publisher
// cannot drain and the source's later Sends wait for buffer space.
type gateTransport struct {
	entered chan struct{}
	release chan struct{}
	calls   atomic.Int64

	mu  sync.Mutex
	ids []string // entity IDs delivered, in order
}

func (g *gateTransport) PublishToStream(ctx context.Context, subject string, data []byte) error {
	return g.PublishToStreamWithMsgID(ctx, subject, data, "")
}

func (g *gateTransport) PublishToStreamWithMsgID(_ context.Context, _ string, _ []byte, msgID string) error {
	// The publisher's message ID is "<entity id>:<content hash>".
	id, _, _ := strings.Cut(msgID, ":")
	g.mu.Lock()
	g.ids = append(g.ids, id)
	g.mu.Unlock()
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
// stream once the hold was released (by ID), and the pass's error.
func cancelMidIngest(t *testing.T, c *Component, pass func(context.Context) error) (logs string, delivered []string, passErr error) {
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
	return logs, gate.ids, passErr
}

// syntheticStates returns n valid entity states for a watch event.
func syntheticStates(n int) []*handler.EntityState {
	states := make([]*handler.EntityState, n)
	for i := range states {
		states[i] = &handler.EntityState{
			ID:              fmt.Sprintf("acme.test.%s.e%d", "reports.web.doc", i),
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
			f := newReconcileFixture(t)
			for i := 0; i < 6; i++ {
				f.bucket.put(fmt.Sprintf("reports/r%d.md", i), twoSections)
			}
			return f.c, f.c.ingestOnce
		}},
		{name: "watch", setup: func(t *testing.T) (*Component, func(context.Context) error) {
			f := newReconcileFixture(t)
			event := handler.ChangeEvent{Path: "reports/r.md", Operation: handler.OperationCreate, EntityStates: syntheticStates(6)}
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
			if published := c.entitiesPublished.Load(); published == 0 || published != int64(len(delivered)) {
				t.Errorf("published=%d delivered=%d, want equal and non-zero", published, len(delivered))
			}
		})
	}
}

// allEntityIDs is every entity ID the bucket yields, from a handler with no
// history.
func allEntityIDs(t *testing.T, f *reconcileFixture) map[string]bool {
	t.Helper()
	bodies, err := filestore.New(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	fresh := objectstore.New(f.bucket, dochandler.New(dochandler.WithBodyStore(bodies, "objectstore-1")), f.authority)
	all, err := fresh.IngestEntityStates(context.Background(), f.c.sourceCfg)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, ingested := range all.Ingested {
		for _, state := range ingested.States {
			want[state.ID] = true
		}
	}
	return want
}

// reseed runs a seed on the component's existing handler with a live context,
// as a restart of the source does, and returns the entity IDs it delivered.
func reseed(t *testing.T, c *Component) []string {
	t.Helper()
	gate := &gateTransport{entered: make(chan struct{}), release: make(chan struct{})}
	close(gate.release)
	pub, err := entitypub.New(gate, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	pub.Start(context.Background())
	c.publisher = pub
	if err := c.ingestOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := pub.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	return gate.ids
}

// assertAllArrived fails when an entity in want was delivered by neither pass.
func assertAllArrived(t *testing.T, want map[string]bool, first, second []string) {
	t.Helper()
	got := map[string]bool{}
	for _, id := range append(append([]string(nil), first...), second...) {
		got[id] = true
	}
	var missing []string
	for id := range want {
		if !got[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		t.Errorf("%d of %d entities never arrived across both passes (first delivered %d, second %d): %v",
			len(missing), len(want), len(first), len(second), missing)
	}
}

// spec: entity-publish-integrity / A cancelled producer stops publishing
func TestCancelledSeedLeavesUnpublishedObjectsForTheNextPass(t *testing.T) {
	f := newReconcileFixture(t)
	for i := 0; i < 6; i++ {
		f.bucket.put(fmt.Sprintf("reports/r%d.md", i), twoSections)
	}
	want := allEntityIDs(t, f)

	_, first, _ := cancelMidIngest(t, f.c, f.c.ingestOnce)
	if len(first) >= len(want) {
		t.Fatalf("the first pass delivered all %d entities; the cancel came too late to test anything", len(want))
	}
	assertAllArrived(t, want, first, reseed(t, f.c))
}

// spec: entity-publish-integrity / A cancelled producer stops publishing
func TestCancelledWatchBatchLeavesUnprocessedObjectsForTheNextSeed(t *testing.T) {
	f := newReconcileFixture(t)
	for i := 0; i < 4; i++ {
		f.bucket.put(fmt.Sprintf("reports/r%d.md", i), twoSections)
	}
	want := allEntityIDs(t, f)

	// The watch's first poll finds all four objects; the stream holds the
	// first delivery, so the batch is mid-flight when the watch is stopped.
	_, first, _ := cancelMidIngest(t, f.c, func(ctx context.Context) error {
		stop := f.c.startPolling(ctx)
		if stop == nil {
			return errors.New("watch did not start")
		}
		<-ctx.Done()
		stop()
		return f.c.workers.Wait(context.Background())
	})
	if len(first) >= len(want) {
		t.Fatalf("the watch delivered all %d entities; the cancel came too late to test anything", len(want))
	}
	assertAllArrived(t, want, first, reseed(t, f.c))
}
