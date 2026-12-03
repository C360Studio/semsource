//go:build integration

package git_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	githandler "github.com/c360studio/semsource/handler/git"
)

// remoteWatchConfig is a handler config for a URL-only source cloned into a
// fresh workspace, polling every 50 ms.
func remoteWatchConfig(t *testing.T) githandler.Config {
	t.Helper()
	cfg := githandler.DefaultConfig()
	cfg.PollInterval = 50 * time.Millisecond
	cfg.Authority = testAuthority("acme")
	cfg.WorkspaceDir = t.TempDir()
	return cfg
}

// gitHead returns the full HEAD SHA of repoDir.
func gitHead(t *testing.T, repoDir string) string {
	t.Helper()
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = repoDir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse HEAD in %s: %v", repoDir, err)
	}
	return strings.TrimSpace(string(out))
}

// TestGitHandler_Watch_RemoteSourceFollowsRemote: a source configured with
// only a URL must fetch on each poll, so a commit made upstream after the
// watch started reaches a change event (#540). Before the fix the poll read
// only the clone's HEAD, which never moved after Watch's one pull, and no
// event ever arrived. Watch clones synchronously and the clone moves only
// through a poll's fetch, so one upstream commit made after Watch returns
// is a change whatever the timing of the loop's baseline read.
//
// spec: typed-source-change-events / A remote git source follows its remote on every poll
func TestGitHandler_Watch_RemoteSourceFollowsRemote(t *testing.T) {
	upstream := initTempRepo(t)
	h := githandler.New(remoteWatchConfig(t))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ch, err := h.Watch(ctx, &srcCfg{typ: "git", url: upstream, watch: true})
	if err != nil {
		t.Fatalf("Watch() error = %v", err)
	}

	addCommit(t, upstream, "pushed.go", "commit pushed after the watch started")
	want := gitHead(t, upstream)

	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatal("watch channel closed before the upstream commit arrived")
			}
			for _, s := range ev.EntityStates {
				if tr := findPredicate(s.Triples, "source.git.commit-sha"); tr != nil && fmt.Sprint(tr.Object) == want {
					if n := h.WatchErrorCount(); n != 0 {
						t.Errorf("WatchErrorCount() = %d after clean fetches, want 0", n)
					}
					return
				}
			}
		case <-ctx.Done():
			t.Fatalf("timed out: no change event carried upstream commit %s", want)
		}
	}
}

// TestGitHandler_Watch_FailedFetchCountedAndWarnedOnce: when the remote
// cannot be fetched, every failed poll is counted and skipped, but the log
// carries one Warn on entry into failure and one Info on recovery, not a
// Warn per poll (runtime-telemetry). Three failures are observed through
// the counter; the upstream is moved away and back to fail and recover.
//
// spec: typed-source-change-events / A remote git source follows its remote on every poll
// spec: runtime-telemetry / Log severity is chosen by consequence, not by volume
func TestGitHandler_Watch_FailedFetchCountedAndWarnedOnce(t *testing.T) {
	upstream := initTempRepo(t)
	rec := newLevelRecorder()
	cfg := remoteWatchConfig(t)
	cfg.Logger = slog.New(rec)
	h := githandler.New(cfg)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ch, err := h.Watch(ctx, &srcCfg{typ: "git", url: upstream, watch: true})
	if err != nil {
		t.Fatalf("Watch() error = %v", err)
	}

	moved := upstream + "-moved"
	if err := os.Rename(upstream, moved); err != nil {
		t.Fatalf("move upstream away: %v", err)
	}

	check := time.NewTicker(20 * time.Millisecond)
	defer check.Stop()
	for h.WatchErrorCount() < 3 {
		select {
		case ev := <-ch:
			t.Fatalf("watch emitted an event (%d states) while its remote could not be fetched", len(ev.EntityStates))
		case <-check.C:
		case <-ctx.Done():
			t.Fatalf("timed out: WatchErrorCount() = %d, want at least 3 failed polls", h.WatchErrorCount())
		}
	}
	if warns := rec.messages(slog.LevelWarn); len(warns) != 1 || !strings.Contains(warns[0], "fetch from the remote failed") {
		t.Fatalf("Warn records after %d failed polls = %q, want exactly one naming the failing fetch", h.WatchErrorCount(), warns)
	}

	if err := os.Rename(moved, upstream); err != nil {
		t.Fatalf("restore upstream: %v", err)
	}
	select {
	case <-rec.recovered:
	case ev := <-ch:
		t.Fatalf("watch emitted an event (%d states) although upstream did not change", len(ev.EntityStates))
	case <-ctx.Done():
		t.Fatal("timed out waiting for the recovery Info after the remote was restored")
	}
	if warns := rec.messages(slog.LevelWarn); len(warns) != 1 {
		t.Errorf("Warn records after recovery = %q, want still exactly one", warns)
	}
	if infos := rec.messages(slog.LevelInfo); len(infos) != 1 || !strings.Contains(infos[0], "recovered") {
		t.Errorf("Info records after recovery = %q, want exactly one recovery", infos)
	}
}

// TestGitHandler_Watch_PathSourceDoesNotFetch: a source configured with a
// local path is moved by its owner, so its poll must not fetch. The path
// repository's origin points at a directory that does not exist: a poll
// that fetched would fail, count an error and skip, and the local commit
// would never produce an event.
//
// spec: typed-source-change-events / A remote git source follows its remote on every poll
func TestGitHandler_Watch_PathSourceDoesNotFetch(t *testing.T) {
	repoDir := initTempRepo(t)
	cmd := exec.Command("git", "remote", "add", "origin", repoDir+"-missing")
	cmd.Dir = repoDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git remote add: %v\n%s", err, out)
	}
	cfg := remoteWatchConfig(t)
	h := githandler.New(cfg)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ch, err := h.Watch(ctx, &srcCfg{typ: "git", path: repoDir, url: "https://github.com/acme/widgets.git", watch: true})
	if err != nil {
		t.Fatalf("Watch() error = %v", err)
	}

	// The baseline HEAD is read asynchronously, so commit until an event
	// arrives, as the other path-source watch tests do.
	commit := time.NewTicker(200 * time.Millisecond)
	defer commit.Stop()
	for n := 0; ; n++ {
		select {
		case <-ch:
			if got := h.WatchErrorCount(); got != 0 {
				t.Errorf("WatchErrorCount() = %d, want 0: a path source attempted a fetch", got)
			}
			return
		case <-commit.C:
			addCommit(t, repoDir, fmt.Sprintf("local-%d.go", n), "local commit")
		case <-ctx.Done():
			t.Fatalf("timed out waiting for a local commit's event (WatchErrorCount() = %d)", h.WatchErrorCount())
		}
	}
}

// levelRecorder is a slog.Handler that keeps every Info-or-above message and
// signals the first fetch recovery.
type levelRecorder struct {
	mu        sync.Mutex
	records   map[slog.Level][]string
	recovered chan struct{}
	once      sync.Once
}

func newLevelRecorder() *levelRecorder {
	return &levelRecorder{records: map[slog.Level][]string{}, recovered: make(chan struct{})}
}

func (r *levelRecorder) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelInfo }

func (r *levelRecorder) Handle(_ context.Context, rec slog.Record) error {
	r.mu.Lock()
	r.records[rec.Level] = append(r.records[rec.Level], rec.Message)
	r.mu.Unlock()
	if rec.Level == slog.LevelInfo && strings.Contains(rec.Message, "recovered") {
		r.once.Do(func() { close(r.recovered) })
	}
	return nil
}

func (r *levelRecorder) messages(l slog.Level) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.records[l]...)
}

func (r *levelRecorder) WithAttrs([]slog.Attr) slog.Handler { return r }

func (r *levelRecorder) WithGroup(string) slog.Handler { return r }
