//go:build integration

package gitsource

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/c360studio/semsource/entityid"
	githandler "github.com/c360studio/semsource/handler/git"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/natstest"
	"github.com/c360studio/semsource/internal/sourcestatus"
)

// TestSeed_RetriesASubdirectoryAndStaysUnready: a git source registered at
// a plain subdirectory of a repository keeps its supervised seed retry
// (a clone can land after start), but no attempt reads the enclosing
// repository; each refusal shows on last_error with both paths and the
// source stays unready until the directory becomes a repository of its own.
//
// spec: source-lifecycle / A git path source reads only the repository rooted at its registered directory
func TestSeed_RetriesASubdirectoryAndStaysUnready(t *testing.T) {
	top := commitRepo(t, 1)
	sub := filepath.Join(top, "notes")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	physicalTop, err := filepath.EvalSymlinks(top)
	if err != nil {
		t.Fatal(err)
	}

	srv := natstest.New(t)
	reports := make(chan sourcestatus.Report, 32)
	sub2, err := srv.Client.Subscribe(t.Context(), "semsource.internal.status", func(_ context.Context, msg *nats.Msg) {
		var r sourcestatus.Report
		// Only the ready report is forwarded: the periodic ones would fill
		// the buffer while the test waits on the refused attempt.
		if json.Unmarshal(msg.Data, &r) == nil && r.Phase == "watching" {
			select {
			case reports <- r:
			default:
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub2.Unsubscribe() }()

	pub, err := entitypub.New(stopTransport{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	attempts := make(chan struct{}, 64)
	logger := slog.New(&attemptSink{ch: attempts})
	authority := entityid.Authority{Org: "acme", Platform: "test"}
	c := &Component{
		authority:  authority,
		distinct:   entitypub.NewDistinctTracker(),
		publisher:  pub,
		natsClient: srv.Client,
		logger:     logger,
		handler:    githandler.New(githandler.Config{Authority: authority, Logger: logger}),
		sourceCfg:  &sourceCfg{path: sub},
	}
	c.config.RepoPath = sub
	c.config.InstanceName = "git-notes"

	if err := c.Start(ctx); err != nil {
		t.Fatalf("Start = %v; a subdirectory must not fail the start", err)
	}
	defer func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer stopCancel()
		_ = c.Stop(stopCtx)
	}()

	select {
	case <-attempts:
	case <-time.After(20 * time.Second):
		t.Fatal("timed out waiting for the first seed attempt to be refused")
	}
	le := c.seed.LastError()
	if le == nil {
		t.Fatal("last_error is empty after a refused attempt")
	}
	for _, want := range []string{sub, physicalTop} {
		if !strings.Contains(le.Message, want) {
			t.Errorf("last_error %q does not name %q", le.Message, want)
		}
	}
	if got := c.currentPhase(); got == "watching" {
		t.Errorf("phase = %q after a refused attempt, want not ready", got)
	}
	if got := c.entitiesPublished.Load(); got != 0 {
		t.Errorf("%d entities published from the enclosing repository, want 0", got)
	}

	// The directory becomes a repository of its own: a later attempt ingests.
	// The tree needs a file: readiness reads an empty checkout as a clone
	// still in progress (workspace.IsRepoReady).
	if err := os.WriteFile(filepath.Join(sub, "README.md"), []byte("notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	commitIn(t, sub, "init", "-q", "-b", "main")
	commitIn(t, sub, "add", "README.md")
	commitIn(t, sub, "commit", "-q", "-m", "notes history")
	deadline := time.After(60 * time.Second)
	for {
		select {
		case r := <-reports:
			if r.Phase != "watching" {
				continue
			}
			if got := c.entitiesPublished.Load(); got == 0 {
				t.Error("source became ready without publishing its own commit")
			}
			if le := c.seed.LastError(); le != nil {
				t.Errorf("last_error %q still set after the seed succeeded", le.Message)
			}
			return
		case <-deadline:
			t.Fatal("timed out waiting for the seed to succeed once the directory became a repository")
		}
	}
}

func commitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// attemptSink signals each refused seed attempt the source logs.
type attemptSink struct{ ch chan<- struct{} }

func (s *attemptSink) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelWarn }

func (s *attemptSink) Handle(_ context.Context, rec slog.Record) error {
	if strings.Contains(rec.Message, "initial ingest attempt failed") {
		select {
		case s.ch <- struct{}{}:
		default:
		}
	}
	return nil
}

func (s *attemptSink) WithAttrs([]slog.Attr) slog.Handler { return s }

func (s *attemptSink) WithGroup(string) slog.Handler { return s }
