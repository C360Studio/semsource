package git

import (
	"testing"
	"time"

	"github.com/c360studio/semsource/entityid"
)

// TestCommitIdentity_FullSHA: two commits whose SHAs share their first seven
// characters get two IDs, each ending in its full object name, on both builder
// paths. The short SHA stays a fact.
//
// spec: entity-identity-safety / Git commit entity IDs carry the full object name
func TestCommitIdentity_FullSHA(t *testing.T) {
	authority := entityid.Authority{Org: "acme", Platform: "test-platform"}
	tests := []struct {
		name, sha, wantID, wantShort string
	}{
		{
			name:      "sha1 a",
			sha:       "abc1234aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			wantID:    "acme.test-platform.repo.git.commit.abc1234aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			wantShort: "abc1234",
		},
		{
			name:      "sha1 b, same seven-character prefix",
			sha:       "abc1234bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			wantID:    "acme.test-platform.repo.git.commit.abc1234bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			wantShort: "abc1234",
		},
		{
			// A leading '0' is kept verbatim: the commit instance is the object
			// name itself, not its name-encoding.
			name:      "sha256 with a leading zero",
			sha:       "0fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
			wantID:    "acme.test-platform.repo.git.commit.0fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
			wantShort: "0ffffff",
		},
	}
	seen := make(map[string]string)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			typed := newCommitEntity(authority, tt.sha, "A <a@x.com>", "subject", "repo", time.Time{})
			if typed.ID != tt.wantID {
				t.Errorf("typed commit ID = %q, want %q", typed.ID, tt.wantID)
			}
			if typed.ShortSHA != tt.wantShort {
				t.Errorf("ShortSHA fact = %q, want %q", typed.ShortSHA, tt.wantShort)
			}
			raw := BuildCommitEntity(tt.sha, "A <a@x.com>", "subject", "repo")
			if raw.Instance != tt.sha {
				t.Errorf("RawEntity commit Instance = %q, want the full SHA %q", raw.Instance, tt.sha)
			}
			if prev, dup := seen[typed.ID]; dup {
				t.Errorf("commits %s and %s share ID %q", prev, tt.sha, typed.ID)
			}
			seen[typed.ID] = tt.sha
		})
	}
}
