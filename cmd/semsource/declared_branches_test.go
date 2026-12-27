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
