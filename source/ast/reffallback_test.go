package ast

import (
	"slices"
	"testing"
)

// TestCodeEntity_RestoreWithheldKeepsIndexAlignment — a fallback recorded
// after non-upgraded entries stays aligned with its own entry, and only an
// upgraded entry whose target is withheld is restored; a withheld target that
// was never upgraded is left as it is.
//
// spec: code-reference-resolution / Go package-qualified type references resolve in-repo when certain
func TestCodeEntity_RestoreWithheldKeepsIndexAlignment(t *testing.T) {
	e := &CodeEntity{}
	e.AppendRef(RefReferences, "local.A", "")
	e.AppendRef(RefReferences, "id.T", "external:m.T")
	e.AppendRef(RefReferences, "id.U", "u.U")
	e.AppendRef(RefParameters, "id.T", "external:m.T")
	e.AppendRef(RefParameters, "id.T", "external:m.T")
	e.AppendRef(RefEmbeds, "local.A", "")
	e.RestoreWithheld(map[string]bool{"id.T": true, "local.A": true})
	if want := []string{"local.A", "external:m.T", "id.U"}; !slices.Equal(e.References, want) {
		t.Errorf("References = %v, want %v", e.References, want)
	}
	if want := []string{"external:m.T", "external:m.T"}; !slices.Equal(e.Parameters, want) {
		t.Errorf("Parameters = %v, want %v", e.Parameters, want)
	}
	if want := []string{"local.A"}; !slices.Equal(e.Embeds, want) {
		t.Errorf("Embeds = %v, want %v", e.Embeds, want)
	}
	var plain CodeEntity
	plain.AppendRef(RefReturns, "x", "")
	if plain.RefFallbacks != nil {
		t.Error("an entity with no upgrade allocated fallbacks")
	}
}
