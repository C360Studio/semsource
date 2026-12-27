package config

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/internal/testutil"
	"github.com/c360studio/semsource/workspace"
)

// TestExpandMultiBranch_RemoteCheckoutReturnsToDefaultBranch: boot puts a
// remote multi-branch source's existing checkout on the remote default
// before admitting branches (#911). A checkout seeded on feature/b returns to
// main, feature/b is admitted from its own worktree and the clone's pull of
// main succeeds; a checkout on main is not switched; a linked worktree
// holding main makes the source listing_failed with no worktree created.
//
// spec: source-discovery / Boot returns a remote multi-branch source's checkout to the default branch before discovery
func TestExpandMultiBranch_RemoteCheckoutReturnsToDefaultBranch(t *testing.T) {
	ctx := context.Background()
	head := func(t *testing.T, path string) string {
		t.Helper()
		return testutil.Git(t, path, "rev-parse", "--abbrev-ref", "HEAD")
	}
	// seedOn makes the checkout a single-branch source on branch would.
	seedOn := func(t *testing.T, f *remoteFixture, url, branch string) string {
		t.Helper()
		path, err := workspace.EnsureRepo(ctx, url, branch, f.workspace)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}

	t.Run("a checkout on feature/b returns to main", func(t *testing.T) {
		f := newRemoteFixture(t)
		url, _ := f.repo(t, "widgets", "feature/b")
		checkout := seedOn(t, f, url, "feature/b")

		entries, _, state := expandMultiBranch(ctx, remoteSource(url, "feature/b"), f.workspace)
		if state.State != DiscoveryOK || state.Error != "" {
			t.Fatalf("state = %+v; want ok", state)
		}
		if got := head(t, checkout); got != "main" {
			t.Errorf("checkout on %s after boot; want main", got)
		}
		if _, ok := state.Admitted["feature/b"]; !ok || len(entries) != 4 {
			t.Fatalf("admitted = %v, entries = %d; want feature/b's 4", state.Admitted, len(entries))
		}
		for _, e := range entries {
			if e.Type != "git" {
				continue
			}
			if sameDir(t, e.Path, checkout) {
				t.Errorf("feature/b admitted at the main checkout %s; want its own worktree", e.Path)
			}
			if got := head(t, e.Path); got != "feature/b" {
				t.Errorf("feature/b worktree on %s", got)
			}
		}
		if _, err := workspace.EnsureRepo(ctx, url, "main", f.workspace); err != nil {
			t.Errorf("the clone's pull of main: %v", err)
		}
	})

	t.Run("a checkout on main is not switched", func(t *testing.T) {
		f := newRemoteFixture(t)
		url, _ := f.repo(t, "widgets", "feature/b")
		checkout := f.clone(t, url)
		reflog := testutil.Git(t, checkout, "reflog", "show", "HEAD")

		_, _, state := expandMultiBranch(ctx, remoteSource(url, "feature/b"), f.workspace)
		if state.State != DiscoveryOK || state.Error != "" {
			t.Fatalf("state = %+v; want ok", state)
		}
		if got := testutil.Git(t, checkout, "reflog", "show", "HEAD"); got != reflog {
			t.Errorf("checkout's HEAD moved:\n%s\nwant:\n%s", got, reflog)
		}
	})

	t.Run("main held by a linked worktree is listing_failed", func(t *testing.T) {
		f := newRemoteFixture(t)
		url, _ := f.repo(t, "widgets", "feature/b")
		checkout := seedOn(t, f, url, "feature/b")
		testutil.Git(t, checkout, "fetch", "-q", "--depth", "1", "origin", "refs/heads/main:refs/heads/main")
		testutil.Git(t, checkout, "worktree", "add", "-q", filepath.Join(t.TempDir(), "main"), "main")
		worktrees := testutil.Git(t, checkout, "worktree", "list", "--porcelain")

		entries, _, state := expandMultiBranch(ctx, remoteSource(url, "feature/b"), f.workspace)
		if state.State != DiscoveryListingFailed || !strings.Contains(state.Error, "main") {
			t.Errorf("state = %q, error = %q; want listing_failed naming main", state.State, state.Error)
		}
		if len(entries) != 0 {
			t.Errorf("entries = %d; want none", len(entries))
		}
		if got := testutil.Git(t, checkout, "worktree", "list", "--porcelain"); got != worktrees {
			t.Errorf("worktrees changed:\n%s\nwant:\n%s", got, worktrees)
		}
		if got := head(t, checkout); got != "feature/b" {
			t.Errorf("checkout on %s; want left on feature/b", got)
		}
	})
}

// sameDir reports whether a and b name one directory; git reports worktree
// paths with symlinks resolved (/private/var for /var on macOS).
func sameDir(t *testing.T, a, b string) bool {
	t.Helper()
	ra, err := filepath.EvalSymlinks(a)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := filepath.EvalSymlinks(b)
	if err != nil {
		t.Fatal(err)
	}
	return ra == rb
}
