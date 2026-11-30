package gitsource

import (
	"encoding/json"
	"testing"
)

// TestConfig_SubmodulesDecode pins the opt-out surface: absent means nil
// (materialization ON — silent absence is the failure mode), explicit false
// survives decode.
func TestConfig_SubmodulesDecode(t *testing.T) {
	var absent Config
	if err := json.Unmarshal([]byte(`{"org":"acme"}`), &absent); err != nil {
		t.Fatal(err)
	}
	if absent.Submodules != nil {
		t.Errorf("absent submodules decoded non-nil: %v", *absent.Submodules)
	}

	var off Config
	if err := json.Unmarshal([]byte(`{"org":"acme","submodules":false}`), &off); err != nil {
		t.Fatal(err)
	}
	if off.Submodules == nil || *off.Submodules {
		t.Errorf("submodules:false decoded as %v, want explicit false", off.Submodules)
	}
}

// TestConfig_ValidateRefusesARefusedGitURL: a retained component configuration
// reaches the component at boot without crossing SourceEntry.Validate, so the
// component refuses a repo_url that is not an accepted remote form itself.
//
// spec: runtime-configuration / A git source URL is validated before it reaches git
func TestConfig_ValidateRefusesARefusedGitURL(t *testing.T) {
	cfg := Config{Org: "acme", WorkspaceDir: t.TempDir(), RepoURL: "example.com/acme/widgets"}
	const want = "repo_url: git url has no scheme; " +
		"accepted forms are https://host/path, ssh://[user@]host/path and git@host:path; " +
		"a local repository is registered with path"
	if err := cfg.Validate(); err == nil || err.Error() != want {
		t.Fatalf("Validate error\n got: %v\nwant: %s", err, want)
	}

	cfg.RepoURL = "https://github.com/acme/widgets.git"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate(%q) = %v, want nil", cfg.RepoURL, err)
	}
}
