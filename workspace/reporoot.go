package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ErrNotRepoRoot marks a directory that git resolves to a repository rooted
// somewhere else: git searches the directory and then each parent, so a plain
// subdirectory would read the enclosing repository's history (#507).
var ErrNotRepoRoot = errors.New("not a repository's top level")

// RequireRepoRoot errors unless dir is the top level of the repository git
// finds there. The two are compared as directories (os.SameFile), so a
// relative dir, a link to the top level and a name git prints byte for byte
// all match. A confirmed mismatch (both directories exist and differ) wraps
// ErrNotRepoRoot and names both; nothing else of the repository is read.
func RequireRepoRoot(ctx context.Context, dir string) error {
	want, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("git source %s: %w", dir, err)
	}
	top, err := gitPath(ctx, dir, "--show-toplevel")
	if err != nil {
		return fmt.Errorf("git source %s is not a git repository's top level: %w", dir, err)
	}
	got, err := os.Stat(top)
	if err != nil {
		// Unconfirmed (the checkout may have moved mid-probe): a plain
		// error, never ErrNotRepoRoot, which retires discovered children.
		return fmt.Errorf("git source %s: git reports the top level %s, which cannot be read: %w", dir, top, err)
	}
	if !os.SameFile(want, got) {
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
	resolved := make([]string, 2)
	for i, flag := range []string{"--absolute-git-dir", "--git-common-dir"} {
		p, err := gitPath(ctx, dir, flag)
		if err != nil {
			return "", "", fmt.Errorf("git source %s: %w", dir, err)
		}
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			return "", "", fmt.Errorf("git source %s: git data at %s cannot be resolved: %w", dir, p, err)
		}
		resolved[i] = r
	}
	return resolved[0], resolved[1], nil
}

// gitPath asks git rev-parse for one absolute path. Git prints it raw and
// ends it with one newline; only that newline is removed, because a
// directory name may itself end in whitespace or hold a newline.
func gitPath(ctx context.Context, dir, flag string) (string, error) {
	out, err := gitOutput(ctx, dir, "rev-parse", "--path-format=absolute", flag)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(out, "\n"), nil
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
