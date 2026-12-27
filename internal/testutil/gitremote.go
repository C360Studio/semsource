package testutil

import (
	"encoding/pem"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TLSGitServer starts an httptest TLS server on the loopback interface running
// handler, and makes every git process the test starts afterwards trust its
// certificate by setting GIT_SSL_CAINFO. Every httptest TLS server shares one
// certificate, so a test may start several. It uses t.Setenv, so the calling
// test must not be parallel.
func TLSGitServer(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(ca, block, 0o600); err != nil {
		t.Fatalf("write test CA: %v", err)
	}
	t.Setenv("GIT_SSL_CAINFO", ca)
	return srv
}

// GitHTTPBackend serves every repository under root over git's smart HTTP
// protocol by running `git http-backend` as a CGI program. A repository at
// root/acme/widgets is served at <server>/acme/widgets.
func GitHTTPBackend(t *testing.T, root string) http.Handler {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	return &cgi.Handler{
		Path: gitPath,
		Args: []string{"http-backend"},
		Env:  []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"},
	}
}

// InitGitRepo creates a repository at dir whose default branch is branch,
// with one empty commit, using a throwaway HOME so no user configuration
// applies.
func InitGitRepo(t *testing.T, dir, branch string) {
	t.Helper()
	home := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", branch, dir},
		{"-C", dir, "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(),
			"HOME="+home, "GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// StubGit puts a fake git first on PATH. It appends each argument it is run
// with, one per line, to the returned record file and exits non-zero, so no
// real git runs and nothing is contacted. The record file exists only once
// the stub has run. It uses t.Setenv, so the calling test must not be
// parallel.
func StubGit(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "record")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> '" + record + "'; done\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o700); err != nil {
		t.Fatalf("write stub git: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return record
}

// Git runs git with args in dir under a throwaway identity and no user or
// system configuration, failing the test on error, and returns its standard
// output with one trailing newline removed.
func Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, stderr.String())
	}
	return strings.TrimSuffix(string(out), "\n")
}

// ServeGitRepos serves every repository under root over https on the
// loopback interface (TLSGitServer, GitHTTPBackend) and returns the base
// URL: root/acme/widgets is at <base>/acme/widgets. It uses t.Setenv, so the
// calling test must not be parallel.
func ServeGitRepos(t *testing.T, root string) string {
	t.Helper()
	return TLSGitServer(t, GitHTTPBackend(t, root)).URL
}
