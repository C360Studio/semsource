//go:build integration

package git_test

import (
	"context"
	"os"
	"testing"
	"time"

	githandler "github.com/c360studio/semsource/handler/git"
)

// TestGitHandler_SeededWatch_CommitBeforeWatchStartIsPublished: a commit made
// after the seed read HEAD and before the watch starts is published by the
// first poll (#549). A watch that takes its baseline when it starts (after
// its own pull, for a URL source) treats that commit as already seen and
// never publishes it, so the wait times out.
//
// spec: typed-source-change-events / A git source's watch starts from the commit its seed built from
func TestGitHandler_SeededWatch_CommitBeforeWatchStartIsPublished(t *testing.T) {
	for _, tc := range []struct {
		name string
		// source returns the handler config, the source, and the repository
		// commit B is made in.
		source func(t *testing.T) (githandler.Config, *srcCfg, string)
	}{
		{name: "path", source: func(t *testing.T) (githandler.Config, *srcCfg, string) {
			repo := initTempRepo(t)
			cfg := githandler.DefaultConfig()
			cfg.PollInterval = 50 * time.Millisecond
			cfg.Authority = testAuthority("acme")
			return cfg, &srcCfg{typ: "git", path: repo, watch: true}, repo
		}},
		{name: "url", source: func(t *testing.T) (githandler.Config, *srcCfg, string) {
			upstream := initTempRepo(t)
			return remoteWatchConfig(t), &srcCfg{typ: "git", url: upstream, watch: true}, upstream
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, src, commitIn := tc.source(t)
			h := githandler.New(cfg)

			_, seed, err := h.IngestSeed(context.Background(), src, cfg.Authority)
			if err != nil {
				t.Fatalf("IngestSeed: %v", err)
			}
			if want := gitHead(t, commitIn); seed.Head != want {
				t.Fatalf("seed HEAD = %q, want %q", seed.Head, want)
			}
			if want := gitHead(t, seed.RepoPath); seed.Head != want {
				t.Fatalf("seed HEAD = %q, want the seed checkout's HEAD %q", seed.Head, want)
			}

			addCommit(t, commitIn, "between.go", "landed between the seed and the watch")
			b := gitHead(t, commitIn)

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			ch, err := h.WatchSeeded(ctx, src, seed)
			if err != nil {
				t.Fatalf("WatchSeeded: %v", err)
			}
			stopWatch(t, cancel, ch)
			select {
			case ev, ok := <-ch:
				if !ok {
					t.Fatal("watch channel closed before any event")
				}
				if !carriesCommit(ev.EntityStates, map[string]bool{b: true}) {
					t.Fatalf("first event carries no commit state for %s (%d states)", b, len(ev.EntityStates))
				}
			case <-ctx.Done():
				t.Fatalf("no event for commit %s made between the seed and the watch start", b)
			}
		})
	}
}

// TestGitHandler_SeededWatch_RemoteDownAtWatchStartStillPolls: a remote that
// is gone when the seeded watch starts does not stop the watch from starting
// (#549). Each poll is a counted failure with no event, and once the remote
// is back a pushed commit is published. A watch that pulls before starting
// returns an error here, and git-source then runs with no poll loop.
//
// spec: typed-source-change-events / A git source's watch starts from the commit its seed built from
func TestGitHandler_SeededWatch_RemoteDownAtWatchStartStillPolls(t *testing.T) {
	upstream := initTempRepo(t)
	cfg := remoteWatchConfig(t)
	h := githandler.New(cfg)
	src := &srcCfg{typ: "git", url: upstream, watch: true}

	_, seed, err := h.IngestSeed(context.Background(), src, cfg.Authority)
	if err != nil {
		t.Fatalf("IngestSeed: %v", err)
	}
	moved := upstream + "-moved"
	if err := os.Rename(upstream, moved); err != nil {
		t.Fatalf("move upstream away: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ch, err := h.WatchSeeded(ctx, src, seed)
	if err != nil {
		t.Fatalf("WatchSeeded with the remote gone: %v, want a running watch", err)
	}
	stopWatch(t, cancel, ch)
	if ch == nil {
		t.Fatal("WatchSeeded returned no channel")
	}

	check := time.NewTicker(20 * time.Millisecond)
	defer check.Stop()
	for h.WatchErrorCount() < 3 {
		select {
		case ev := <-ch:
			t.Fatalf("watch emitted an event (%d states) while its remote was gone", len(ev.EntityStates))
		case <-check.C:
		case <-ctx.Done():
			t.Fatalf("timed out: WatchErrorCount() = %d, want at least 3 failed polls", h.WatchErrorCount())
		}
	}

	if err := os.Rename(moved, upstream); err != nil {
		t.Fatalf("restore upstream: %v", err)
	}
	addCommit(t, upstream, "after.go", "pushed once the remote is back")
	waitForCommit(ctx, t, ch, gitHead(t, upstream))
}
