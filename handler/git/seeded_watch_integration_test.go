//go:build integration

package git_test

import (
	"context"
	"testing"
	"time"

	githandler "github.com/c360studio/semsource/handler/git"
)

// TestGitHandler_SeededWatch_CommitBeforeWatchStartIsPublished: a commit made
// after the seed read HEAD and before the watch starts is published by the
// first poll (#549). A watch that takes its baseline when it starts treats
// that commit as already seen and never publishes it, so the wait times out.
//
// spec: typed-source-change-events / A git source's watch starts from the commit its seed built from
func TestGitHandler_SeededWatch_CommitBeforeWatchStartIsPublished(t *testing.T) {
	repo := initTempRepo(t)
	cfg := githandler.DefaultConfig()
	cfg.PollInterval = 50 * time.Millisecond
	cfg.Authority = testAuthority("acme")
	h := githandler.New(cfg)
	src := &srcCfg{typ: "git", path: repo, watch: true}

	_, seed, err := h.IngestSeed(context.Background(), src, cfg.Authority)
	if err != nil {
		t.Fatalf("IngestSeed: %v", err)
	}
	if want := runGit(t, repo, "rev-parse", "HEAD"); seed.Head != want {
		t.Fatalf("seed HEAD = %q, want the checkout's HEAD %q", seed.Head, want)
	}
	if seed.RepoPath != repo {
		t.Fatalf("seed checkout = %q, want %q", seed.RepoPath, repo)
	}

	addCommit(t, repo, "between.go", "landed between the seed and the watch")
	b := runGit(t, repo, "rev-parse", "HEAD")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch, err := h.WatchSeeded(ctx, src, seed)
	if err != nil {
		t.Fatalf("WatchSeeded: %v", err)
	}
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("watch channel closed before any event")
		}
		for _, s := range ev.EntityStates {
			if tr := findPredicate(s.Triples, "source.git.commit-sha"); tr != nil && tr.Object == b {
				return
			}
		}
		t.Fatalf("first event carries no commit state for %s (%d states)", b, len(ev.EntityStates))
	case <-ctx.Done():
		t.Fatalf("no event for commit %s made between the seed and the watch start", b)
	}
}
