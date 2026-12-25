//go:build integration

package git_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/c360studio/semsource/handler"
	githandler "github.com/c360studio/semsource/handler/git"
)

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
		t.Fatalf("seed carries %d governed branch states, want one", n)
	}
	return name, head
}

// TestGitHandler_HeadReadIsOneObservation pins that a local checkout whose
// HEAD another process moves while the seed reads it publishes a branch and
// commit it actually held together (#567). The hook runs the checkout
// transition between reading what HEAD names and resolving its commit, the
// window from #558 review round 3. Expected pairs are literals of the fixture
// read with git itself: detached HEAD at A, or main at B.
//
// spec: ingestion-readiness / A git source reports the commit and fetch its graph rests on
func TestGitHandler_HeadReadIsOneObservation(t *testing.T) {
	setup := func(t *testing.T) (repo, mainBranch, a, b string) {
		t.Helper()
		repo = initTempRepo(t)
		addCommit(t, repo, "second.go", "second commit")
		mainBranch = gitOut(t, repo, "symbolic-ref", "--short", "HEAD")
		a = gitOut(t, repo, "rev-parse", "HEAD~1")
		b = gitOut(t, repo, "rev-parse", "HEAD")
		return repo, mainBranch, a, b
	}
	seed := func(t *testing.T, repo string) ([]*handler.EntityState, githandler.Seed, error) {
		t.Helper()
		cfg := githandler.DefaultConfig()
		cfg.Authority = testAuthority("acme")
		h := githandler.New(cfg)
		return h.IngestSeed(context.Background(), &srcCfg{typ: "git", path: repo}, cfg.Authority)
	}
	// once runs f on the hook's first call only.
	once := func(t *testing.T, f func()) {
		calls := 0
		githandler.SetHeadReadHook(func() {
			calls++
			if calls == 1 {
				f()
			}
		})
		t.Cleanup(func() { githandler.SetHeadReadHook(nil) })
	}
	cases := []struct {
		name string
		// start puts the checkout in its first state; move is the transition
		// run inside the first read.
		start, move func(t *testing.T, repo, mainBranch, a string)
		// wantDetached: the final state is detached at A, else main at B.
		wantDetached bool
	}{
		{
			name:  "detached to attached",
			start: func(t *testing.T, repo, _, a string) { gitOut(t, repo, "checkout", "-q", "--detach", a) },
			move:  func(t *testing.T, repo, mainBranch, _ string) { gitOut(t, repo, "checkout", "-q", mainBranch) },
		},
		{
			name:         "attached to detached",
			start:        func(*testing.T, string, string, string) {},
			move:         func(t *testing.T, repo, _, a string) { gitOut(t, repo, "checkout", "-q", "--detach", a) },
			wantDetached: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, mainBranch, a, b := setup(t)
			tc.start(t, repo, mainBranch, a)
			once(t, func() { tc.move(t, repo, mainBranch, a) })
			states, s, err := seed(t, repo)
			if err != nil {
				t.Fatalf("IngestSeed: %v", err)
			}
			// The final state is the only pair a stable observation can
			// return; a mixed pair (HEAD@B or main@A) never existed.
			wantBranch, wantHead := mainBranch, b
			if tc.wantDetached {
				wantBranch, wantHead = "HEAD", a
			}
			if s.Branch != wantBranch || s.Head != wantHead {
				t.Fatalf("seed = %s@%s, want %s@%s (detached HEAD@%s and %s@%s are the observed states)",
					s.Branch, s.Head, wantBranch, wantHead, a, mainBranch, b)
			}
			name, head := governedBranch(t, states)
			if name != wantBranch || head == "" || !strings.HasPrefix(wantHead, head) {
				t.Errorf("governed branch = %s@%s, want %s@%s", name, head, wantBranch, wantHead)
			}
		})
	}

	t.Run("checkout changing on every read is refused", func(t *testing.T) {
		repo, mainBranch, a, _ := setup(t)
		detached := false
		githandler.SetHeadReadHook(func() {
			if detached {
				gitOut(t, repo, "checkout", "-q", mainBranch)
			} else {
				gitOut(t, repo, "checkout", "-q", "--detach", a)
			}
			detached = !detached
		})
		t.Cleanup(func() { githandler.SetHeadReadHook(nil) })
		if _, s, err := seed(t, repo); err == nil {
			t.Fatalf("IngestSeed = %s@%s, want an error for a checkout that never held still", s.Branch, s.Head)
		}
	})
}
