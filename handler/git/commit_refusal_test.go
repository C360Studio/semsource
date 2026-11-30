package git_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/entityid"
	githandler "github.com/c360studio/semsource/handler/git"
)

// A commit whose full-SHA ID cannot fit is refused, never shortened. The
// repository's basename is 214 letters and no branch slug applies, so the
// system is those 214 letters. The ID prefix
// "acme.semsource-abcdef.<214>.git.commit." is 4+1+16+1+214+1+3+1+6+1 = 248
// bytes, and a 40-hex SHA makes 288, over the 256-byte limit. The branch
// "main" (248+4 = 252) and the author "a@x", encoded a_40x (248+5 = 253), fit,
// so the commit is the one refusal.
//
// spec: entity-identity-safety / Git commit entity IDs carry the full object name
func TestCommitWhoseFullSHAIDCannotFitIsRefused(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available in PATH")
	}
	name := strings.Repeat("r", 214)
	dir := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "main.go"}, {"commit", "-q", "-m", "initial commit"}} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=A", "-c", "user.email=a@x", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	authority := entityid.Authority{Org: "acme", Platform: "semsource-abcdef"}
	h := githandler.New(githandler.Config{Authority: authority})
	states, err := h.IngestEntityStates(context.Background(), &srcCfg{typ: "git", path: dir}, authority)
	if err != nil {
		t.Fatalf("IngestEntityStates: %v", err)
	}

	prefix := "acme.semsource-abcdef." + name + ".git."
	want := map[string]bool{prefix + "branch.main": true, prefix + "author.a_40x": true}
	for _, s := range states {
		if strings.Contains(s.ID, ".git.commit.") {
			t.Errorf("published commit %q (%d bytes); its full-SHA ID cannot fit", s.ID, len(s.ID))
		}
		if !want[s.ID] {
			t.Errorf("unexpected entity %q", s.ID)
		}
		delete(want, s.ID)
		for _, tr := range s.Triples {
			if strings.Contains(fmt.Sprint(tr.Object), ".git.commit.") {
				t.Errorf("%s names a commit: %s = %v", s.ID, tr.Predicate, tr.Object)
			}
		}
	}
	for id := range want {
		t.Errorf("missing entity %q", id)
	}
	if got := h.WatchErrorCount(); got != 1 {
		t.Errorf("WatchErrorCount = %d, want 1 (the refused commit)", got)
	}
}
