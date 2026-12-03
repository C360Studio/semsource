package config

import (
	"context"
	"testing"

	"github.com/c360studio/semsource/workspace"
)

// TestRepoExpansionForwardsPollInterval pins #540: poll_interval on a repo
// entry reaches every git child it expands into (single-branch, per-branch
// and the parent clone of a multi-branch source) and stays unset when the
// repo leaves it unset, so the spawn path's 60s default still applies.
//
// spec: typed-source-change-events / A repo source's poll interval governs its git child
func TestRepoExpansionForwardsPollInterval(t *testing.T) {
	expanders := map[string]func(t *testing.T, src SourceEntry) []SourceEntry{
		"single branch": func(t *testing.T, src SourceEntry) []SourceEntry {
			// Branch set so expansion never runs a live git ls-remote.
			src.Branch = "main"
			result, err := ExpandRepoSources(context.Background(), []SourceEntry{src}, t.TempDir())
			if err != nil {
				t.Fatalf("ExpandRepoSources: %v", err)
			}
			return result.Sources
		},
		"per branch": func(_ *testing.T, src SourceEntry) []SourceEntry {
			return expandBranchSources(src, workspace.BranchState{
				Branch: "scenario/a", Slug: "scenario-a", WorktreePath: "/tmp/wt/scenario-a",
			})
		},
		"parent clone": func(_ *testing.T, src SourceEntry) []SourceEntry {
			return []SourceEntry{ParentCloneEntry(src)}
		},
	}
	for name, expand := range expanders {
		for _, interval := range []string{"", "5m"} {
			src := SourceEntry{Type: "repo", URL: "https://github.com/example/repo", Language: "go", Watch: true, PollInterval: interval}
			var gits int
			for _, s := range expand(t, src) {
				if s.Type != "git" {
					continue
				}
				gits++
				if s.PollInterval != interval {
					t.Errorf("%s: git child poll_interval = %q, repo set %q", name, s.PollInterval, interval)
				}
			}
			if gits != 1 {
				t.Errorf("%s: expansion produced %d git children, want 1", name, gits)
			}
		}
	}
}
