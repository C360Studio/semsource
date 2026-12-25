//go:build integration

package git_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/c360studio/semsource/handler"
	githandler "github.com/c360studio/semsource/handler/git"
)

// headFixture is a repository whose branch main is at B, B's parent is A, and
// whose checkout is detached at A or attached to main@B.
type headFixture struct{ repo, main, a, b string }

// newHeadFixture builds a headFixture with the given ref storage format
// ("files" or "reftable"), skipping when this git cannot create it.
func newHeadFixture(t *testing.T, format string) headFixture {
	t.Helper()
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", "--ref-format="+format, dir).CombinedOutput(); err != nil {
		t.Skipf("git cannot create a %s repository: %v\n%s", format, err, out)
	}
	gitOut(t, dir, "config", "user.email", "test@example.com")
	gitOut(t, dir, "config", "user.name", "Test User")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitOut(t, dir, "add", ".")
	gitOut(t, dir, "commit", "-q", "-m", "A")
	addCommit(t, dir, "second.go", "B")
	return headFixture{
		repo: dir,
		main: gitOut(t, dir, "symbolic-ref", "--short", "HEAD"),
		a:    gitOut(t, dir, "rev-parse", "HEAD~1"),
		b:    gitOut(t, dir, "rev-parse", "HEAD"),
	}
}

// held returns the commit the checkout held with branch, failing on a pair
// it never held: only detached HEAD@A and main@B exist in a headFixture.
func (f headFixture) held(t *testing.T, what, branch, sha string) {
	t.Helper()
	// A governed branch carries an abbreviated SHA: compare it as a prefix.
	is := func(full string) bool { return len(sha) >= 7 && strings.HasPrefix(full, sha) }
	if (branch == "HEAD" && is(f.a)) || (branch == f.main && is(f.b)) {
		return
	}
	t.Errorf("%s = %s@%s, a pair the checkout never held (HEAD@%s or %s@%s)", what, branch, sha, f.a, f.main, f.b)
}

func (f headFixture) detach() error {
	return exec.Command("git", "-C", f.repo, "checkout", "-q", "--detach", f.a).Run()
}
func (f headFixture) attach() error {
	return exec.Command("git", "-C", f.repo, "checkout", "-q", f.main).Run()
}

// flipper is a head-read hook that switches the checkout on every call,
// alternating between attaching to main and detaching at A; it records the
// first switch that failed for the test goroutine to report.
type flipper struct {
	f        headFixture
	mu       sync.Mutex
	attached bool
	calls    int
	err      error
}

func (p *flipper) hook() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	var err error
	if p.attached {
		err = p.f.detach()
	} else {
		err = p.f.attach()
	}
	p.attached = !p.attached
	if err != nil && p.err == nil {
		p.err = err
	}
}

func (p *flipper) check(t *testing.T) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		t.Fatalf("checkout switch in the hook: %v", p.err)
	}
}

func setHeadReadHook(t *testing.T, f func()) {
	githandler.SetHeadReadHook(f)
	t.Cleanup(func() { githandler.SetHeadReadHook(nil) })
}

func seedHead(t *testing.T, repo string) ([]*handler.EntityState, githandler.Seed, error) {
	t.Helper()
	cfg := githandler.DefaultConfig()
	cfg.Authority = testAuthority("acme")
	return githandler.New(cfg).IngestSeed(context.Background(), &srcCfg{typ: "git", path: repo}, cfg.Authority)
}

// governedBranch returns the name and head SHA of the one governed branch
// state in states, failing unless there is exactly one.
func governedBranch(t *testing.T, states []*handler.EntityState) (name, head string) {
	t.Helper()
	n := 0
	for _, st := range states {
		nameTr := findPredicate(st.Triples, "source.git.branch-name")
		if nameTr == nil {
			continue
		}
		n++
		name = fmt.Sprint(nameTr.Object)
		if tr := findPredicate(st.Triples, "source.git.branch-head-sha"); tr != nil {
			head = fmt.Sprint(tr.Object)
		}
	}
	if n != 1 {
		t.Fatalf("states carry %d governed branch states, want one", n)
	}
	return name, head
}

// TestGitHandler_HeadReadIsOneObservation pins that a local checkout whose
// HEAD another process moves while a seed or poll reads it publishes a branch
// and commit it actually held together (#567). The hook switches the checkout
// between reading what HEAD holds and resolving its commit, the window from
// #558 review round 3. The held pairs are read from the fixture with git:
// detached HEAD@A, or main@B; HEAD@B and main@A never existed.
//
// spec: ingestion-readiness / A git source reports the commit and fetch its graph rests on
func TestGitHandler_HeadReadIsOneObservation(t *testing.T) {
	// The files backend reads HEAD once, so the pair is the one HEAD held
	// when it was read: these literals are exact.
	for _, tc := range []struct {
		name         string
		startDetach  bool
		wantDetached bool
	}{
		{name: "files: detached, reattached during the read", startDetach: true, wantDetached: true},
		{name: "files: attached, detached during the read", startDetach: false, wantDetached: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHeadFixture(t, "files")
			if tc.startDetach {
				if err := f.detach(); err != nil {
					t.Fatal(err)
				}
			}
			p := &flipper{f: f, attached: !tc.startDetach}
			setHeadReadHook(t, p.hook)
			states, s, err := seedHead(t, f.repo)
			p.check(t)
			if err != nil {
				t.Fatalf("IngestSeed: %v", err)
			}
			wantBranch, wantHead := f.main, f.b
			if tc.wantDetached {
				wantBranch, wantHead = "HEAD", f.a
			}
			if s.Branch != wantBranch || s.Head != wantHead {
				t.Fatalf("seed = %s@%s, want %s@%s", s.Branch, s.Head, wantBranch, wantHead)
			}
			if name, head := governedBranch(t, states); name != wantBranch || head == "" || !strings.HasPrefix(wantHead, head) {
				t.Errorf("governed branch = %s@%s, want %s@%s", name, head, wantBranch, wantHead)
			}
			if p.calls != 1 {
				t.Errorf("HEAD was read %d times, want once", p.calls)
			}
		})
	}

	// The reftable backend is read through git, a switch on every read
	// included: the seed either fails or publishes a pair the checkout held.
	t.Run("reftable: checkout switching on every read", func(t *testing.T) {
		f := newHeadFixture(t, "reftable")
		if err := f.detach(); err != nil {
			t.Fatal(err)
		}
		p := &flipper{f: f}
		setHeadReadHook(t, p.hook)
		states, s, err := seedHead(t, f.repo)
		p.check(t)
		if err == nil {
			f.held(t, "seed", s.Branch, s.Head)
			name, head := governedBranch(t, states)
			f.held(t, "governed branch", name, head)
		}
		if p.calls < 2 {
			t.Errorf("HEAD was read %d times through git, want the comparison of at least two reads", p.calls)
		}
	})

	t.Run("reftable: quiet checkout", func(t *testing.T) {
		f := newHeadFixture(t, "reftable")
		_, s, err := seedHead(t, f.repo)
		if err != nil {
			t.Fatalf("IngestSeed: %v", err)
		}
		if s.Branch != f.main || s.Head != f.b {
			t.Errorf("seed = %s@%s, want %s@%s", s.Branch, s.Head, f.main, f.b)
		}
	})

	// The poll shares the reader: every event it hands off while the
	// checkout switches during each read carries a held pair.
	t.Run("files: poll while the checkout switches during each read", func(t *testing.T) {
		f := newHeadFixture(t, "files")
		if err := f.detach(); err != nil {
			t.Fatal(err)
		}
		cfg := githandler.DefaultConfig()
		cfg.PollInterval = 50 * time.Millisecond
		cfg.Authority = testAuthority("acme")
		h := githandler.New(cfg)
		src := &srcCfg{typ: "git", path: f.repo, watch: true}
		_, seed, err := h.IngestSeed(context.Background(), src, cfg.Authority)
		if err != nil {
			t.Fatalf("IngestSeed: %v", err)
		}
		p := &flipper{f: f}
		setHeadReadHook(t, p.hook)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ch, err := h.WatchSeeded(ctx, src, seed)
		if err != nil {
			t.Fatalf("WatchSeeded: %v", err)
		}
		stopWatch(t, cancel, ch)
		seen := map[string]bool{}
		for i := range 4 {
			ev := nextEvent(ctx, t, ch)
			name, head := governedBranch(t, ev.EntityStates)
			want := f.b
			if name == "HEAD" {
				want = f.a
			}
			requireBranch(t, fmt.Sprintf("event %d", i), ev, name, want)
			f.held(t, fmt.Sprintf("event %d governed branch", i), name, head)
			seen[name] = true
		}
		p.check(t)
		if !seen["HEAD"] || !seen[f.main] {
			t.Errorf("events named branches %v, want both HEAD and %s", seen, f.main)
		}
	})
}
