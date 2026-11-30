package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExpandRepoSources_RefusesASubdirectoryBeforeDiscovery: a multi-branch
// repo source at a plain subdirectory would list the enclosing repository's
// branches and add a worktree per match; each worktree is a top level of its
// own, so the child sources' check would pass and ingest the enclosing
// history. Expansion refuses before discovery and emits no branch children
// (#507 review round 1).
//
// spec: source-lifecycle / A git path source reads only the repository rooted at its registered directory
func TestExpandRepoSources_RefusesASubdirectoryBeforeDiscovery(t *testing.T) {
	repo := gitRepoWithBranches(t, "feature/a")
	notes := filepath.Join(repo, "notes")
	if err := os.Mkdir(notes, 0o755); err != nil {
		t.Fatal(err)
	}

	res, err := ExpandRepoSources(context.Background(),
		[]SourceEntry{{Type: "repo", Path: notes, Branches: []string{"feature/*"}}}, t.TempDir())
	if err != nil {
		t.Fatalf("expansion failed boot: %v", err)
	}
	st := res.Discovery[0]
	if st.State != DiscoveryListingFailed || !strings.Contains(st.Error, "is not a repository's top level") {
		t.Errorf("discovery state %+v; want listing_failed naming the top level", st)
	}
	if len(res.Sources) != 0 || len(res.Watchers[0].Entries) != 0 {
		t.Errorf("expansion emitted %d sources and %d watcher entries; want none", len(res.Sources), len(res.Watchers[0].Entries))
	}
	if _, err := os.Stat(filepath.Join(repo, ".semsource-worktrees")); !os.IsNotExist(err) {
		t.Errorf("a worktree directory was created beside the subdirectory (stat err %v)", err)
	}
}
