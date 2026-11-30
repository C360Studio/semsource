package sourcespawn

import (
	"context"
	"os"
	"testing"

	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/internal/testutil"
)

// TestAdd_RefusesAGitURLInARefusedForm: the NATS and MCP add routes both reach
// Add. A git or repo source whose URL is not an accepted remote form is
// refused with VALIDATION_FAILED before anything is written or any git
// process starts (the stub git on PATH records every run).
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestAdd_RefusesAGitURLInARefusedForm(t *testing.T) {
	cases := []struct {
		name string
		src  config.SourceEntry
	}{
		{"git begins with a hyphen", config.SourceEntry{Type: "git", URL: "-acme"}},
		{"git without a scheme", config.SourceEntry{Type: "git", URL: "example.com/acme/widgets"}},
		{"git local path", config.SourceEntry{Type: "git", URL: "/srv/git/widgets.git"}},
		{"git plain http", config.SourceEntry{Type: "git", URL: "http://github.com/acme/widgets.git"}},
		{"repo begins with a hyphen", config.SourceEntry{Type: "repo", URL: "-acme"}},
		{"repo file scheme", config.SourceEntry{Type: "repo", URL: "file:///srv/git/widgets.git"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := testutil.StubGit(t)
			store := newFakeStore()
			_, err := Add(context.Background(), tc.src, store, Options{Org: "acme", WorkspaceDir: t.TempDir()})
			if CodeOf(err) != CodeValidationFailed {
				t.Fatalf("Add error = %v, want code %s", err, CodeValidationFailed)
			}
			if len(store.puts) != 0 {
				t.Fatalf("a refused add wrote %d component configurations", len(store.puts))
			}
			if _, statErr := os.Stat(record); !os.IsNotExist(statErr) {
				t.Fatalf("git was run for a refused URL (record stat: %v)", statErr)
			}
		})
	}
}
