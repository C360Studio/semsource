package workspace_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/c360studio/semsource/internal/testutil"
	"github.com/c360studio/semsource/workspace"
)

// remoteWithBranches serves a repository whose default branch is main and
// which has one commit on each named branch, and returns its https URL and
// its path on disk.
func remoteWithBranches(t *testing.T, branches ...string) (string, string) {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	served := t.TempDir()
	upstream := filepath.Join(served, "acme", "widgets")
	testutil.InitGitRepo(t, upstream, "main")
	for _, b := range branches {
		testutil.Git(t, upstream, "branch", b)
	}
	return testutil.ServeGitRepos(t, served) + "/acme/widgets", upstream
}

// commitOn adds an empty commit to branch in the upstream repository and
// returns its object id.
func commitOn(t *testing.T, upstream, branch string) string {
	t.Helper()
	testutil.Git(t, upstream, "checkout", "-q", branch)
	testutil.Git(t, upstream, "commit", "-q", "--allow-empty", "-m", "on "+branch)
	sha := testutil.Git(t, upstream, "rev-parse", "HEAD")
	testutil.Git(t, upstream, "checkout", "-q", "main")
	return sha
}

// TestListRemoteBranches: the remote's branches are listed by name in git's
// sorted order, including those a shallow single-branch clone never fetched;
// a URL beginning with a hyphen is refused before git runs.
//
// spec: source-discovery / Boot discovers a remote multi-branch source's branches from the remote
func TestListRemoteBranches(t *testing.T) {
	url, _ := remoteWithBranches(t, "release/x", "feature/b", "feature/a")

	got, err := workspace.ListRemoteBranches(context.Background(), url, workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"feature/a", "feature/b", "main", "release/x"}
	if !slices.Equal(got, want) {
		t.Errorf("ListRemoteBranches = %q; want %q", got, want)
	}

	if _, err := workspace.ListRemoteBranches(context.Background(), "-uupload-pack=x", workspace.Options{}); err == nil {
		t.Error("a URL beginning with a hyphen was accepted")
	}
}

// TestEnsureRemoteBranch: in a depth-1 clone that holds only main, a remote
// branch becomes a local branch tracking origin with no fetch refspec added,
// so its worktree pulls a later upstream commit the way the git source does;
// a local branch that already exists is not fetched again; and deleting a
// fetched branch upstream leaves the default branch's pull working, which a
// per-branch refspec would break.
//
// spec: source-discovery / Boot discovers a remote multi-branch source's branches from the remote
func TestEnsureRemoteBranch(t *testing.T) {
	url, upstream := remoteWithBranches(t, "feature/a", "feature/b")
	ctx := context.Background()
	base := t.TempDir()
	checkout, err := workspace.EnsureRepo(ctx, url, "", base)
	if err != nil {
		t.Fatal(err)
	}
	refspecs := testutil.Git(t, checkout, "config", "--get-all", "remote.origin.fetch")

	for _, b := range []string{"feature/a", "feature/b"} {
		if err := workspace.EnsureRemoteBranch(ctx, checkout, b, workspace.Options{}); err != nil {
			t.Fatalf("EnsureRemoteBranch(%s): %v", b, err)
		}
	}
	if got := testutil.Git(t, checkout, "config", "--get-all", "remote.origin.fetch"); got != refspecs {
		t.Errorf("fetch refspecs = %q; want them unchanged (%q)", got, refspecs)
	}
	if got := testutil.Git(t, checkout, "rev-parse", "--is-shallow-repository"); got != "true" {
		t.Errorf("checkout shallow = %s; want true", got)
	}

	wt, err := workspace.EnsureWorktree(ctx, checkout, "feature/a", filepath.Join(t.TempDir(), "wt"))
	if err != nil {
		t.Fatal(err)
	}
	newer := commitOn(t, upstream, "feature/a")
	// The git source's pull: fetch origin, then a fast-forward pull.
	testutil.Git(t, wt, "fetch", "origin")
	testutil.Git(t, wt, "pull", "--ff-only")
	if got := testutil.Git(t, wt, "rev-parse", "HEAD"); got != newer {
		t.Errorf("feature/a worktree at %s after pull; want upstream %s", got, newer)
	}

	// Already local: left alone, not fetched again.
	before := testutil.Git(t, checkout, "rev-parse", "refs/heads/feature/b")
	commitOn(t, upstream, "feature/b")
	if err := workspace.EnsureRemoteBranch(ctx, checkout, "feature/b", workspace.Options{}); err != nil {
		t.Fatal(err)
	}
	if got := testutil.Git(t, checkout, "rev-parse", "refs/heads/feature/b"); got != before {
		t.Errorf("existing feature/b moved to %s; want it left at %s", got, before)
	}

	// Deleted upstream: the default branch still pulls.
	testutil.Git(t, upstream, "branch", "-D", "feature/b")
	mainTip := commitOn(t, upstream, "main")
	if _, err := workspace.EnsureRepo(ctx, url, "", base); err != nil {
		t.Fatalf("default branch pull after an admitted branch was deleted upstream: %v", err)
	}
	if got := testutil.Git(t, checkout, "rev-parse", "HEAD"); got != mainTip {
		t.Errorf("checkout at %s; want main's new tip %s", got, mainTip)
	}

	if err := workspace.EnsureRemoteBranch(ctx, checkout, "-x", workspace.Options{}); err == nil {
		t.Error("a branch name beginning with a hyphen was accepted")
	}
}
