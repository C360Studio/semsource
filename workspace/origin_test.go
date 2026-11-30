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

// savedOrigin returns the origin URL stored in the checkout at path, byte for
// byte as written, without URL rewrites: git ends a --null value with one NUL
// and nothing else is removed, so whitespace that belongs to the URL stays.
func savedOrigin(t *testing.T, path string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", path, "config", "--null", "--get", "remote.origin.url").Output()
	if err != nil {
		t.Fatalf("read origin: %v", err)
	}
	value, ok := strings.CutSuffix(string(out), "\x00")
	if !ok {
		t.Fatalf("origin %q does not end with the NUL --null promises", out)
	}
	return value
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
// checkout's saved origin is rewritten only when it is the configured https
// URL written with http://, byte for byte after the scheme. Every other
// difference can name a distinct repository on some git server, so none is
// treated as another form: a ".git" suffix and a trailing slash name other
// paths, ssh and scp-like paths are resolved by the ssh server (home-relative
// or absolute) rather than the web server, the user part selects an account,
// a written port and host spelling are compared as written, and a percent
// escape is not decoded.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestSameRepository_AcceptsOnlyAnotherFormOfOneRepository(t *testing.T) {
	const configured = "https://git.example.com/acme/widgets"
	cases := []struct {
		saved, configured string
		want              bool
	}{
		{"https://git.example.com/acme/widgets", configured, true},
		{"http://git.example.com/acme/widgets", configured, true},
		{"http://git.example.com:8443/acme/widgets.git", "https://git.example.com:8443/acme/widgets.git", true},

		{"https://git.example.com/acme/widgets.git", configured, false},
		{"http://git.example.com/acme/widgets.git", configured, false},
		{"https://git.example.com/acme/widgets", "https://git.example.com/acme/widgets.git", false},
		{"https://git.example.com/acme/widgets/", configured, false},
		{"https://Git.Example.COM/acme/widgets", configured, false},
		{"HTTPS://git.example.com/acme/widgets", configured, false},
		{"HTTP://git.example.com/acme/widgets", configured, false},
		{"https://user:secret@git.example.com/acme/widgets", configured, false},
		{"http://user@git.example.com/acme/widgets", configured, false},
		{"https://git.example.com:443/acme/widgets", configured, false},
		{"http://git.example.com:80/acme/widgets", configured, false},
		{"https://git.example.com/acme/w%69dgets", configured, false},
		{"https://git.example.com/acme%2Fwidgets", configured, false},
		{"ssh://git@git.example.com/acme/widgets", configured, false},
		{"git@git.example.com:acme/widgets", configured, false},
		{"git@git.example.com:/acme/widgets", configured, false},
		{"ssh://git@git.example.com:8443/acme/widgets", "https://git.example.com:8443/acme/widgets", false},
		{"git@git.example.com:acme/widgets", "ssh://git@git.example.com/acme/widgets", false},
		{"ssh://alice@git.example.com/acme/widgets", "ssh://git@git.example.com/acme/widgets", false},
		{"https://git.example.com/acme/widgets", "http://git.example.com/acme/widgets", false},
		{"https://git.example.com/acme/widgets_core", configured, false},
		{"https://git.example.com/acme/widgets-core", configured, false},
		{"https://git.example.com/Acme/Widgets", configured, false},
		{"https://git.example.com/acme/widgets/extra", configured, false},
		{"https://mirror.example.com/acme/widgets", configured, false},
		{"https://git.example.com:8443/acme/widgets", configured, false},
		{"https://git.example.com/8443/acme/widgets", configured, false},
		{"git://git.example.com/acme/widgets", configured, false},
		{"file:///git.example.com/acme/widgets", configured, false},
		{"/srv/git.example.com/acme/widgets", configured, false},
		{"git.example.com/acme/widgets", configured, false},
		{"https://git.example.com/acme/widgets ", configured, false},
		{"", configured, false},
	}
	for _, tc := range cases {
		if got := workspace.SameRepository(tc.saved, tc.configured); got != tc.want {
			t.Errorf("SameRepository(%q, %q) = %v, want %v", tc.saved, tc.configured, got, tc.want)
		}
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
// key folds case and punctuation and drops a ".git" suffix, so two distinct
// repositories on one host share a checkout directory: widgets_core and
// widgets-core, widgets.git and widgets, or widgets followed by a no-break
// space and widgets, which a git server serves as two repositories. The
// identical URL reuses its own checkout, warm. Requesting the second must not
// repoint, fetch into or otherwise touch the first one's checkout: EnsureRepo
// refuses before any git command changes it or reaches the network, with an
// error that names the checkout and how to recover, and never the saved
// origin, which may predate validation and carry a password.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestEnsureRepo_RefusesACheckoutClonedFromAnotherRepository(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	served := t.TempDir()
	for name, content := range map[string]string{
		"widgets_core": "first repository\n", "widgets-core": "second repository\n",
		"widgets.git": "first repository\n", "widgets": "second repository\n",
		"widgets\u00a0": "first repository\n",
	} {
		bareRepoWithFile(t, filepath.Join(served, "acme", name), content)
	}
	backend := testutil.GitHTTPBackend(t, served)
	var mu sync.Mutex
	var requested []string
	remote := newRecordingServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requested = append(requested, r.URL.Path)
		mu.Unlock()
		backend.ServeHTTP(w, r)
	}))
	port := strings.TrimPrefix(remote.host, "127.0.0.1:")

	cases := []struct {
		name, first, second, checkout, leak string
	}{
		{name: "names that fold to one slug", first: "/acme/widgets_core", second: "/acme/widgets-core",
			checkout: "127-0-0-1-" + port + "-acme-widgets-core", leak: "widgets_core"},
		{name: "a .git suffix", first: "/acme/widgets.git", second: "/acme/widgets",
			checkout: "127-0-0-1-" + port + "-acme-widgets", leak: "widgets.git"},
		{name: "a trailing no-break space", first: "/acme/widgets\u00a0", second: "/acme/widgets",
			checkout: "127-0-0-1-" + port + "-acme-widgets", leak: "\u00a0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			first, second := remote.url+tc.first, remote.url+tc.second
			base := t.TempDir()
			checkout := filepath.Join(base, tc.checkout)

			path, err := workspace.EnsureRepo(context.Background(), first, "", base)
			if err != nil {
				t.Fatalf("clone the first repository: %v", err)
			}
			if path != checkout {
				t.Fatalf("first checkout at %q, want %q", path, checkout)
			}
			if _, err := workspace.EnsureRepo(context.Background(), first, "", base); err != nil {
				t.Errorf("reuse the first checkout with its own URL: %v", err)
			}
			if origin := savedOrigin(t, checkout); origin != first {
				t.Errorf("first checkout's origin after reuse = %q, want %q", origin, first)
			}
			if content, err := os.ReadFile(filepath.Join(checkout, "ORIGIN.txt")); err != nil || string(content) != "first repository\n" {
				t.Errorf("first checkout's ORIGIN.txt after reuse = %q, %v; want %q", content, err, "first repository\n")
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
			if err != nil && strings.Contains(err.Error(), tc.leak) {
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
		})
	}
}
