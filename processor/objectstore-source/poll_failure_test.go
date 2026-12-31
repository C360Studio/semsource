package objectstoresource

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
	dochandler "github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/handler/objectstore"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/statustest"
	"github.com/c360studio/semsource/storage/s3store"
)

// gatedStore holds each listing until the test answers it. A listing starts
// only after the poll before it was handled in full, so once awaitListing
// returns, everything the earlier polls record is in place.
type gatedStore struct {
	emptyStore
	listing chan struct{}
	answer  chan error
}

func (s *gatedStore) Objects(ctx context.Context, _ string) ([]s3store.ObjectInfo, error) {
	select {
	case s.listing <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case err := <-s.answer:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *gatedStore) awaitListing(t *testing.T) {
	t.Helper()
	select {
	case <-s.listing:
	case <-time.After(10 * time.Second):
		t.Fatal("no poll listed the bucket")
	}
}

// startGatedPolling starts the component's real poll loop over a gatedStore
// and returns with the first listing held.
func startGatedPolling(t *testing.T) (*Component, *gatedStore, *bytes.Buffer, func()) {
	t.Helper()
	store := &gatedStore{listing: make(chan struct{}), answer: make(chan error)}
	logs := &bytes.Buffer{}
	pub, _ := statustest.LossyPublisher(t, 1)
	c := &Component{
		logger:    slog.New(slog.NewTextHandler(logs, nil)),
		publisher: pub,
		distinct:  entitypub.NewDistinctTracker(),
		handler: objectstore.New(store, dochandler.New(), entityid.Authority{Org: "acme", Platform: "test"},
			objectstore.WithPollInterval(time.Millisecond)),
		system:    "artifacts",
		sourceCfg: &sourceCfg{url: objectstore.SourceURL("artifacts", "reports/"), watchEnabled: true},
	}
	c.config.Bucket = "artifacts"
	cancel := c.startPolling(context.Background())
	if cancel == nil {
		t.Fatal("polling did not start")
	}
	stop := func() {
		cancel()
		ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		if err := c.workers.Wait(ctx); err != nil {
			t.Errorf("join poll workers: %v", err)
		}
	}
	t.Cleanup(stop)
	store.awaitListing(t)
	return c, store, logs, stop
}

// TestPollFailure_IsReportedUntilAPollSucceeds: credentials that expire while
// the source is watching reach the operator through one WARN, error_count and
// last_error, and the next good poll takes the source out of that state
// (#462). Status health reads any error_count above zero as degraded, so the
// count has to come back down.
//
// spec: openspec/specs/entity-publish-integrity/spec.md#Requirement: Source status reflects delivery truth
// spec: openspec/specs/runtime-telemetry/spec.md#Requirement: Log severity is chosen by consequence, not by volume
func TestPollFailure_IsReportedUntilAPollSucceeds(t *testing.T) {
	c, store, logs, _ := startGatedPolling(t)
	base := c.buildStatusReport("watching").ErrorCount

	for want := int64(1); want <= 3; want++ {
		store.answer <- errors.New("ExpiredToken: the provided token has expired")
		store.awaitListing(t)

		r := c.buildStatusReport("watching")
		if got := r.ErrorCount - base; got != want {
			t.Errorf("after %d failed polls error_count rose by %d", want, got)
		}
		if got := int64(c.Health().ErrorCount) - base; got != want {
			t.Errorf("after %d failed polls Health().ErrorCount rose by %d", want, got)
		}
		if r.LastError == nil || r.LastError.Code != "WATCH_FAILED" ||
			!strings.Contains(r.LastError.Message, "ExpiredToken") || r.LastError.Timestamp.IsZero() {
			t.Errorf("after %d failed polls last_error = %+v, want WATCH_FAILED naming the cause", want, r.LastError)
		}
	}
	if n := strings.Count(logs.String(), "level=WARN"); n != 1 {
		t.Errorf("three failed polls logged %d WARN lines, want 1:\n%s", n, logs)
	}

	for range 2 {
		store.answer <- nil
		store.awaitListing(t)
	}
	r := c.buildStatusReport("watching")
	if r.ErrorCount != base || r.LastError != nil {
		t.Errorf("after recovery error_count = %d, last_error = %+v; want %d and none", r.ErrorCount, r.LastError, base)
	}
	if n := strings.Count(logs.String(), "poll recovered"); n != 1 {
		t.Errorf("recovery logged %d lines, want 1:\n%s", n, logs)
	}

	// A second outage is a new transition, not one already reported.
	store.answer <- errors.New("NoSuchBucket")
	store.awaitListing(t)
	if n := strings.Count(logs.String(), "level=WARN"); n != 2 {
		t.Errorf("a second outage left %d WARN lines, want 2:\n%s", n, logs)
	}
}

// TestPollFailure_StopIsNotAFailure: stopping the source cancels the listing in
// flight, which is no fault of the bucket's.
//
// spec: openspec/specs/runtime-telemetry/spec.md#Requirement: Log severity is chosen by consequence, not by volume
func TestPollFailure_StopIsNotAFailure(t *testing.T) {
	c, _, logs, stop := startGatedPolling(t)
	base := c.buildStatusReport("watching").ErrorCount

	stop()

	if r := c.buildStatusReport("watching"); r.ErrorCount != base || r.LastError != nil {
		t.Errorf("stopping counted a failure: error_count = %d (was %d), last_error = %+v", r.ErrorCount, base, r.LastError)
	}
	if strings.Contains(logs.String(), "level=WARN") {
		t.Errorf("stopping logged a WARN:\n%s", logs)
	}
}
