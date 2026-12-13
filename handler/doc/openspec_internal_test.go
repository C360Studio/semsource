package doc

import (
	"path/filepath"
	"testing"
)

// TestInOpenSpecChanges pins the watch filter's boundary with literal cases:
// the changes tree and everything under it, never a sibling that shares the
// prefix, the specs tree, or an openspec directory below the root.
//
// spec: retrieval-ranking / Canonical docs outrank archived planning artifacts
func TestInOpenSpecChanges(t *testing.T) {
	root := filepath.FromSlash("/repo")
	for rel, want := range map[string]bool{
		"openspec/changes":                           true,
		"openspec/changes/c/proposal.md":             true,
		"openspec/changes/archive/2026-01-01-x/a.md": true,
		"openspec/changesets/a.md":                   false,
		"openspec/specs/cap/spec.md":                 false,
		"openspec/config.yaml":                       false,
		"sub/openspec/changes/c/proposal.md":         false,
		"README.md":                                  false,
	} {
		if got := inOpenSpecChanges(root, filepath.Join(root, filepath.FromSlash(rel))); got != want {
			t.Errorf("inOpenSpecChanges(%q) = %v, want %v", rel, got, want)
		}
	}
}
