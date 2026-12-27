package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/c360studio/semsource/internal/testutil"
	"github.com/c360studio/semsource/workspace"
)

// TestLoadAndExpandConfigRefusesBranchPairBeforeAnyRemoteCall: on a second
// boot, with the multi-branch source's checkout and its feature/b worktree
// left by the first, adding a git source of the same URL on feature/b is
// refused from the declarations alone: the remote receives no request and the
// checkout's refs and worktrees are as the first boot left them, though the
// remote has moved on (#911).
//
// spec: entity-identity-safety / Two git sources of one remote repository on different branches are refused
func TestLoadAndExpandConfigRefusesBranchPairBeforeAnyRemoteCall(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	served := t.TempDir()
	upstream := filepath.Join(served, "acme", "app")
	testutil.InitGitRepo(t, upstream, "main")
	testutil.Git(t, upstream, "branch", "feature/b")
	var requests atomic.Int64
	backend := testutil.GitHTTPBackend(t, served)
	srv := testutil.TLSGitServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		backend.ServeHTTP(w, r)
	}))
	url := srv.URL + "/acme/app"
	ws := t.TempDir()
	dir := t.TempDir()
	write := func(t *testing.T, sources string) string {
		t.Helper()
		path := filepath.Join(dir, "semsource.json")
		body := `{"namespace":"acme","workspace_dir":"` + ws + `","sources":[` + sources + `]}`
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	multi := `{"type":"repo","url":"` + url + `","branches":["main","feature/*"]}`

	// First boot: the clone and the admitted feature/b worktree.
	checkout, err := workspace.EnsureRepo(context.Background(), url, "", ws)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := loadAndExpandConfig(context.Background(), write(t, multi)); err != nil {
		t.Fatalf("first boot: %v", err)
	}
	worktrees := testutil.Git(t, checkout, "worktree", "list", "--porcelain")
	if !strings.Contains(worktrees, "refs/heads/feature/b") {
		t.Fatalf("fixture: first boot admitted no feature/b worktree:\n%s", worktrees)
	}
	refs := testutil.Git(t, checkout, "for-each-ref")

	// The remote moves on, so any fetch or refresh would show in the refs.
	testutil.Git(t, upstream, "checkout", "-q", "feature/b")
	testutil.Git(t, upstream, "commit", "-q", "--allow-empty", "-m", "advance feature/b")
	testutil.Git(t, upstream, "checkout", "-q", "main")
	testutil.Git(t, upstream, "commit", "-q", "--allow-empty", "-m", "advance main")
	requests.Store(0)

	_, _, err = loadAndExpandConfig(context.Background(), write(t, multi+`,{"type":"git","url":"`+url+`","branch":"feature/b"}`))
	if err == nil {
		t.Fatal("second boot admitted a git source on feature/b beside the multi-branch source's clone")
	}
	for _, w := range []string{"the clone of multi-branch repo source " + url + " (no declared branch)", `git source ` + url + ` (branch "feature/b")`} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("refusal %q does not name %q", err, w)
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("the refused boot made %d requests to the remote; want none", n)
	}
	if got := testutil.Git(t, checkout, "for-each-ref"); got != refs {
		t.Errorf("refs changed by a refused boot:\nbefore:\n%s\nafter:\n%s", refs, got)
	}
	if got := testutil.Git(t, checkout, "worktree", "list", "--porcelain"); got != worktrees {
		t.Errorf("worktrees changed by a refused boot:\nbefore:\n%s\nafter:\n%s", worktrees, got)
	}
}

// TestLoadAndExpandConfigUpgradeLayoutBootsOverAFeatureCheckout: a checkout
// seeded on feature/b before the upgrade (the git source on feature/b pulled
// last) boots once the config follows the upgrade note: the repo source with
// no branch, and a repo source listing only the non-default feature/b. Every
// boot check passes through expansion, feature/b gets its own worktree and
// the clone's pull of main succeeds, also after feature/b is deleted on the
// remote, a restart and a new main commit. Listing the default branch too is still
// refused for sharing the checkout's roots (#349), which is why the note says
// to list only the non-default branches (#911).
//
// spec: entity-identity-safety / Two git sources of one remote repository on different branches are refused
func TestLoadAndExpandConfigUpgradeLayoutBootsOverAFeatureCheckout(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	served := t.TempDir()
	upstream := filepath.Join(served, "acme", "app")
	testutil.InitGitRepo(t, upstream, "main")
	testutil.Git(t, upstream, "branch", "feature/b")
	url := testutil.ServeGitRepos(t, served) + "/acme/app"
	ws := t.TempDir()
	dir := t.TempDir()
	write := func(t *testing.T, sources string) string {
		t.Helper()
		path := filepath.Join(dir, "semsource.json")
		body := `{"namespace":"acme","workspace_dir":"` + ws + `","sources":[` + sources + `]}`
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	unbranched := `{"type":"repo","url":"` + url + `"}`

	checkout, err := workspace.EnsureRepo(context.Background(), url, "feature/b", ws)
	if err != nil {
		t.Fatal(err)
	}

	layout := unbranched + `,{"type":"repo","url":"` + url + `","branches":["feature/b"]}`
	_, expanded, err := loadAndExpandConfig(context.Background(), write(t, layout))
	if err != nil {
		t.Fatalf("the upgrade note's layout was refused: %v", err)
	}
	featureWorktree := ""
	for _, e := range expanded.Sources {
		if e.Type == "git" && e.Branch == "feature/b" {
			featureWorktree = e.Path
		}
	}
	if featureWorktree == "" {
		t.Fatal("feature/b was not admitted")
	}
	if got := testutil.Git(t, featureWorktree, "rev-parse", "--show-toplevel"); got == testutil.Git(t, checkout, "rev-parse", "--show-toplevel") {
		t.Errorf("feature/b admitted at the main checkout %s; want its own worktree", got)
	}
	if _, err := workspace.EnsureRepo(context.Background(), url, "main", ws); err != nil {
		t.Errorf("the clone's pull of main: %v", err)
	}

	// feature/b is deleted on the remote and main moves on: the restart boots
	// and the clone, cloned on feature/b, still pulls main.
	testutil.Git(t, upstream, "branch", "-D", "feature/b")
	testutil.Git(t, upstream, "commit", "-q", "--allow-empty", "-m", "main after feature/b was deleted")
	tip := testutil.Git(t, upstream, "rev-parse", "HEAD")
	if _, _, err := loadAndExpandConfig(context.Background(), write(t, layout)); err != nil {
		t.Fatalf("restart after feature/b was deleted: %v", err)
	}
	if _, err := workspace.EnsureRepo(context.Background(), url, "main", ws); err != nil {
		t.Fatalf("the clone's pull of main after feature/b was deleted: %v", err)
	}
	if got := testutil.Git(t, checkout, "rev-parse", "HEAD"); got != tip {
		t.Errorf("clone at %s; want the new main commit %s", got, tip)
	}

	_, _, err = loadAndExpandConfig(context.Background(), write(t, unbranched+`,{"type":"repo","url":"`+url+`","branches":["main","feature/b"]}`))
	if err == nil {
		t.Error("listing the default branch beside the unbranched entry was admitted; want the shared-roots refusal")
	}
}
