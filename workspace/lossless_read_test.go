package workspace_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/c360studio/semsource/workspace"
)

// TestListBranches_ReturnsNamesAsGitStoresThem: a branch name may end in
// whitespace git allows in a ref name, such as a no-break space (U+00A0);
// discovery matches, slugs and checks out the name it is given, so it must be
// the stored name, not a trimmed one that can name another branch.
//
// spec: source-discovery / Discovery takes effect at the boot that finds it
func TestListBranches_ReturnsNamesAsGitStoresThem(t *testing.T) {
	dir := createTestRepo(t)
	gitIn(t, dir, "branch", "zz ")

	got, err := workspace.ListBranches(context.Background(), dir)
	if err != nil {
		t.Fatalf("ListBranches: %v", err)
	}
	if want := []string{"main", "zz "}; !reflect.DeepEqual(got, want) {
		t.Errorf("ListBranches = %q, want %q", got, want)
	}
}

// TestListBranches_ReadsOnlyGitsStandardOutput: a warning git writes to
// standard error is not a branch.
//
// spec: source-discovery / Discovery takes effect at the boot that finds it
func TestListBranches_ReadsOnlyGitsStandardOutput(t *testing.T) {
	bin := t.TempDir()
	// rev-parse answers the top-level check that precedes the listing.
	script := "#!/bin/sh\nif [ \"$1\" = rev-parse ]; then pwd; exit 0; fi\n" +
		"printf 'warning: ignoring broken ref refs/heads/broken\\n' >&2\nprintf 'main\\n'\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	got, err := workspace.ListBranches(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("ListBranches: %v", err)
	}
	if want := []string{"main"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ListBranches = %q, want %q", got, want)
	}
}

// TestListWorktrees_ReadsAPathHoldingANewline: a worktree path may hold a
// newline, which git's line-oriented porcelain prints unquoted; the path
// discovery ingests for a branch must be that worktree, not the prefix before
// the newline.
//
// spec: source-discovery / Discovery takes effect at the boot that finds it
func TestListWorktrees_ReadsAPathHoldingANewline(t *testing.T) {
	dir := createTestRepo(t)
	gitIn(t, dir, "branch", "feature")
	wt := filepath.Join(t.TempDir(), "a\nb")
	gitIn(t, dir, "worktree", "add", wt, "feature")
	want, err := os.Stat(wt)
	if err != nil {
		t.Fatal(err)
	}

	worktrees, err := workspace.ListWorktrees(context.Background(), dir)
	if err != nil {
		t.Fatalf("ListWorktrees: %v", err)
	}
	for _, w := range worktrees {
		if w.Branch != "feature" {
			continue
		}
		got, err := os.Stat(w.Path)
		if err != nil || !os.SameFile(got, want) {
			t.Errorf("feature worktree path = %q (%v), want the worktree at %q", w.Path, err, wt)
		}
		return
	}
	t.Errorf("ListWorktrees = %+v, want a worktree on branch feature", worktrees)
}

// TestListSubmodules_ReadsDeclarationsAndPinsAsGitStoresThem: a submodule
// whose name holds a space is still declared, and a pin is read for the
// literal declared path even when git would quote it (non-ASCII) or a
// pathspec would read it as a pattern ("café[1]" beside "café1"). A dropped
// declaration is a silently missing tree; a wrong pin is a wrong version in
// the submodule's entity IDs.
//
// spec: git-submodule-ingestion / Unmaterialized submodule trees are loud
// spec: git-submodule-ingestion / Submodule entities carry the submodule's own identity
func TestListSubmodules_ReadsDeclarationsAndPinsAsGitStoresThem(t *testing.T) {
	dir := createTestRepo(t)
	gitmodules := "[submodule \"my lib\"]\n\tpath = my lib\n\turl = https://git.example.com/acme/lib.git\n" +
		"[submodule \"café[1]\"]\n\tpath = café[1]\n\turl = https://git.example.com/acme/cafe.git\n"
	if err := os.WriteFile(filepath.Join(dir, ".gitmodules"), []byte(gitmodules), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, pin := range []string{
		"160000,3333333333333333333333333333333333333333,my lib",
		"160000,1111111111111111111111111111111111111111,café[1]",
		"160000,2222222222222222222222222222222222222222,café1",
	} {
		gitIn(t, dir, "update-index", "--add", "--cacheinfo", pin)
	}

	inv, err := workspace.ListSubmodules(context.Background(), dir)
	if err != nil {
		t.Fatalf("ListSubmodules: %v", err)
	}
	want := []workspace.SubmoduleInfo{
		{Path: "my lib", URL: "https://git.example.com/acme/lib.git", ResolvedURL: "https://git.example.com/acme/lib.git",
			SHA: "3333333333333333333333333333333333333333", Depth: 1},
		{Path: "café[1]", URL: "https://git.example.com/acme/cafe.git", ResolvedURL: "https://git.example.com/acme/cafe.git",
			SHA: "1111111111111111111111111111111111111111", Depth: 1},
	}
	if !reflect.DeepEqual(inv.Submodules, want) {
		t.Errorf("ListSubmodules = %+v\nwant %+v", inv.Submodules, want)
	}
}
