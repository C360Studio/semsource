//go:build integration

package git_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	githandler "github.com/c360studio/semsource/handler/git"
	"github.com/c360studio/semsource/workspace"
)

// branchWatchConfig is a handler config for one branch of a remote
// multi-branch source whose parent clone lives under workspaceDir.
func branchWatchConfig(t *testing.T, workspaceDir string, logger *slog.Logger) githandler.Config {
	t.Helper()
	cfg := githandler.DefaultConfig()
	cfg.PollInterval = 50 * time.Millisecond
	cfg.Authority = testAuthority("acme")
	cfg.WorkspaceDir = workspaceDir
	cfg.BranchSlug = "branch"
	cfg.Logger = logger
	return cfg
}

// TestGitHandler_Watch_RemoteBranchFollowsItsBranch: a remote multi-branch
// source's branch whose checkout is not the directory its parent clone
// updates fetches and fast-forwards its own branch each poll, so a commit
// pushed after the watch started reaches a change event and last_fetch_at
// (Freshness.FetchedAt) is set. Three layouts: a linked worktree of the
// parent's checkout; an operator's own clone given as the source's path while
// the parent clone exists elsewhere; and the same before the parent is
// cloned. In the linked worktree, a remote that then rewinds is a failed poll
// with one Warn, and HEAD stays.
//
// spec: source-discovery / A remote multi-branch source's branches follow their remote
// spec: typed-source-change-events / A remote git source follows its remote on every poll
// spec: ingestion-readiness / A git source reports the commit and fetch its graph rests on
func TestGitHandler_Watch_RemoteBranchFollowsItsBranch(t *testing.T) {
	for _, layout := range []string{"linked worktree", "own clone, parent cloned", "own clone, parent not cloned"} {
		t.Run(layout, func(t *testing.T) {
			upstream := initTempRepo(t)
			ctx := context.Background()
			wsDir := t.TempDir()
			branch := gitOut(t, upstream, "symbolic-ref", "--short", "HEAD")
			var path string
			switch layout {
			case "linked worktree":
				branch = "feature/b"
				gitOut(t, upstream, "branch", branch)
				checkout, err := workspace.EnsureRepo(ctx, upstream, "", wsDir)
				if err != nil {
					t.Fatal(err)
				}
				if err := workspace.EnsureRemoteBranch(ctx, checkout, branch, workspace.Options{}); err != nil {
					t.Fatal(err)
				}
				if path, err = workspace.EnsureWorktree(ctx, checkout, branch, filepath.Join(t.TempDir(), "wt")); err != nil {
					t.Fatal(err)
				}
			default:
				if layout == "own clone, parent cloned" {
					if _, err := workspace.EnsureRepo(ctx, upstream, "", wsDir); err != nil {
						t.Fatal(err)
					}
				}
				path = filepath.Join(t.TempDir(), "widgets")
				if out, err := exec.Command("git", "clone", "-q", upstream, path).CombinedOutput(); err != nil {
					t.Fatalf("git clone: %v\n%s", err, out)
				}
			}
			base := gitOut(t, path, "rev-parse", "HEAD")

			rec := newLevelRecorder()
			h := githandler.New(branchWatchConfig(t, wsDir, slog.New(rec)))
			wctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			ch, err := h.Watch(wctx, &srcCfg{typ: "git", path: path, url: upstream, branch: branch, watch: true})
			if err != nil {
				t.Fatalf("Watch() error = %v", err)
			}
			stopWatch(t, cancel, ch)

			pushed := commitOnto(t, upstream, branch, base, "pushed after the watch started")
			waitForCommit(wctx, t, ch, pushed)
			if got := gitOut(t, path, "rev-parse", "HEAD"); got != pushed {
				t.Errorf("checkout HEAD = %s, want the pushed commit %s", got, pushed)
			}
			if h.Freshness().FetchedAt.IsZero() {
				t.Error("FetchedAt is zero after a successful fetching poll; want last_fetch_at reported")
			}
			if n := h.WatchErrorCount(); n != 0 {
				t.Errorf("WatchErrorCount() = %d after clean polls, want 0", n)
			}
			if layout != "linked worktree" {
				return
			}

			gitOut(t, upstream, "update-ref", "refs/heads/"+branch, base)
			check := time.NewTicker(20 * time.Millisecond)
			defer check.Stop()
			for h.WatchErrorCount() < 3 {
				select {
				case ev := <-ch:
					t.Fatalf("watch emitted an event (%d states) after the remote rewound", len(ev.EntityStates))
				case <-check.C:
				case <-wctx.Done():
					t.Fatalf("timed out: WatchErrorCount() = %d, want at least 3", h.WatchErrorCount())
				}
			}
			if warns, errs := rec.messages(slog.LevelWarn), rec.warnErrors(); len(warns) != 1 || !strings.Contains(errs[0], "rewound or diverged") {
				t.Errorf("Warn records = %q (errors %q), want one naming the rewind", warns, errs)
			}
			if got := gitOut(t, path, "rev-parse", "HEAD"); got != pushed {
				t.Errorf("checkout HEAD = %s after the rewind, want it kept at %s", got, pushed)
			}
		})
	}
}

// TestGitHandler_Watch_RemoteBranchOnClonesCheckoutDoesNotFetch: a branch
// whose checkout is the directory its parent clone updates leaves the
// fetching to the clone, also when the workspace is given through a symlink
// or a relative path. The checkout's origin points at a directory that does
// not exist, so a poll that fetched would fail and count an error; the
// clone's pull is stood in for by a local commit, which must reach a change
// event with no error and no last_fetch_at.
//
// spec: source-discovery / A remote multi-branch source's branches follow their remote
// spec: ingestion-readiness / A git source reports the commit and fetch its graph rests on
func TestGitHandler_Watch_RemoteBranchOnClonesCheckoutDoesNotFetch(t *testing.T) {
	for _, alias := range []string{"symlinked workspace", "relative workspace"} {
		t.Run(alias, func(t *testing.T) {
			upstream := initTempRepo(t)
			wsDir := t.TempDir()
			checkout, err := workspace.EnsureRepo(context.Background(), upstream, "", wsDir)
			if err != nil {
				t.Fatal(err)
			}
			gitOut(t, checkout, "remote", "set-url", "origin", upstream+"-missing")
			gitOut(t, checkout, "config", "user.email", "test@example.com")
			gitOut(t, checkout, "config", "user.name", "Test User")
			branch := gitOut(t, checkout, "symbolic-ref", "--short", "HEAD")

			given := filepath.Join(t.TempDir(), "ws-link")
			if alias == "symlinked workspace" {
				if err := os.Symlink(wsDir, given); err != nil {
					t.Fatal(err)
				}
			} else {
				cwd, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				if given, err = filepath.Rel(cwd, wsDir); err != nil {
					t.Fatal(err)
				}
			}

			h := githandler.New(branchWatchConfig(t, given, nil))
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			ch, err := h.Watch(ctx, &srcCfg{typ: "git", path: checkout, url: upstream, branch: branch, watch: true})
			if err != nil {
				t.Fatalf("Watch() error = %v", err)
			}
			stopWatch(t, cancel, ch)

			// The baseline HEAD is read asynchronously: commit until an event
			// carries one of these commits.
			made := map[string]bool{}
			commit := time.NewTicker(200 * time.Millisecond)
			defer commit.Stop()
			for n := 0; ; n++ {
				select {
				case ev, ok := <-ch:
					if !ok {
						t.Fatal("watch channel closed before the clone's commit arrived")
					}
					if !carriesCommit(ev.EntityStates, made) {
						t.Fatalf("watch event carries none of the commits %v", made)
					}
					if got := h.WatchErrorCount(); got != 0 {
						t.Errorf("WatchErrorCount() = %d, want 0: the branch fetched into the clone's checkout", got)
					}
					if !h.Freshness().FetchedAt.IsZero() {
						t.Error("FetchedAt set; want no last_fetch_at for a branch on the clone's checkout")
					}
					return
				case <-commit.C:
					if got := h.WatchErrorCount(); got != 0 {
						t.Fatalf("WatchErrorCount() = %d before any event: the branch fetched into the clone's checkout", got)
					}
					addCommit(t, checkout, fmt.Sprintf("clone-%d.go", n), "moved by the clone")
					made[gitHead(t, checkout)] = true
				case <-ctx.Done():
					t.Fatalf("timed out (WatchErrorCount() = %d)", h.WatchErrorCount())
				}
			}
		})
	}
}

// TestGitHandler_Watch_RemoteBranchUnreadableWorkspaceIsAFailedPoll: when
// whether the checkout is the clone's cannot be told (the workspace cannot
// be read), the poll fails and is counted instead of fetching on a guess.
//
// spec: source-discovery / A remote multi-branch source's branches follow their remote
func TestGitHandler_Watch_RemoteBranchUnreadableWorkspaceIsAFailedPoll(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode-0 directory")
	}
	upstream := initTempRepo(t)
	path := filepath.Join(t.TempDir(), "widgets")
	if out, err := exec.Command("git", "clone", "-q", upstream, path).CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v\n%s", err, out)
	}
	wsDir := t.TempDir()
	if err := os.Chmod(wsDir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(wsDir, 0o755) })
	branch := gitOut(t, path, "symbolic-ref", "--short", "HEAD")
	before := gitOut(t, path, "rev-parse", "HEAD")
	commitOnto(t, upstream, branch, before, "would be fetched")

	h := githandler.New(branchWatchConfig(t, wsDir, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ch, err := h.Watch(ctx, &srcCfg{typ: "git", path: path, url: upstream, branch: branch, watch: true})
	if err != nil {
		t.Fatalf("Watch() error = %v", err)
	}
	stopWatch(t, cancel, ch)

	check := time.NewTicker(20 * time.Millisecond)
	defer check.Stop()
	for h.WatchErrorCount() < 2 {
		select {
		case ev := <-ch:
			t.Fatalf("watch emitted an event (%d states) although it could not tell its checkout", len(ev.EntityStates))
		case <-check.C:
		case <-ctx.Done():
			t.Fatalf("timed out: WatchErrorCount() = %d, want at least 2", h.WatchErrorCount())
		}
	}
	if got := gitOut(t, path, "rev-parse", "HEAD"); got != before {
		t.Errorf("checkout moved to %s; want nothing fetched or merged", got)
	}
}

// TestGitHandler_Watch_RemoteBranchSwitchedCheckoutIsAFailedPoll: when an
// operator switches a following branch's checkout to another branch between
// ticks, the poll fails and is counted, nothing is merged into the other
// branch, and no event publishes the other branch under this branch's IDs.
//
// spec: source-discovery / A remote multi-branch source's branches follow their remote
func TestGitHandler_Watch_RemoteBranchSwitchedCheckoutIsAFailedPoll(t *testing.T) {
	upstream := initTempRepo(t)
	path := filepath.Join(t.TempDir(), "widgets")
	if out, err := exec.Command("git", "clone", "-q", upstream, path).CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v\n%s", err, out)
	}
	branch := gitOut(t, path, "symbolic-ref", "--short", "HEAD")
	base := gitOut(t, path, "rev-parse", "HEAD")
	gitOut(t, path, "checkout", "-q", "-b", "scratch")
	commitOnto(t, upstream, branch, base, "pushed while switched away")

	h := githandler.New(branchWatchConfig(t, t.TempDir(), nil))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ch, err := h.Watch(ctx, &srcCfg{typ: "git", path: path, url: upstream, branch: branch, watch: true})
	if err != nil {
		t.Fatalf("Watch() error = %v", err)
	}
	stopWatch(t, cancel, ch)

	check := time.NewTicker(20 * time.Millisecond)
	defer check.Stop()
	for h.WatchErrorCount() < 2 {
		select {
		case ev := <-ch:
			t.Fatalf("watch emitted an event (%d states) while its checkout was on another branch", len(ev.EntityStates))
		case <-check.C:
		case <-ctx.Done():
			t.Fatalf("timed out: WatchErrorCount() = %d, want at least 2", h.WatchErrorCount())
		}
	}
	if got := gitOut(t, path, "rev-parse", "HEAD"); got != base {
		t.Errorf("scratch moved to %s; want nothing merged into it", got)
	}
	if got := gitOut(t, path, "rev-parse", "refs/heads/"+branch); got != base {
		t.Errorf("%s moved to %s while switched away; want %s", branch, got, base)
	}
}

// TestGitHandler_Watch_RemoteBranchBesideSameNameTagFollows: an operator's
// own clone on maintenance branch v1, which also has a release tag v1, is
// followed like any branch: a commit pushed to v1 after the watch started
// reaches a change event and the clone's HEAD.
//
// spec: source-discovery / A remote multi-branch source's branches follow their remote
func TestGitHandler_Watch_RemoteBranchBesideSameNameTagFollows(t *testing.T) {
	upstream := initTempRepo(t)
	gitOut(t, upstream, "branch", "v1")
	gitOut(t, upstream, "tag", "v1", "refs/heads/v1")
	path := filepath.Join(t.TempDir(), "widgets")
	if out, err := exec.Command("git", "clone", "-q", "--branch", "v1", upstream, path).CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v\n%s", err, out)
	}
	if got := gitOut(t, path, "rev-parse", "--abbrev-ref", "HEAD"); got != "heads/v1" {
		t.Fatalf("fixture: abbreviated HEAD = %q; want heads/v1", got)
	}
	base := gitOut(t, path, "rev-parse", "HEAD")

	h := githandler.New(branchWatchConfig(t, t.TempDir(), nil))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ch, err := h.Watch(ctx, &srcCfg{typ: "git", path: path, url: upstream, branch: "v1", watch: true})
	if err != nil {
		t.Fatalf("Watch() error = %v", err)
	}
	stopWatch(t, cancel, ch)

	pushed := commitOnto(t, upstream, "v1", base, "v1 fix")
	waitForCommit(ctx, t, ch, pushed)
	if got := gitOut(t, path, "rev-parse", "HEAD"); got != pushed {
		t.Errorf("clone HEAD = %s; want the pushed commit %s", got, pushed)
	}
	if n := h.WatchErrorCount(); n != 0 {
		t.Errorf("WatchErrorCount() = %d; want 0 for a branch beside a same-name tag", n)
	}
}
