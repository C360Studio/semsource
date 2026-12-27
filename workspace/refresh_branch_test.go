package workspace_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/internal/testutil"
	"github.com/c360studio/semsource/workspace"
)

// TestRefreshBranch: in a depth-1 clone, a feature branch's linked worktree
// and the primary checkout's mapped main each reach their new remote tip,
// and no remote-tracking ref moves (a plain explicit fetch would move
// origin/main through the clone's mapping). A remote that rewound, one that
// diverged, and a checkout an operator switched to another branch are
// errors that leave HEAD and every branch where they were; a branch name
// beginning with a hyphen is refused.
//
// spec: source-discovery / A remote multi-branch source's branches follow their remote
// spec: typed-source-change-events / A remote git source follows its remote on every poll
func TestRefreshBranch(t *testing.T) {
	url, upstream := remoteWithBranches(t, "feature/b")
	ctx := context.Background()
	checkout, err := workspace.EnsureRepo(ctx, url, "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := workspace.EnsureRemoteBranch(ctx, checkout, "feature/b", workspace.Options{}); err != nil {
		t.Fatal(err)
	}
	wt, err := workspace.EnsureWorktree(ctx, checkout, "feature/b", filepath.Join(t.TempDir(), "wt"))
	if err != nil {
		t.Fatal(err)
	}

	featureTip := commitOn(t, upstream, "feature/b")
	mainTip := commitOn(t, upstream, "main")
	tracking := testutil.Git(t, checkout, "for-each-ref", "refs/remotes")
	if err := workspace.RefreshBranch(ctx, wt, "feature/b", workspace.Options{}); err != nil {
		t.Fatalf("refresh feature/b: %v", err)
	}
	if err := workspace.RefreshBranch(ctx, checkout, "main", workspace.Options{}); err != nil {
		t.Fatalf("refresh main: %v", err)
	}
	if got := testutil.Git(t, wt, "rev-parse", "HEAD"); got != featureTip {
		t.Errorf("feature/b at %s; want remote tip %s", got, featureTip)
	}
	if got := testutil.Git(t, checkout, "rev-parse", "HEAD"); got != mainTip {
		t.Errorf("main at %s; want remote tip %s", got, mainTip)
	}
	if got := testutil.Git(t, checkout, "for-each-ref", "refs/remotes"); got != tracking {
		t.Errorf("remote-tracking refs moved:\n%s\nwant unchanged:\n%s", got, tracking)
	}

	// The remote rewinds feature/b to the commit before the tip.
	testutil.Git(t, upstream, "branch", "-f", "feature/b", featureTip+"~1")
	assertRefreshFails(t, wt, "feature/b", featureTip, "rewound or diverged")

	// The remote diverges: a sibling of the worktree's commit.
	testutil.Git(t, upstream, "checkout", "-q", "feature/b")
	testutil.Git(t, upstream, "commit", "-q", "--allow-empty", "-m", "sibling")
	testutil.Git(t, upstream, "checkout", "-q", "main")
	assertRefreshFails(t, wt, "feature/b", featureTip, "merge --ff-only")

	// The operator switched the worktree to another branch between ticks:
	// that branch is not fast-forwarded to feature/b's tip.
	testutil.Git(t, upstream, "branch", "-f", "feature/b", featureTip)
	commitOn(t, upstream, "feature/b")
	testutil.Git(t, wt, "checkout", "-q", "-b", "scratch")
	assertRefreshFails(t, wt, "feature/b", featureTip, `is on "scratch"`)
	if got := testutil.Git(t, checkout, "rev-parse", "refs/heads/feature/b"); got != featureTip {
		t.Errorf("feature/b moved to %s while switched away; want %s", got, featureTip)
	}

	if err := workspace.RefreshBranch(ctx, wt, "-x", workspace.Options{}); err == nil {
		t.Error("a branch name beginning with a hyphen was accepted")
	}
}

// assertRefreshFails refreshes branch in checkout, wants an error containing
// want, and wants HEAD still at head.
func assertRefreshFails(t *testing.T, checkout, branch, head, want string) {
	t.Helper()
	err := workspace.RefreshBranch(context.Background(), checkout, branch, workspace.Options{})
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("RefreshBranch = %v; want an error containing %q", err, want)
	}
	if got := testutil.Git(t, checkout, "rev-parse", "HEAD"); got != head {
		t.Errorf("HEAD moved to %s; want it kept at %s", got, head)
	}
}

// TestRefreshBranch_SameNameTagAndDetachedHead: a maintenance branch v1
// whose release tag is also v1 (git abbreviates its HEAD to heads/v1) is
// refreshed to the new remote tip like any branch; a detached HEAD is
// refused with nothing merged.
//
// spec: source-discovery / A remote multi-branch source's branches follow their remote
func TestRefreshBranch_SameNameTagAndDetachedHead(t *testing.T) {
	url, upstream := remoteWithBranches(t, "v1")
	ctx := context.Background()
	checkout, err := workspace.EnsureRepo(ctx, url, "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := workspace.EnsureRemoteBranch(ctx, checkout, "v1", workspace.Options{}); err != nil {
		t.Fatal(err)
	}
	wt, err := workspace.EnsureWorktree(ctx, checkout, "v1", filepath.Join(t.TempDir(), "wt"))
	if err != nil {
		t.Fatal(err)
	}
	testutil.Git(t, checkout, "tag", "v1", "refs/heads/v1")
	if got := testutil.Git(t, wt, "rev-parse", "--abbrev-ref", "HEAD"); got != "heads/v1" {
		t.Fatalf("fixture: abbreviated HEAD = %q; want heads/v1 (branch and tag both named v1)", got)
	}
	tip := commitOn(t, upstream, "v1")
	if err := workspace.RefreshBranch(ctx, wt, "v1", workspace.Options{}); err != nil {
		t.Fatalf("refresh v1 beside tag v1: %v", err)
	}
	if got := testutil.Git(t, wt, "rev-parse", "HEAD"); got != tip {
		t.Errorf("v1 at %s; want the remote tip %s", got, tip)
	}

	testutil.Git(t, wt, "checkout", "-q", "--detach")
	commitOn(t, upstream, "v1")
	assertRefreshFails(t, wt, "v1", tip, "is not on a branch")
}
