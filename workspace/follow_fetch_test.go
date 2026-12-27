package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/internal/testutil"
)

// TestFollowBranchFetch: only the lone mapping a --depth 1 clone generates for
// another head is moved to the checked-out branch; a mapping already on it, a
// wildcard, several mappings and other names are the operator's and kept.
//
// spec: source-discovery / Boot returns a remote multi-branch source's checkout to the default branch before discovery
func TestFollowBranchFetch(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	pinned := func(b string) string { return "+refs/heads/" + b + ":refs/remotes/origin/" + b }
	cases := []struct {
		name     string
		mappings []string
		want     []string
	}{
		{"a lone mapping of another head follows main", []string{pinned("feature/b")}, []string{pinned("main")}},
		{"a mapping already on main is kept", []string{pinned("main")}, []string{pinned("main")}},
		{"a wildcard is kept", []string{"+refs/heads/*:refs/remotes/origin/*"}, []string{"+refs/heads/*:refs/remotes/origin/*"}},
		{"several mappings are kept", []string{pinned("feature/b"), pinned("release")}, []string{pinned("feature/b"), pinned("release")}},
		{"a mapping to another name is kept", []string{"+refs/heads/feature/b:refs/remotes/origin/other"}, []string{"+refs/heads/feature/b:refs/remotes/origin/other"}},
		{"no mapping is left alone", nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := filepath.Join(t.TempDir(), "r")
			testutil.InitGitRepo(t, repo, "main")
			testutil.Git(t, repo, "remote", "add", "--no-fetch", "origin", "https://git.example.invalid/acme/app")
			testutil.Git(t, repo, "config", "--unset-all", "remote.origin.fetch")
			for _, m := range tc.mappings {
				testutil.Git(t, repo, "config", "--add", "remote.origin.fetch", m)
			}
			if err := FollowBranchFetch(context.Background(), repo, "main"); err != nil {
				t.Fatal(err)
			}
			got := fetchMappings(t, repo)
			if len(got) != len(tc.want) {
				t.Fatalf("mappings = %q; want %q", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("mappings = %q; want %q", got, tc.want)
				}
			}
		})
	}
}

func fetchMappings(t *testing.T, repo string) []string {
	t.Helper()
	out, err := gitOutput(context.Background(), repo, "config", "--get-all", "remote.origin.fetch")
	if err != nil || strings.TrimSpace(out) == "" {
		return nil // git config exits 1 when the key is unset
	}
	return strings.Split(strings.TrimSpace(out), "\n")
}
