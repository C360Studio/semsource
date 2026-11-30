package workspace_test

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

// TestSameRepository_AcceptsOnlyAnotherFormOfOneRepository: a reused
// checkout's saved origin is rewritten only when it names the configured
// repository in another form. The first group does; the second names another
// repository (a folded name, path case, another host or port) or a form that
// is not http, https, ssh or scp-like.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestSameRepository_AcceptsOnlyAnotherFormOfOneRepository(t *testing.T) {
	const configured = "https://git.example.com/acme/widgets"
	cases := []struct {
		saved string
		want  bool
	}{
		{"http://git.example.com/acme/widgets", true},
		{"https://git.example.com/acme/widgets.git", true},
		{"https://git.example.com/acme/widgets/", true},
		{"https://Git.Example.COM/acme/widgets", true},
		{"HTTPS://git.example.com/acme/widgets", true},
		{"https://user:secret@git.example.com/acme/widgets", true},
		{"ssh://git@git.example.com/acme/widgets.git", true},
		{"git@git.example.com:acme/widgets.git", true},
		{"git.example.com:acme/widgets", true},

		{"https://git.example.com/acme/widgets_core", false},
		{"https://git.example.com/acme/widgets-core", false},
		{"https://git.example.com/Acme/Widgets", false},
		{"https://git.example.com/acme/widgets/extra", false},
		{"https://mirror.example.com/acme/widgets", false},
		{"https://git.example.com:8443/acme/widgets", false},
		{"https://git.example.com/8443/acme/widgets", false},
		{"git://git.example.com/acme/widgets", false},
		{"file:///git.example.com/acme/widgets", false},
		{"/srv/git.example.com/acme/widgets", false},
		{"git.example.com/acme/widgets", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := workspace.SameRepository(tc.saved, configured); got != tc.want {
			t.Errorf("SameRepository(%q, %q) = %v, want %v", tc.saved, configured, got, tc.want)
		}
	}
	if !workspace.SameRepository("ssh://git@git.example.com:8443/acme/widgets", "https://git.example.com:8443/acme/widgets") {
		t.Error("the same port under two schemes is not the same repository")
	}
}

// bareRepoWithFile creates a bare repository at dir whose one commit, on main,
// holds ORIGIN.txt with content.
func bareRepoWithFile(t *testing.T, dir, content string) {
	t.Helper()
	work := t.TempDir()
	env := append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main", work)
	if err := os.WriteFile(filepath.Join(work, "ORIGIN.txt"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	run("-C", work, "add", "ORIGIN.txt")
	run("-C", work, "commit", "-q", "-m", "init")
	run("clone", "-q", "--bare", work, dir)
}

// TestEnsureRepo_RefusesACheckoutClonedFromAnotherRepository: the checkout
// key folds case and punctuation, so two distinct repositories on one host,
// widgets_core and widgets-core, share a checkout directory. Requesting the
// second must not repoint, fetch into or otherwise touch the first one's
// checkout: EnsureRepo refuses before any git command changes it, with an
// error that names the checkout and how to recover, and never the saved
// origin, which may predate validation and carry a password.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestEnsureRepo_RefusesACheckoutClonedFromAnotherRepository(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	served := t.TempDir()
	bareRepoWithFile(t, filepath.Join(served, "acme", "widgets_core"), "first repository\n")
	bareRepoWithFile(t, filepath.Join(served, "acme", "widgets-core"), "second repository\n")
	backend := testutil.GitHTTPBackend(t, served)
	var mu sync.Mutex
	var requested []string
	remote := newRecordingServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requested = append(requested, r.URL.Path)
		mu.Unlock()
		backend.ServeHTTP(w, r)
	}))
	first := remote.url + "/acme/widgets_core"
	second := remote.url + "/acme/widgets-core"
	base := t.TempDir()
	checkout := filepath.Join(base, "127-0-0-1-"+strings.TrimPrefix(remote.host, "127.0.0.1:")+"-acme-widgets-core")

	path, err := workspace.EnsureRepo(context.Background(), first, "", base)
	if err != nil {
		t.Fatalf("clone the first repository: %v", err)
	}
	if path != checkout {
		t.Fatalf("first checkout at %q, want %q", path, checkout)
	}
	mu.Lock()
	before := len(requested)
	mu.Unlock()

	got, err := workspace.EnsureRepo(context.Background(), second, "", base)
	want := "workspace: the checkout at " + checkout + " was cloned from a different repository than the " +
		"configured URL names; remove or move that checkout, or correct the configured URL"
	if err == nil || err.Error() != want {
		t.Errorf("EnsureRepo(second) = %q, %v; want the error %q", got, err, want)
	}
	if err != nil && strings.Contains(err.Error(), "widgets_core") {
		t.Errorf("the error prints the saved origin: %q", err.Error())
	}
	if origin := savedOrigin(t, checkout); origin != first {
		t.Errorf("first checkout's origin = %q, want it unchanged at %q", origin, first)
	}
	content, err := os.ReadFile(filepath.Join(checkout, "ORIGIN.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "first repository\n" {
		t.Errorf("first checkout's ORIGIN.txt = %q, want %q", content, "first repository\n")
	}
	mu.Lock()
	after := append([]string(nil), requested[before:]...)
	mu.Unlock()
	if len(after) != 0 {
		t.Errorf("the refused request reached the remote: %q", after)
	}
}
