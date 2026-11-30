package workspace_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/workspace"
)

// stubGit puts a fake git first on PATH. It appends each argument it is run
// with, one per line, to the returned record file and exits non-zero, so no
// real git runs and nothing is contacted. The record file exists only once
// the stub has run.
func stubGit(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "record")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> '" + record + "'; done\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return record
}

// TestRefusesAHyphenLedURLBeforeGitRuns: git parses an argument beginning with
// a hyphen as an option, so such a URL is refused before any git process
// starts.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestRefusesAHyphenLedURLBeforeGitRuns(t *testing.T) {
	const want = "workspace: invalid repo URL: must not start with '-'"
	ctx := context.Background()

	cases := map[string]func() error{
		"EnsureRepo": func() error {
			_, err := workspace.EnsureRepo(ctx, "-acme", "", t.TempDir())
			return err
		},
		"ResolveDefaultBranch": func() error {
			_, err := workspace.ResolveDefaultBranch(ctx, "-acme", "")
			return err
		},
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			record := stubGit(t)
			err := call()
			if err == nil || err.Error() != want {
				t.Fatalf("%s error = %v, want %q", name, err, want)
			}
			if _, statErr := os.Stat(record); !os.IsNotExist(statErr) {
				t.Fatalf("git was run for a refused URL (record stat: %v)", statErr)
			}
		})
	}
}

// TestSeparatesTheURLFromOptions: every git command that takes the URL ends
// option parsing with "--" immediately before it.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestSeparatesTheURLFromOptions(t *testing.T) {
	const remote = "https://github.com/acme/widgets.git"
	ctx := context.Background()
	base := t.TempDir()
	dest := filepath.Join(base, "github-com-acme-widgets")

	cases := []struct {
		name string
		call func() error
		want []string
	}{
		{
			name: "EnsureRepo clone",
			call: func() error { _, err := workspace.EnsureRepo(ctx, remote, "", base); return err },
			want: []string{"clone", "--depth", "1", "--", remote, dest},
		},
		{
			name: "EnsureRepo clone of a branch",
			call: func() error { _, err := workspace.EnsureRepo(ctx, remote, "main", base); return err },
			want: []string{"clone", "--depth", "1", "--branch", "main", "--", remote, dest},
		},
		{
			name: "ResolveDefaultBranch",
			call: func() error { _, err := workspace.ResolveDefaultBranch(ctx, remote, ""); return err },
			want: []string{"ls-remote", "--symref", "--", remote, "HEAD"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := stubGit(t)
			if err := tc.call(); err == nil {
				t.Fatal("the stub git exits non-zero, but the call reported success")
			}
			raw, err := os.ReadFile(record)
			if err != nil {
				t.Fatalf("the stub git never ran: %v", err)
			}
			got := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
			if strings.Join(got, " ") != strings.Join(tc.want, " ") {
				t.Fatalf("git arguments\n got: %q\nwant: %q", got, tc.want)
			}
		})
	}
}
