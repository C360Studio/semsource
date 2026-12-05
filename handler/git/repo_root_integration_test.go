//go:build integration

package git_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	githandler "github.com/c360studio/semsource/handler/git"
)

// gitIn runs git in dir with a fixed identity and fails the test on error.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// physical resolves links in path, as git reports paths (macOS temp
// directories sit behind /var -> /private/var).
func physical(t *testing.T, path string) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func commitCount(t *testing.T, h *githandler.Handler, path string) (int, error) {
	t.Helper()
	states, err := h.IngestEntityStates(context.Background(), &srcCfg{typ: "git", path: path}, testAuthority("acme"))
	n := 0
	for _, s := range states {
		if findPredicate(s.Triples, "source.git.commit-sha") != nil {
			n++
		}
	}
	return n, err
}

// TestIngest_ReadsOnlyTheRepositoryRootedAtThePath: git searches the
// registered directory and then each parent for a repository, so a plain
// subdirectory used to ingest the enclosing repository's history (#507).
//
// spec: source-lifecycle / A git path source reads only the repository rooted at its registered directory
func TestIngest_ReadsOnlyTheRepositoryRootedAtThePath(t *testing.T) {
	top := t.TempDir()
	gitIn(t, top, "init", "-q", "-b", "main")
	gitIn(t, top, "commit", "-q", "--allow-empty", "-m", "private history")
	notes := filepath.Join(top, "notes")
	if err := os.Mkdir(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(top, link); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, top, "worktree", "add", "-q", "-b", "side", wt)

	h := githandler.New(githandler.DefaultConfig())

	n, err := commitCount(t, h, notes)
	if err == nil {
		t.Fatalf("ingest at a plain subdirectory succeeded with %d commits; want a refusal", n)
	}
	for _, want := range []string{notes, physical(t, top)} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal %q does not name %q", err, want)
		}
	}
	if n != 0 {
		t.Errorf("refused ingest produced %d commits, want 0", n)
	}

	for name, path := range map[string]string{"top level": top, "link to the top level": link, "linked worktree": wt} {
		n, err := commitCount(t, h, path)
		if err != nil {
			t.Errorf("%s: ingest refused: %v", name, err)
		}
		if n != 1 {
			t.Errorf("%s: %d commits, want 1", name, n)
		}
	}
}

// TestWatch_RefusesBeforeReadingHEAD: the poll reads HEAD itself and
// re-ingests only when the SHA changed, so the root check must come before
// that read. The outer repository's HEAD is the SHA the poll already holds
// (the inner directory is a clone of it), so a check made only on re-ingest
// would never run.
//
// spec: source-lifecycle / A git path source reads only the repository rooted at its registered directory
func TestWatch_RefusesBeforeReadingHEAD(t *testing.T) {
	outer := t.TempDir()
	gitIn(t, outer, "init", "-q", "-b", "main")
	gitIn(t, outer, "commit", "-q", "--allow-empty", "-m", "outer")
	sha := gitIn(t, outer, "rev-parse", "HEAD")
	inner := filepath.Join(outer, "inner")
	gitIn(t, outer, "clone", "-q", outer, inner)
	if got := gitIn(t, inner, "rev-parse", "HEAD"); got != sha {
		t.Fatalf("inner HEAD %s, want the outer's %s", got, sha)
	}

	refusals := make(chan slog.Record, 16)
	cfg := githandler.DefaultConfig()
	cfg.PollInterval = 20 * time.Millisecond
	cfg.Logger = slog.New(&recordSink{ch: refusals})
	cfg.Authority = testAuthority("acme")
	h := githandler.New(cfg)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ch, err := h.Watch(ctx, &srcCfg{typ: "git", path: inner, watch: true})
	if err != nil {
		t.Fatalf("Watch: %v", err)
	}
	stopWatch(t, cancel, ch)
	// A change event proves the poll holds a baseline and is ticking:
	// commit in the inner repository until one arrives (the baseline is
	// recorded asynchronously, so a commit made before it is no change).
	commit := time.NewTicker(100 * time.Millisecond)
	defer commit.Stop()
	for n := 0; ; n++ {
		select {
		case <-ch:
		case <-commit.C:
			gitIn(t, inner, "commit", "-q", "--allow-empty", "-m", fmt.Sprintf("inner %d", n))
			continue
		case <-ctx.Done():
			t.Fatal("timed out waiting for the poll's first change event")
		}
		break
	}
	commit.Stop()

	// The outer repository moves to the inner HEAD, the SHA the poll holds
	// once it has caught up, and the inner repository goes away.
	sha = gitIn(t, inner, "rev-parse", "HEAD")
	gitIn(t, outer, "fetch", "-q", inner, "main")
	gitIn(t, outer, "reset", "-q", "--hard", "FETCH_HEAD")
	if err := os.RemoveAll(filepath.Join(inner, ".git")); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, inner, "rev-parse", "HEAD"); got != sha {
		t.Fatalf("git at the inner directory now reads HEAD %s, want the SHA the poll holds %s", got, sha)
	}

	// A tick that read the inner HEAD just before the removal re-ingests and
	// is refused with that SHA, and events from before the removal may still
	// be buffered. Only the check before the HEAD read refuses without a SHA,
	// and only it can, because the enclosing HEAD equals the SHA held.
	var rec slog.Record
	for found := false; !found; {
		select {
		case <-ch: // built before the removal
		case rec = <-refusals:
			found = true
			rec.Attrs(func(a slog.Attr) bool {
				if a.Key == "new_sha" {
					found = false
				}
				return found
			})
		case <-ctx.Done():
			t.Fatal("timed out: the poll never refused the enclosing repository before reading HEAD")
		}
	}
	if h.WatchErrorCount() == 0 {
		t.Error("watch error count did not rise")
	}
	var text strings.Builder
	text.WriteString(rec.Message)
	rec.Attrs(func(a slog.Attr) bool {
		text.WriteString(" " + a.Key + "=" + a.Value.String())
		return true
	})
	for _, want := range []string{inner, physical(t, outer)} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("refusal log %q does not name %q", text.String(), want)
		}
	}
	if strings.Contains(text.String(), sha) || strings.Contains(text.String(), sha[:7]) {
		t.Errorf("refusal log %q discloses the enclosing HEAD %s", text.String(), sha)
	}
}

// recordSink forwards every WARN record whose error attribute names a
// refusal of the repository root.
type recordSink struct{ ch chan<- slog.Record }

func (s *recordSink) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelWarn }

func (s *recordSink) Handle(_ context.Context, rec slog.Record) error {
	refused := false
	rec.Attrs(func(a slog.Attr) bool {
		if a.Key == "error" && strings.Contains(a.Value.String(), "top level") {
			refused = true
			return false
		}
		return true
	})
	if refused {
		select {
		case s.ch <- rec.Clone():
		default:
		}
	}
	return nil
}

func (s *recordSink) WithAttrs([]slog.Attr) slog.Handler { return s }

func (s *recordSink) WithGroup(string) slog.Handler { return s }
