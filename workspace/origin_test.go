package workspace_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/internal/testutil"
	"github.com/c360studio/semsource/workspace"
)

// savedOrigin returns the origin URL stored in the checkout at path, as
// written, without URL rewrites.
func savedOrigin(t *testing.T, path string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", path, "config", "--get", "remote.origin.url").Output()
	if err != nil {
		t.Fatalf("read origin: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// TestEnsureRepo_PointsAReusedCheckoutAtTheAdmittedURL: a checkout is keyed
// by a slug that drops the scheme, so moving a source from http:// to
// https:// reuses the clone made under the old form. Before it fetches,
// EnsureRepo sets the checkout's origin to the admitted URL, so the fetch
// goes over the admitted transport: the remote serves only https, and the
// fetch succeeds and reaches it.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestEnsureRepo_PointsAReusedCheckoutAtTheAdmittedURL(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	served := t.TempDir()
	testutil.InitGitRepo(t, filepath.Join(served, "acme", "widgets"), "main")
	remote := newRecordingServer(t, testutil.GitHTTPBackend(t, served))
	admitted := remote.url + "/acme/widgets"
	base := t.TempDir()

	path, err := workspace.EnsureRepo(context.Background(), admitted, "", base)
	if err != nil {
		t.Fatalf("first EnsureRepo: %v", err)
	}
	old := "http://" + remote.host + "/acme/widgets"
	if out, err := exec.Command("git", "-C", path, "remote", "set-url", "origin", old).CombinedOutput(); err != nil {
		t.Fatalf("save the old origin: %v\n%s", err, out)
	}
	remote.mu.Lock()
	before := len(remote.auth)
	remote.mu.Unlock()

	again, err := workspace.EnsureRepo(context.Background(), admitted, "", base)
	if err != nil {
		t.Fatalf("EnsureRepo on the reused checkout: %v", err)
	}
	if again != path {
		t.Fatalf("EnsureRepo used %q, want the existing checkout %q", again, path)
	}
	if got := savedOrigin(t, path); got != admitted {
		t.Errorf("origin = %q, want the admitted URL %q", got, admitted)
	}
	remote.mu.Lock()
	after := len(remote.auth)
	remote.mu.Unlock()
	if after == before {
		t.Error("the fetch never reached the admitted https remote")
	}
}
