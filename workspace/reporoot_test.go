package workspace_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/c360studio/semsource/workspace"
)

// repoAt creates a repository with one commit at dir, whatever its name.
func repoAt(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "c")
	return dir
}

// TestRequireRepoRoot_ReadsPathsAsGitWritesThem: a directory name may end in
// a space or hold a newline. Git prints each path followed by one newline;
// trimming more, or splitting on newlines, names another directory, so a
// valid top level was refused and the allowlist could check a path git does
// not read (#507 review round 1).
//
// spec: source-lifecycle / A git path source reads only the repository rooted at its registered directory
func TestRequireRepoRoot_ReadsPathsAsGitWritesThem(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"widgets ", "wid\ngets"} {
		dir := repoAt(t, filepath.Join(base, name))
		if err := workspace.RequireRepoRoot(context.Background(), dir); err != nil {
			t.Errorf("RequireRepoRoot(%q) = %v, want nil", dir, err)
		}
		gitDir, commonDir, err := workspace.GitDirs(context.Background(), dir)
		if err != nil {
			t.Fatalf("GitDirs(%q) = %v", dir, err)
		}
		// base is already physical, so git's paths are base/name/.git.
		want := base + "/" + name + "/.git"
		if gitDir != want || commonDir != want {
			t.Errorf("GitDirs(%q) = %q, %q; want %q for both", dir, gitDir, commonDir, want)
		}
	}
}

// TestRequireRepoRoot_AcceptsARelativeTopLevel: the git source accepts a
// relative path and hands it to the handler unchanged, so "." at a
// repository's top level is that top level, and a relative subdirectory is
// still refused.
//
// spec: source-lifecycle / A git path source reads only the repository rooted at its registered directory
func TestRequireRepoRoot_AcceptsARelativeTopLevel(t *testing.T) {
	repo := repoAt(t, filepath.Join(t.TempDir(), "widgets"))
	if err := os.Mkdir(filepath.Join(repo, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	if err := workspace.RequireRepoRoot(context.Background(), "."); err != nil {
		t.Errorf(`RequireRepoRoot(".") at the top level = %v, want nil`, err)
	}
	if err := workspace.RequireRepoRoot(context.Background(), "notes"); !errors.Is(err, workspace.ErrNotRepoRoot) {
		t.Errorf(`RequireRepoRoot("notes") = %v, want ErrNotRepoRoot`, err)
	}
}

// TestDiscover_RefusesASubdirectory: branch discovery lists branches and
// worktrees at the configured path, and each worktree it adds is a top level
// of its own, so a check made only by the child source would pass. The
// watcher's every scan refuses a path that is not a top level and creates no
// worktree.
//
// spec: source-lifecycle / A git path source reads only the repository rooted at its registered directory
func TestDiscover_RefusesASubdirectory(t *testing.T) {
	repo := createTestRepo(t)
	gitIn(t, repo, "branch", "feature/a")
	notes := filepath.Join(repo, "notes")
	if err := os.Mkdir(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(t.TempDir(), "worktrees")
	bw := workspace.NewBranchWatcher(workspace.BranchWatcherConfig{RepoPath: notes, Patterns: []string{"feature/*"}, WorktreeBase: base})

	added, _, err := bw.Discover(context.Background())
	if !errors.Is(err, workspace.ErrNotRepoRoot) {
		t.Fatalf("Discover at a subdirectory = %v, want ErrNotRepoRoot", err)
	}
	if len(added) != 0 {
		t.Errorf("Discover added %d branches from the enclosing repository, want 0", len(added))
	}
	if _, err := os.Stat(base); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("worktree base %s exists (stat err %v); want no worktree created", base, err)
	}
}

// TestListSubmodules_RefusesASubdirectory: submodule discovery reads gitlinks
// from the index git finds, which for a subdirectory is the enclosing
// repository's. A directory without .gitmodules is still an empty inventory.
//
// spec: source-lifecycle / A git path source reads only the repository rooted at its registered directory
func TestListSubmodules_RefusesASubdirectory(t *testing.T) {
	repo := createTestRepo(t)
	notes := filepath.Join(repo, "notes")
	if err := os.Mkdir(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	if inv, err := workspace.ListSubmodules(context.Background(), notes); err != nil || len(inv.Submodules) != 0 {
		t.Errorf("ListSubmodules at a subdirectory without .gitmodules = %+v, %v; want empty, nil", inv, err)
	}
	if err := os.WriteFile(filepath.Join(notes, ".gitmodules"), []byte("[submodule \"lib\"]\n\tpath = lib\n\turl = ../lib\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.ListSubmodules(context.Background(), notes); !errors.Is(err, workspace.ErrNotRepoRoot) {
		t.Errorf("ListSubmodules at a subdirectory = %v, want ErrNotRepoRoot", err)
	}
	if _, err := workspace.ListSubmodules(context.Background(), repo); err != nil {
		t.Errorf("ListSubmodules at the top level = %v, want nil", err)
	}
}
