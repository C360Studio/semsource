package workspace

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// ErrNotRepoRoot marks a directory that git resolves to a repository rooted
// somewhere else: git searches the directory and then each parent, so a plain
// subdirectory would read the enclosing repository's history (#507).
var ErrNotRepoRoot = errors.New("not a repository's top level")

// RequireRepoRoot errors unless dir, links resolved, is the top level of the
// repository git finds there. A mismatch wraps ErrNotRepoRoot and names both
// directories; nothing else of the repository is read.
func RequireRepoRoot(ctx context.Context, dir string) error {
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("git source %s: %w", dir, err)
	}
	out, err := gitOutput(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("git source %s is not a git repository's top level: %w", dir, err)
	}
	top := strings.TrimSpace(out)
	got, err := filepath.EvalSymlinks(top)
	if err != nil {
		got = top
	}
	if got != want {
		return fmt.Errorf("git source %s is %w: git finds the repository rooted at %s; register that directory, or make %s a repository of its own",
			dir, ErrNotRepoRoot, top, dir)
	}
	return nil
}

// GitDirs returns the git directory and the common directory git reads for
// dir, each with links resolved, so a caller can check where history lives:
// a .git file, a linked .git directory or a commondir file can each place it
// outside dir.
func GitDirs(ctx context.Context, dir string) (gitDir, commonDir string, err error) {
	out, err := gitOutput(ctx, dir, "rev-parse", "--path-format=absolute", "--absolute-git-dir", "--git-common-dir")
	if err != nil {
		return "", "", fmt.Errorf("git source %s: %w", dir, err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		return "", "", fmt.Errorf("git source %s: unexpected rev-parse output %q", dir, out)
	}
	resolved := make([]string, 2)
	for i, p := range lines {
		r, err := filepath.EvalSymlinks(strings.TrimSpace(p))
		if err != nil {
			return "", "", fmt.Errorf("git source %s: git data at %s cannot be resolved: %w", dir, p, err)
		}
		resolved[i] = r
	}
	return resolved[0], resolved[1], nil
}

// gitOutput runs git in dir and returns stdout; a failure carries git's
// stderr, which says why ("not a git repository", a missing gitdir).
func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), nil
}
