package workspace_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/testutil"
	"github.com/c360studio/semsource/workspace"
)

const probeToken = "probe-token"

// recordingRemote is a TLS remote on the loopback interface that records the
// Authorization header of every request and serves nothing.
type recordingRemote struct {
	url  string
	host string
	mu   sync.Mutex
	auth []string
}

func newRecordingRemote(t *testing.T) *recordingRemote {
	t.Helper()
	return newRecordingServer(t, http.NotFoundHandler())
}

// newRecordingServer is a recordingRemote that hands every request on to next.
func newRecordingServer(t *testing.T, next http.Handler) *recordingRemote {
	t.Helper()
	r := &recordingRemote{}
	srv := testutil.TLSGitServer(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.auth = append(r.auth, req.Header.Get("Authorization"))
		r.mu.Unlock()
		next.ServeHTTP(w, req)
	}))
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	r.url, r.host = srv.URL, u.Host
	return r
}

// headers returns every Authorization value the remote has seen; it must have
// seen at least one request, or the test proves nothing.
func (r *recordingRemote) headers(t *testing.T) []string {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.auth) == 0 {
		t.Fatal("the remote received no request")
	}
	return append([]string(nil), r.auth...)
}

// cloneWithEnvironmentToken clones from remote with the token and host list
// the environment supplies, as the git source and the spawn path do. The
// remote serves nothing, so the clone fails; only the headers matter.
func cloneWithEnvironmentToken(t *testing.T, remote string) {
	t.Helper()
	opts := workspace.Options{Token: config.GitToken(), TokenHosts: config.GitTokenHosts()}
	if _, err := workspace.EnsureRepo(context.Background(), remote+"/acme/private.git", "", t.TempDir(), opts); err == nil {
		t.Fatal("a clone from a remote that serves nothing succeeded")
	}
}

// TestTokenReachesOnlyListedHosts: the token is sent only over https and only
// to a host SEMSOURCE_GIT_TOKEN_HOSTS lists, which is github.com when unset.
//
// spec: runtime-configuration / The git token is resolved from the environment, never persisted into configuration
func TestTokenReachesOnlyListedHosts(t *testing.T) {
	t.Run("a listed host receives it and an unlisted one does not", func(t *testing.T) {
		listed, unlisted := newRecordingRemote(t), newRecordingRemote(t)
		t.Setenv(config.EnvGitToken, probeToken)
		t.Setenv(config.EnvGitTokenHosts, listed.host)

		cloneWithEnvironmentToken(t, listed.url)
		cloneWithEnvironmentToken(t, unlisted.url)

		if got := listed.headers(t); !contains(got, "bearer probe-token") {
			t.Errorf("listed remote Authorization values = %q, want one to be %q", got, "bearer probe-token")
		}
		for _, got := range unlisted.headers(t) {
			if got != "" {
				t.Errorf("unlisted remote received Authorization %q, want none", got)
			}
		}
	})

	t.Run("with the host list unset neither loopback remote receives it", func(t *testing.T) {
		first, second := newRecordingRemote(t), newRecordingRemote(t)
		t.Setenv(config.EnvGitToken, probeToken)
		t.Setenv(config.EnvGitTokenHosts, "")
		if err := os.Unsetenv(config.EnvGitTokenHosts); err != nil {
			t.Fatal(err)
		}

		cloneWithEnvironmentToken(t, first.url)
		cloneWithEnvironmentToken(t, second.url)

		for _, r := range []*recordingRemote{first, second} {
			for _, got := range r.headers(t) {
				if got != "" {
					t.Errorf("remote %s received Authorization %q with the default host list", r.host, got)
				}
			}
		}
	})

	t.Run("an ssh clone configures no unscoped header", func(t *testing.T) {
		// A stub git records the git configuration it is handed; nothing runs
		// and nothing is contacted.
		dir := t.TempDir()
		record := filepath.Join(dir, "record")
		script := "#!/bin/sh\nenv | grep '^GIT_CONFIG_' | sort > '" + record + "'\nexit 1\n"
		if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv(config.EnvGitToken, probeToken)
		t.Setenv(config.EnvGitTokenHosts, "")

		opts := workspace.Options{Token: config.GitToken(), TokenHosts: config.GitTokenHosts()}
		if _, err := workspace.EnsureRepo(context.Background(), "ssh://git@github.com/acme/private.git", "", t.TempDir(), opts); err == nil {
			t.Fatal("the stub git exits non-zero, but the clone reported success")
		}
		raw, err := os.ReadFile(record)
		if err != nil {
			t.Fatalf("the stub git never ran: %v", err)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if !contains(lines, "GIT_CONFIG_KEY_0=http.https://github.com/.extraheader") {
			t.Errorf("injected configuration %q lacks the header scoped to https://github.com/", lines)
		}
		for _, line := range lines {
			if strings.HasSuffix(line, "=http.extraheader") {
				t.Errorf("injected configuration holds the unscoped header key: %q", line)
			}
		}
	})
}

// TestTokenDoesNotFollowARedirect: a listed host that redirects to an unlisted
// one must not hand it the token. Git drops the header on the redirected
// request itself but sends it on every later request to the new location, so
// redirects are refused wherever the token is configured; a renamed
// repository then fails until its URL is updated.
//
// spec: runtime-configuration / The git token is resolved from the environment, never persisted into configuration
func TestTokenDoesNotFollowARedirect(t *testing.T) {
	root := t.TempDir()
	testutil.InitGitRepo(t, filepath.Join(root, "acme", "widgets"), "main")
	unlisted := newRecordingServer(t, testutil.GitHTTPBackend(t, root))
	listed := newRecordingServer(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Redirect(w, req, unlisted.url+req.URL.RequestURI(), http.StatusMovedPermanently)
	}))
	t.Setenv(config.EnvGitToken, probeToken)
	t.Setenv(config.EnvGitTokenHosts, listed.host)

	opts := workspace.Options{Token: config.GitToken(), TokenHosts: config.GitTokenHosts()}
	_, err := workspace.EnsureRepo(context.Background(), listed.url+"/acme/widgets", "", t.TempDir(), opts)

	if got := listed.headers(t); !contains(got, "bearer probe-token") {
		t.Fatalf("listed remote Authorization values = %q, want one to be %q", got, "bearer probe-token")
	}
	unlisted.mu.Lock()
	defer unlisted.mu.Unlock()
	if contains(unlisted.auth, "bearer probe-token") {
		t.Errorf("the redirect target received the token; Authorization values: %q", unlisted.auth)
	}
	if err == nil {
		t.Error("a token-bearing clone followed a redirect to another host")
	}
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
