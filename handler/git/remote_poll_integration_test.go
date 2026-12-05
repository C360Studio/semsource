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
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semsource/handler"
	githandler "github.com/c360studio/semsource/handler/git"
	"github.com/c360studio/semsource/workspace"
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
	stopWatch(t, cancel, ch)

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
	stopWatch(t, cancel, ch)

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
	stopWatch(t, cancel, ch)

	// The baseline HEAD is read asynchronously, so commit until an event
	// carrying one of these commits arrives, as the other path-source watch
	// tests do. A closed channel or an event without them is a failure.
	made := map[string]bool{}
	commit := time.NewTicker(200 * time.Millisecond)
	defer commit.Stop()
	for n := 0; ; n++ {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatal("watch channel closed before a local commit's event")
			}
			if !carriesCommit(ev.EntityStates, made) {
				t.Fatalf("watch event (%d states) carries none of the local commits %v", len(ev.EntityStates), made)
			}
			if got := h.WatchErrorCount(); got != 0 {
				t.Errorf("WatchErrorCount() = %d, want 0: a path source attempted a fetch", got)
			}
			return
		case <-commit.C:
			addCommit(t, repoDir, fmt.Sprintf("local-%d.go", n), "local commit")
			made[gitHead(t, repoDir)] = true
		case <-ctx.Done():
			t.Fatalf("timed out waiting for a local commit's event (WatchErrorCount() = %d)", h.WatchErrorCount())
		}
	}
}

// TestGitHandler_Watch_RemoteRewindOrDivergenceIsAFailedPoll: a checkout
// that cannot reach its remote's tip is a failed poll even when git exits 0.
// pull --ff-only succeeds when HEAD is ahead of a rewound remote, so without
// the tracking-tip check the graph kept a commit the remote no longer has and
// reported no error (#545 review round 1). For the default and an explicit
// branch, a forward update is published first (the control); then the
// remote rewinds to an ancestor, or diverges, and three failed polls are
// counted with one Warn and no event; restoring the tip logs one recovery.
//
// spec: typed-source-change-events / A remote git source follows its remote on every poll
// spec: runtime-telemetry / Log severity is chosen by consequence, not by volume
func TestGitHandler_Watch_RemoteRewindOrDivergenceIsAFailedPoll(t *testing.T) {
	for _, branch := range []string{"", "release"} {
		for _, kind := range []string{"rewind", "diverge"} {
			name := "default branch/" + kind
			if branch != "" {
				name = "explicit branch/" + kind
			}
			t.Run(name, func(t *testing.T) {
				upstream := initTempRepo(t)
				tracked := gitOut(t, upstream, "symbolic-ref", "--short", "HEAD")
				if branch != "" {
					gitOut(t, upstream, "branch", branch)
					tracked = branch
				}
				a := gitOut(t, upstream, "rev-parse", "refs/heads/"+tracked)

				rec := newLevelRecorder()
				cfg := remoteWatchConfig(t)
				cfg.Logger = slog.New(rec)
				h := githandler.New(cfg)
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				ch, err := h.Watch(ctx, &srcCfg{typ: "git", url: upstream, branch: branch, watch: true})
				if err != nil {
					t.Fatalf("Watch() error = %v", err)
				}
				stopWatch(t, cancel, ch)

				// Control: a forward update on the tracked branch is published.
				b := commitOnto(t, upstream, tracked, a, "forward")
				waitForCommit(ctx, t, ch, b)

				switch kind {
				case "rewind":
					gitOut(t, upstream, "update-ref", "refs/heads/"+tracked, a)
				case "diverge":
					commitOnto(t, upstream, tracked, a, "divergent")
				}
				base := h.WatchErrorCount()
				check := time.NewTicker(20 * time.Millisecond)
				defer check.Stop()
				for h.WatchErrorCount() < base+3 {
					select {
					case ev := <-ch:
						t.Fatalf("watch emitted an event (%d states) while the checkout could not reach the remote tip", len(ev.EntityStates))
					case <-check.C:
					case <-ctx.Done():
						t.Fatalf("timed out: WatchErrorCount() = %d, want at least %d", h.WatchErrorCount(), base+3)
					}
				}
				warns, errs := rec.messages(slog.LevelWarn), rec.warnErrors()
				if len(warns) != 1 || !strings.Contains(warns[0], "fetch from the remote failed") {
					t.Fatalf("Warn records after three failed polls = %q, want exactly one naming the failing fetch", warns)
				}
				if kind == "rewind" && !strings.Contains(errs[0], "is not the remote tip") {
					t.Errorf("rewind Warn error = %q, want the HEAD/tip mismatch", errs[0])
				}
				if got := gitOut(t, filepath.Join(cfg.WorkspaceDir, workspace.URLToSlug(upstream)), "rev-parse", "HEAD"); got != b {
					t.Errorf("checkout HEAD = %s after the mismatch, want it kept at %s", got, b)
				}

				// Recovery: the remote's tip is the checkout's HEAD again.
				gitOut(t, upstream, "update-ref", "refs/heads/"+tracked, b)
				select {
				case <-rec.recovered:
				case ev := <-ch:
					t.Fatalf("watch emitted an event (%d states) although HEAD did not move", len(ev.EntityStates))
				case <-ctx.Done():
					t.Fatal("timed out waiting for the recovery Info")
				}
				if infos := rec.messages(slog.LevelInfo); len(infos) != 1 || !strings.Contains(infos[0], "recovered") {
					t.Errorf("Info records after recovery = %q, want exactly one recovery", infos)
				}
				if warns := rec.messages(slog.LevelWarn); len(warns) != 1 {
					t.Errorf("Warn records after recovery = %q, want still exactly one", warns)
				}
			})
		}
	}
}

// gitOut runs git in dir and returns its trimmed stdout.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v in %s: %v", args, dir, err)
	}
	return strings.TrimSpace(string(out))
}

// commitOnto points branch at a new commit whose parent is parent (same
// tree, message msg) without touching the work tree, and returns its SHA.
func commitOnto(t *testing.T, repo, branch, parent, msg string) string {
	t.Helper()
	sha := gitOut(t, repo, "commit-tree", parent+"^{tree}", "-p", parent, "-m", msg)
	gitOut(t, repo, "update-ref", "refs/heads/"+branch, sha)
	return sha
}

// carriesCommit reports whether states hold a commit state whose SHA is in shas.
func carriesCommit(states []*handler.EntityState, shas map[string]bool) bool {
	for _, s := range states {
		if tr := findPredicate(s.Triples, "source.git.commit-sha"); tr != nil && shas[fmt.Sprint(tr.Object)] {
			return true
		}
	}
	return false
}

// waitForCommit reads events until one carries a commit state with SHA want.
// stopWatch registers a cleanup that cancels the watch and waits for ch to
// close, so the poll goroutine and the git subprocess it runs have exited
// before t.TempDir's RemoveAll runs: cleanups run last-registered first, and
// the test's directories were made before the watch started (#569). Call it
// once the watch has returned its channel.
func stopWatch(t *testing.T, cancel context.CancelFunc, ch <-chan handler.ChangeEvent) {
	t.Helper()
	if ch == nil {
		return
	}
	t.Cleanup(func() {
		cancel()
		timeout := time.NewTimer(10 * time.Second)
		defer timeout.Stop()
		for {
			select {
			case _, ok := <-ch:
				if !ok {
					return
				}
			case <-timeout.C:
				t.Error("watch channel still open 10s after cancel; its poll goroutine did not stop")
				return
			}
		}
	})
}

func waitForCommit(ctx context.Context, t *testing.T, ch <-chan handler.ChangeEvent, want string) {
	t.Helper()
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("watch channel closed before commit %s arrived", want)
			}
			if carriesCommit(ev.EntityStates, map[string]bool{want: true}) {
				return
			}
		case <-ctx.Done():
			t.Fatalf("timed out: no change event carried commit %s", want)
		}
	}
}

// levelRecorder is a slog.Handler that keeps every Info-or-above message and
// signals the first fetch recovery.
type levelRecorder struct {
	mu        sync.Mutex
	records   map[slog.Level][]string
	errs      []string // the "error" attribute of each Warn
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
	if rec.Level == slog.LevelWarn {
		var e string
		rec.Attrs(func(a slog.Attr) bool {
			if a.Key == "error" {
				e = a.Value.String()
				return false
			}
			return true
		})
		r.errs = append(r.errs, e)
	}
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

func (r *levelRecorder) warnErrors() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.errs...)
}

func (r *levelRecorder) WithAttrs([]slog.Attr) slog.Handler { return r }

func (r *levelRecorder) WithGroup(string) slog.Handler { return r }
