package sourceallow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/config"
)

// gitRun runs git in dir with a fixed identity; the test skips without git.
func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in PATH")
	}
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
}

// newRepo creates a repository at dir with one commit.
func newRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "commit", "-q", "--allow-empty", "-m", "c")
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestEnforce_GitSourceHistoryStaysInsideTheRoots: a git or repo source
// added over HTTP or MCP is admitted only at a repository's top level whose
// git directory and common directory, links followed, both lie inside a
// root. Git searches parents for a repository and follows a .git file, a
// linked .git directory and a commondir file, so the registered directory
// alone cannot say where history is read from (#507).
//
// spec: source-lifecycle / A path-based registration is confined to the resolved source roots
func TestEnforce_GitSourceHistoryStaysInsideTheRoots(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	outside := filepath.Join(base, "outside")
	newRepo(t, outside)
	repo := filepath.Join(root, "repo")
	newRepo(t, repo)
	notes := filepath.Join(repo, "notes")
	if err := os.Mkdir(notes, 0o755); err != nil {
		t.Fatal(err)
	}

	// A .git file naming the outside repository's git directory.
	pointer := filepath.Join(root, "pointer")
	writeFile(t, filepath.Join(pointer, ".git"), "gitdir: "+filepath.Join(outside, ".git")+"\n")
	// A .git file naming a directory that does not exist.
	dangling := filepath.Join(root, "dangling")
	writeFile(t, filepath.Join(dangling, ".git"), "gitdir: "+filepath.Join(base, "missing", ".git")+"\n")
	// A .git file whose gitdir path passes through a link out of the root.
	if err := os.Symlink(outside, filepath.Join(root, "out-link")); err != nil {
		t.Fatal(err)
	}
	through := filepath.Join(root, "through")
	writeFile(t, filepath.Join(through, ".git"), "gitdir: "+filepath.Join(root, "out-link", ".git")+"\n")
	// A .git directory that is itself a link to the outside repository's.
	linkedDir := filepath.Join(root, "linked-dir")
	if err := os.Mkdir(linkedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, ".git"), filepath.Join(linkedDir, ".git")); err != nil {
		t.Fatal(err)
	}
	// A git directory inside the root whose commondir names the outside
	// repository: the git directory passes, the common directory fails.
	split := filepath.Join(root, "split")
	gitRun(t, outside, "worktree", "add", "-q", "-b", "split", split)
	admin := filepath.Join(root, "admin")
	if err := os.Rename(filepath.Join(outside, ".git", "worktrees", "split"), admin); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(admin, "commondir"), filepath.Join(outside, ".git")+"\n")
	writeFile(t, filepath.Join(split, ".git"), "gitdir: "+admin+"\n")
	// A linked worktree whose main checkout is inside the root.
	wt := filepath.Join(root, "wt")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "side", wt)

	// Names git prints with a trailing space or an embedded newline.
	spaced := filepath.Join(root, "widgets ")
	newRepo(t, spaced)
	broken := filepath.Join(root, "wid\ngets")
	newRepo(t, broken)

	physicalRepo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	outsideGit, err := filepath.EvalSymlinks(filepath.Join(outside, ".git"))
	if err != nil {
		t.Fatal(err)
	}

	roots := []string{root}
	cases := []struct {
		name string
		src  config.SourceEntry
		want []string // substrings of the refusal; nil admits
	}{
		{"git at a plain subdirectory", config.SourceEntry{Type: "git", Path: notes},
			[]string{notes, "is not a repository's top level", physicalRepo, "source_roots"}},
		{"repo at a plain subdirectory", config.SourceEntry{Type: "repo", Path: notes},
			[]string{notes, "is not a repository's top level", physicalRepo, "source_roots"}},
		{"ast at the same subdirectory", config.SourceEntry{Type: "ast", Path: notes, Language: "go"}, nil},
		{".git file naming a repository outside the root", config.SourceEntry{Type: "git", Path: pointer},
			[]string{pointer, outsideGit, "outside the allowlisted source_roots"}},
		{".git file naming a missing directory", config.SourceEntry{Type: "git", Path: dangling},
			[]string{dangling, "source_roots"}},
		{".git file through a link out of the root", config.SourceEntry{Type: "repo", Path: through},
			[]string{through, outsideGit, "outside the allowlisted source_roots"}},
		{".git directory that links outside the root", config.SourceEntry{Type: "git", Path: linkedDir},
			[]string{linkedDir, outsideGit, "outside the allowlisted source_roots"}},
		{"git directory inside, common directory outside", config.SourceEntry{Type: "git", Path: split},
			[]string{split, outsideGit, "outside the allowlisted source_roots"}},
		{"repository top level", config.SourceEntry{Type: "git", Path: repo}, nil},
		{"linked worktree of a repository inside the root", config.SourceEntry{Type: "repo", Path: wt}, nil},
		{"top level whose name ends in a space", config.SourceEntry{Type: "git", Path: spaced}, nil},
		{"top level whose name holds a newline", config.SourceEntry{Type: "repo", Path: broken}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Enforce(t.Context(), tc.src, roots)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("Enforce = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatal("Enforce admitted it, want a refusal")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("Enforce = %q, want it to contain %q", err, w)
				}
			}
		})
	}
}
