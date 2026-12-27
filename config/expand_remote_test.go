package config

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/internal/testutil"
	"github.com/c360studio/semsource/workspace"
)

// remoteFixture serves repositories under one root over https and keeps the
// workspace a remote source's checkout lives in.
type remoteFixture struct {
	served, base, workspace string
}

func newRemoteFixture(t *testing.T) *remoteFixture {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	f := &remoteFixture{served: t.TempDir(), workspace: t.TempDir()}
	f.base = testutil.ServeGitRepos(t, f.served)
	return f
}

// repo creates a served repository acme/<name> with main and the given
// branches, and returns its https URL and upstream path.
func (f *remoteFixture) repo(t *testing.T, name string, branches ...string) (string, string) {
	t.Helper()
	upstream := filepath.Join(f.served, "acme", name)
	testutil.InitGitRepo(t, upstream, "main")
	for _, b := range branches {
		testutil.Git(t, upstream, "branch", b)
	}
	return f.base + "/acme/" + name, upstream
}

// clone makes the shallow checkout the parent clone component would, keyed
// by url's slug, and returns its path.
func (f *remoteFixture) clone(t *testing.T, url string) string {
	t.Helper()
	path, err := workspace.EnsureRepo(context.Background(), url, "", f.workspace)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func remoteSource(url string, patterns ...string) SourceEntry {
	return SourceEntry{Type: "repo", URL: url, Branches: patterns}
}

// TestExpandMultiBranch_RemoteListsTheRemote: a remote source's shallow
// checkout holds only main, yet boot admits the remote's feature branches,
// each with a worktree; a local branch the remote no longer has is not
// admitted; and a branch whose checkout fails is named in the error while
// the others start.
//
// spec: source-discovery / Boot discovers a remote multi-branch source's branches from the remote
func TestExpandMultiBranch_RemoteListsTheRemote(t *testing.T) {
	f := newRemoteFixture(t)
	url, _ := f.repo(t, "widgets", "feature/a", "feature/b", "other")
	checkout := f.clone(t, url)
	testutil.Git(t, checkout, "branch", "feature/gone") // deleted upstream since

	entries, _, state := expandMultiBranch(context.Background(), remoteSource(url, "feature/*"), f.workspace)
	if state.State != DiscoveryOK || state.Error != "" {
		t.Fatalf("state = %+v; want ok", state)
	}
	if got := slices.Sorted(maps.Keys(state.Admitted)); !slices.Equal(got, []string{"feature/a", "feature/b"}) {
		t.Errorf("admitted = %q; want feature/a and feature/b", got)
	}
	if len(entries) != 8 {
		t.Errorf("entries = %d; want 4 per admitted branch", len(entries))
	}
	for _, e := range entries {
		if e.Type == "git" {
			if got := testutil.Git(t, e.Path, "rev-parse", "--abbrev-ref", "HEAD"); got != e.Branch {
				t.Errorf("worktree %s on %s; want %s", e.Path, got, e.Branch)
			}
		}
	}

	// A local feature/c blocks creating feature/c/x after its fetch.
	f2 := newRemoteFixture(t)
	url2, _ := f2.repo(t, "gadgets", "feature/a", "feature/c/x")
	testutil.Git(t, f2.clone(t, url2), "branch", "feature/c")
	_, _, state = expandMultiBranch(context.Background(), remoteSource(url2, "feature/a", "feature/c/x"), f2.workspace)
	if _, ok := state.Admitted["feature/a"]; !ok || len(state.Admitted) != 1 {
		t.Errorf("admitted = %v; want only feature/a", state.Admitted)
	}
	if !slices.Equal(state.Skipped, []string{"feature/c/x"}) || state.Error != "could not be checked out: feature/c/x" {
		t.Errorf("skipped = %q, error = %q; want feature/c/x named", state.Skipped, state.Error)
	}
}

// TestExpandMultiBranch_RemoteOriginReconciledFirst: a checkout cloned over
// http:// is pointed at the configured https:// URL before anything is
// fetched; a checkout another repository's clone left under the same slug
// (widgets-core for widgets_core) is listing_failed, and nothing is fetched,
// no branch or worktree is created, and its origin is left as it was.
//
// spec: source-discovery / Boot discovers a remote multi-branch source's branches from the remote
func TestExpandMultiBranch_RemoteOriginReconciledFirst(t *testing.T) {
	f := newRemoteFixture(t)
	url, _ := f.repo(t, "widgets", "feature/a")
	checkout := f.clone(t, url)
	old := "http://" + strings.TrimPrefix(url, "https://")
	testutil.Git(t, checkout, "remote", "set-url", "origin", old)
	_, _, state := expandMultiBranch(context.Background(), remoteSource(url, "feature/*"), f.workspace)
	if state.State != DiscoveryOK || len(state.Admitted) != 1 {
		t.Fatalf("state = %+v; want ok with feature/a", state)
	}
	if got := testutil.Git(t, checkout, "config", "--get", "remote.origin.url"); got != url {
		t.Errorf("origin = %q; want the configured %q", got, url)
	}

	g := newRemoteFixture(t)
	dashed, _ := g.repo(t, "widgets-core", "feature/a")
	underscored, _ := g.repo(t, "widgets_core", "feature/a")
	if workspace.URLToSlug(dashed) != workspace.URLToSlug(underscored) {
		t.Fatal("fixture: the two URLs no longer share a checkout slug")
	}
	mismatched := g.clone(t, dashed)
	refs := testutil.Git(t, mismatched, "for-each-ref")
	entries, _, state := expandMultiBranch(context.Background(), remoteSource(underscored, "feature/*"), g.workspace)
	if state.State != DiscoveryListingFailed || !strings.Contains(state.Error, "different repository") || len(entries) != 0 {
		t.Fatalf("state = %+v, entries = %d; want listing_failed naming the mismatch and no entries", state, len(entries))
	}
	if got := testutil.Git(t, mismatched, "for-each-ref"); got != refs {
		t.Errorf("refs changed:\n%s\nwant:\n%s", got, refs)
	}
	if _, err := os.Stat(filepath.Join(mismatched, ".git", "FETCH_HEAD")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("FETCH_HEAD exists (err %v); want nothing fetched", err)
	}
	if _, err := os.Stat(filepath.Join(g.workspace, "worktrees")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("worktree directory exists (err %v); want none created", err)
	}
	if got := testutil.Git(t, mismatched, "config", "--get", "remote.origin.url"); got != dashed {
		t.Errorf("origin = %q; want it unchanged (%q)", got, dashed)
	}
}

// TestExpandMultiBranch_RemoteNestedPlainDirectoryRefused: the checkout path
// exists as a plain directory inside another repository's checkout (its own
// .git is gone). Boot reports refused and never reconciles: the enclosing
// repository's origin, the configured URL over http:// that reconciliation
// would rewrite, is unchanged.
//
// spec: source-discovery / Boot discovers a remote multi-branch source's branches from the remote
func TestExpandMultiBranch_RemoteNestedPlainDirectoryRefused(t *testing.T) {
	f := newRemoteFixture(t)
	url, _ := f.repo(t, "widgets", "feature/a")
	enclosing := f.workspace
	testutil.Git(t, enclosing, "init", "-q", "-b", "main")
	old := "http://" + strings.TrimPrefix(url, "https://")
	testutil.Git(t, enclosing, "remote", "add", "origin", old)
	if err := os.MkdirAll(filepath.Join(f.workspace, workspace.URLToSlug(url)), 0o755); err != nil {
		t.Fatal(err)
	}

	entries, _, state := expandMultiBranch(context.Background(), remoteSource(url, "feature/*"), f.workspace)
	if state.State != DiscoveryRefused || len(entries) != 0 {
		t.Fatalf("state = %+v, entries = %d; want refused and no entries", state, len(entries))
	}
	if got := testutil.Git(t, enclosing, "config", "--get", "remote.origin.url"); got != old {
		t.Errorf("enclosing origin = %q; want it unchanged (%q)", got, old)
	}
}

// TestExpandMultiBranch_RemoteRelativeWorkspace: with a relative workspace
// ("workspace_dir": "repos", resolved from the service's working directory),
// the first expansion's branch entries point at the feature checkout git
// created, and the next expansion reuses that same checkout.
//
// spec: source-discovery / Boot discovers a remote multi-branch source's branches from the remote
func TestExpandMultiBranch_RemoteRelativeWorkspace(t *testing.T) {
	f := newRemoteFixture(t)
	url, _ := f.repo(t, "widgets", "feature/a")
	t.Chdir(t.TempDir())
	f.workspace = "repos"
	f.clone(t, url)

	featurePath := func() string {
		t.Helper()
		entries, _, state := expandMultiBranch(context.Background(), remoteSource(url, "feature/*"), f.workspace)
		if state.State != DiscoveryOK || len(state.Admitted) != 1 {
			t.Fatalf("state = %+v; want ok with feature/a", state)
		}
		for _, e := range entries {
			if e.Type == "git" {
				return e.Path
			}
		}
		t.Fatal("no git entry for feature/a")
		return ""
	}
	first := featurePath()
	if err := workspace.RequireRepoRoot(context.Background(), first); err != nil {
		t.Fatalf("first admission points at %s, which is not the checkout: %v", first, err)
	}
	if got := testutil.Git(t, first, "rev-parse", "--abbrev-ref", "HEAD"); got != "feature/a" {
		t.Errorf("checkout at %s is on %s; want feature/a", first, got)
	}
	if again := featurePath(); again != first {
		t.Errorf("second expansion points at %s; want the same checkout %s", again, first)
	}
}

// TestExpandMultiBranch_RemoteRefreshesAdmittedBranches: on a later boot,
// main (admitted on the clone's own checkout) and feature/b (in a linked
// worktree) are each fast-forwarded to the commit added on the remote since
// the first boot, and boot's refresh moves no remote-tracking ref. When
// feature/b is then force-pushed to a commit that does not descend from the
// worktree's, the next boot keeps it admitted at its commit, names it in the
// error, and does not skip it (so planDiscovery keeps the parent's record).
//
// spec: source-discovery / A remote multi-branch source's branches follow their remote
func TestExpandMultiBranch_RemoteRefreshesAdmittedBranches(t *testing.T) {
	f := newRemoteFixture(t)
	url, upstream := f.repo(t, "widgets", "feature/b")
	checkout := f.clone(t, url)
	src := remoteSource(url, "main", "feature/*")
	ctx := context.Background()

	entries, _, state := expandMultiBranch(ctx, src, f.workspace)
	if state.Error != "" || len(state.Admitted) != 2 {
		t.Fatalf("first boot state = %+v; want main and feature/b admitted", state)
	}
	paths := map[string]string{}
	for _, e := range entries {
		if e.Type == "git" {
			paths[e.Branch] = e.Path
		}
	}

	tips := map[string]string{}
	for _, b := range []string{"main", "feature/b"} {
		testutil.Git(t, upstream, "checkout", "-q", b)
		testutil.Git(t, upstream, "commit", "-q", "--allow-empty", "-m", "later on "+b)
		tips[b] = testutil.Git(t, upstream, "rev-parse", "HEAD")
	}
	testutil.Git(t, upstream, "checkout", "-q", "main")
	tracking := testutil.Git(t, checkout, "for-each-ref", "refs/remotes")

	_, _, state = expandMultiBranch(ctx, src, f.workspace)
	if state.Error != "" || len(state.Admitted) != 2 {
		t.Fatalf("second boot state = %+v; want both admitted, no error", state)
	}
	for b, tip := range tips {
		if got := testutil.Git(t, paths[b], "rev-parse", "HEAD"); got != tip {
			t.Errorf("%s checkout at %s after boot; want the remote tip %s", b, got, tip)
		}
	}
	if got := testutil.Git(t, checkout, "for-each-ref", "refs/remotes"); got != tracking {
		t.Errorf("boot's refresh moved remote-tracking refs:\n%s\nwant:\n%s", got, tracking)
	}

	testutil.Git(t, upstream, "checkout", "-q", "feature/b")
	testutil.Git(t, upstream, "reset", "-q", "--hard", "HEAD~1")
	testutil.Git(t, upstream, "commit", "-q", "--allow-empty", "-m", "force-pushed")
	testutil.Git(t, upstream, "checkout", "-q", "main")

	_, _, state = expandMultiBranch(ctx, src, f.workspace)
	if _, ok := state.Admitted["feature/b"]; !ok || len(state.Skipped) != 0 {
		t.Errorf("admitted = %v, skipped = %q; want feature/b kept admitted, nothing skipped", state.Admitted, state.Skipped)
	}
	if state.State != DiscoveryOK || state.Error != "could not be refreshed: feature/b" {
		t.Errorf("state = %q, error = %q; want ok with feature/b named", state.State, state.Error)
	}
	if got := testutil.Git(t, paths["feature/b"], "rev-parse", "HEAD"); got != tips["feature/b"] {
		t.Errorf("feature/b at %s; want kept at %s", got, tips["feature/b"])
	}
}

// TestExpandMultiBranch_RemoteBranchBesideSameNameTag: a maintenance branch
// v1 admitted beside a release tag named v1 is fast-forwarded to the commit
// added on the remote since the last boot, with no refresh error.
//
// spec: source-discovery / A remote multi-branch source's branches follow their remote
func TestExpandMultiBranch_RemoteBranchBesideSameNameTag(t *testing.T) {
	f := newRemoteFixture(t)
	url, upstream := f.repo(t, "widgets", "v1")
	checkout := f.clone(t, url)
	src := remoteSource(url, "v1")
	ctx := context.Background()

	entries, _, state := expandMultiBranch(ctx, src, f.workspace)
	if state.Error != "" || len(entries) == 0 {
		t.Fatalf("first boot state = %+v; want v1 admitted", state)
	}
	testutil.Git(t, checkout, "tag", "v1", "refs/heads/v1")
	testutil.Git(t, upstream, "checkout", "-q", "v1")
	testutil.Git(t, upstream, "commit", "-q", "--allow-empty", "-m", "v1 fix")
	tip := testutil.Git(t, upstream, "rev-parse", "HEAD")
	testutil.Git(t, upstream, "checkout", "-q", "main")

	_, _, state = expandMultiBranch(ctx, src, f.workspace)
	if state.Error != "" {
		t.Fatalf("second boot error = %q; want v1 refreshed beside its tag", state.Error)
	}
	if got := testutil.Git(t, entries[0].Path, "rev-parse", "HEAD"); got != tip {
		t.Errorf("v1 checkout at %s after boot; want the remote tip %s", got, tip)
	}
}
