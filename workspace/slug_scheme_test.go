package workspace_test

import (
	"testing"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/workspace"
)

// TestSystemSlugIsUnchangedByTheScheme: an operator whose git url had no scheme
// adds https:// to load it again, and both slug functions that feed entity IDs
// and the clone directory drop the scheme, so no entity ID or clone path moves.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestSystemSlugIsUnchangedByTheScheme(t *testing.T) {
	const want = "github-com-acme-gcs"
	for _, u := range []string{"https://github.com/acme/gcs", "github.com/acme/gcs"} {
		if got := entityid.SystemSlug(u); got != want {
			t.Errorf("entityid.SystemSlug(%q) = %q, want %q", u, got, want)
		}
		if got := workspace.URLToSlug(u); got != want {
			t.Errorf("workspace.URLToSlug(%q) = %q, want %q", u, got, want)
		}
	}
}
