package source_test

import (
	"strings"
	"testing"

	"github.com/c360studio/semengine/vocabulary"
	_ "github.com/c360studio/semsource/source/ast"
	_ "github.com/c360studio/semsource/source/vocabulary"
)

// TestPredicateIRIBase pins the exported IRI base (#444). The expected IRIs are
// literals, one per sub-path: a check built from the namespace constants would
// follow a wrong base.
//
// spec: openspec/specs/source-vocabulary-contract/spec.md#Requirement: The beta.148 migration vocabulary is canonical and complete
func TestPredicateIRIBase(t *testing.T) {
	for predicate, want := range map[string]string{
		"code.relationship.calls":    "https://w3id.org/c360/semsource/code/calls",
		"agentic.capability.name":    "https://w3id.org/c360/semsource/agentic/name",
		"source.config.file-path":    "https://w3id.org/c360/semsource/source/configFilePath",
		"semspec.convention.pattern": "https://w3id.org/c360/semsource/convention/pattern",
		"code.structure.belongs":     "http://purl.obolibrary.org/obo/BFO_0000176",
	} {
		meta := vocabulary.GetPredicateMetadata(predicate)
		if meta == nil {
			t.Errorf("predicate %q is not registered", predicate)
			continue
		}
		if meta.StandardIRI != want {
			t.Errorf("predicate %q: IRI = %q, want %q", predicate, meta.StandardIRI, want)
		}
	}

	for _, predicate := range vocabulary.ListRegisteredPredicates() {
		if iri := vocabulary.GetPredicateMetadata(predicate).StandardIRI; strings.Contains(iri, "semspec.dev") {
			t.Errorf("predicate %q still has the retired base: %q", predicate, iri)
		}
	}
}
