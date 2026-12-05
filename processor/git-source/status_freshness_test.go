package gitsource

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	githandler "github.com/c360studio/semsource/handler/git"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/sourcestatus"
)

// TestBuildStatusReportFreshness drives the sequence a running URL-only git
// source can actually go through: a seed attempt that fails, a seed that
// succeeds, a poll that fails, and a poll that recovers with HEAD unchanged.
// last_error is the seed's error, then absent, then WATCH_FAILED with the
// cause and its time, then absent; head_commit and last_fetch_at come from
// what the seed built and fetched. Expected SHAs are read with git itself.
//
// spec: ingestion-readiness / A git source reports the commit and fetch its graph rests on
func TestBuildStatusReportFreshness(t *testing.T) {
	upstream := commitRepo(t, 2)
	head, err := exec.Command("git", "-C", upstream, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	seedHead := strings.TrimSpace(string(head))

	c := newFreshnessComponent(t, upstream)

	// 1. A failed seed attempt is the seed supervisor's error.
	c.seed.RecordAttempt(errors.New("clone not there yet"))
	r := c.buildStatusReport("ingesting")
	if r.LastError == nil || r.LastError.Code != "SOURCE_UNREACHABLE" || r.LastError.Message != "clone not there yet" {
		t.Fatalf("after a failed seed attempt last_error = %+v, want the seed's SOURCE_UNREACHABLE", r.LastError)
	}
	if r.HeadCommit != "" || r.LastFetchAt != nil {
		t.Fatalf("before any seed head_commit = %q, last_fetch_at = %v, want both absent", r.HeadCommit, r.LastFetchAt)
	}

	// 2. The seed succeeds, as runSeed records it.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	before := time.Now()
	seed, err := c.ingestOnce(ctx)
	if err != nil {
		t.Fatalf("ingestOnce: %v", err)
	}
	c.seed.RecordAttempt(nil)
	r = c.buildStatusReport("watching")
	if r.LastError != nil {
		t.Fatalf("after a successful seed last_error = %+v, want absent", r.LastError)
	}
	if r.HeadCommit != seedHead {
		t.Fatalf("after the seed head_commit = %q, want %q", r.HeadCommit, seedHead)
	}
	if r.LastFetchAt == nil || r.LastFetchAt.Before(before) {
		t.Fatalf("after the seed last_fetch_at = %v, want the seed's clone (not before %v)", r.LastFetchAt, before)
	}
	seededFetch := *r.LastFetchAt

	stop := c.startPolling(ctx, seed)
	if stop == nil {
		t.Fatal("startPolling started no poll loop")
	}
	// Cancel the poll loop, then wait for its consumer and for the watch
	// channel to close, before t.TempDir removes the checkout it fetches
	// into (#569); the go test -timeout deadline bounds a stuck watch.
	t.Cleanup(func() {
		stop()
		if err := c.workers.Wait(context.Background()); err != nil {
			t.Errorf("join the poll loop: %v", err)
		}
	})

	// 3. A poll fails: the remote is gone.
	moved := upstream + "-moved"
	if err := os.Rename(upstream, moved); err != nil {
		t.Fatal(err)
	}
	r = waitReport(ctx, t, c, "a failed poll", func(r sourcestatus.Report) bool { return r.LastError != nil })
	if r.LastError.Code != "WATCH_FAILED" || r.LastError.Message == "" || r.LastError.Timestamp.IsZero() {
		t.Fatalf("after a failed poll last_error = %+v, want WATCH_FAILED with a cause and a timestamp", r.LastError)
	}
	if r.HeadCommit != seedHead || r.LastFetchAt == nil || r.LastFetchAt.Before(seededFetch) {
		t.Fatalf("after a failed poll head_commit = %q, last_fetch_at = %v, want %q and a time not before the seed's",
			r.HeadCommit, r.LastFetchAt, seedHead)
	}

	// 4. The remote is back: the next unchanged poll clears the error.
	if err := os.Rename(moved, upstream); err != nil {
		t.Fatal(err)
	}
	r = waitReport(ctx, t, c, "recovery", func(r sourcestatus.Report) bool { return r.LastError == nil })
	if r.HeadCommit != seedHead {
		t.Errorf("after recovery head_commit = %q, want %q", r.HeadCommit, seedHead)
	}
}

// newFreshnessComponent is a watched URL-only git source over upstream whose
// publisher accepts everything, polling every 50 ms.
func newFreshnessComponent(t *testing.T, upstream string) *Component {
	t.Helper()
	pub, err := entitypub.New(discardTransport{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	pub.Start(context.Background())
	// Registered first, so it runs after the test's own deferred stops: Start
	// detaches from its context, so only Stop ends the publisher's goroutines.
	t.Cleanup(func() { _ = pub.Stop(context.Background()) })
	c := newGitComponent(t, "")
	c.publisher = pub
	c.distinct = entitypub.NewDistinctTracker()
	c.logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	c.sourceCfg = &sourceCfg{repoURL: upstream, watchEnabled: true}
	c.handler = githandler.New(githandler.Config{
		Authority:    c.authority,
		Logger:       c.logger,
		PollInterval: 50 * time.Millisecond,
		WorkspaceDir: t.TempDir(),
	})
	return c
}

// discardTransport accepts every publication.
type discardTransport struct{}

func (discardTransport) PublishToStream(context.Context, string, []byte) error { return nil }

func (discardTransport) PublishToStreamWithMsgID(context.Context, string, []byte, string) error {
	return nil
}

// waitReport rebuilds the status report every 20 ms until cond holds.
func waitReport(ctx context.Context, t *testing.T, c *Component, what string, cond func(sourcestatus.Report) bool) sourcestatus.Report {
	t.Helper()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		if r := c.buildStatusReport("watching"); cond(r) {
			return r
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}
