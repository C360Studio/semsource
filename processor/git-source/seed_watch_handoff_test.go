package gitsource

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os/exec"
	"strings"
	"testing"
	"time"

	githandler "github.com/c360studio/semsource/handler/git"
	"github.com/c360studio/semsource/internal/entitypub"
)

// sentTransport hands every delivered message to the test.
type sentTransport struct{ sent chan []byte }

func (s sentTransport) PublishToStream(ctx context.Context, subject string, data []byte) error {
	return s.PublishToStreamWithMsgID(ctx, subject, data, "")
}

func (s sentTransport) PublishToStreamWithMsgID(ctx context.Context, _ string, data []byte, _ string) error {
	select {
	case s.sent <- bytes.Clone(data):
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

// TestStartPolling_FirstPollComparesAgainstTheSeed: the component hands what
// its seed ingested to the poll loop, so a commit made between the seed and
// startPolling reaches the publisher on the first poll (#549). A component
// that starts the standalone watch takes that commit as its baseline and
// never publishes it.
//
// spec: typed-source-change-events / A git source's watch starts from the commit its seed built from
func TestStartPolling_FirstPollComparesAgainstTheSeed(t *testing.T) {
	repo := commitRepo(t, 2)
	tr := sentTransport{sent: make(chan []byte, 256)}
	pub, err := entitypub.New(tr, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	pub.Start(context.Background())
	// Stop the publisher's drain loop and reconcile worker on every exit
	// path (#560). Cleanups run last-in first-out, so the poll loop that
	// feeds the publisher is joined below before this runs.
	t.Cleanup(func() {
		stopCtx, cancelStop := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelStop()
		if err := pub.Stop(stopCtx); err != nil {
			t.Errorf("stop the publisher: %v", err)
		}
	})
	c := newGitComponent(t, repo)
	c.publisher = pub
	c.logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	c.sourceCfg.watchEnabled = true
	c.handler = githandler.New(githandler.Config{Authority: c.authority, Logger: c.logger, PollInterval: 50 * time.Millisecond})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	seed, err := c.ingestOnce(ctx)
	if err != nil {
		t.Fatalf("ingestOnce: %v", err)
	}

	git := exec.Command("git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false",
		"commit", "-q", "--allow-empty", "-m", "between the seed and the watch")
	git.Dir = repo
	if out, err := git.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	head, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	b := strings.TrimSpace(string(head))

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
	for {
		select {
		case data := <-tr.sent:
			if bytes.Contains(data, []byte(b)) {
				return
			}
		case <-ctx.Done():
			t.Fatalf("commit %s made between the seed and startPolling never reached the publisher", b)
		}
	}
}
