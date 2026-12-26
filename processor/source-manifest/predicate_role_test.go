package sourcemanifest

import (
	"testing"

	source "github.com/c360studio/semsource/source/vocabulary"
)

// The config relationship predicates, the manifest's declares edge (#421)
// included, are reported as relationships, not metadata.
// spec: source-vocabulary-contract / Guaranteed relationships use entity-reference datatype
func TestConfigRelationshipPredicatesHaveTheRelationshipRole(t *testing.T) {
	for _, p := range []string{source.ConfigRequires, source.ConfigDepends, source.ConfigContains, source.ConfigDeclares} {
		if got := predicateRole(p); got != RoleRelationship {
			t.Errorf("predicateRole(%s) = %q, want %q", p, got, RoleRelationship)
		}
	}
}
