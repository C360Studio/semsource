package astsource

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	semsourceast "github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
)

// TestRecheckLoadReadsFieldOwnersFromSource: a watch re-check loads, beside
// the edited package, every package of its module that declares a field
// entity, so field uses match by real positions rather than export data's
// (go-field-entities D3; #722 review 1, finding 1). A package with only
// functions is not loaded.
// spec: code-call-graph / Checked Go edges target only indexed declarations
func TestRecheckLoadReadsFieldOwnersFromSource(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	decls := golang.DeclIndex{
		"config/config.go": {{Line: 3, Name: "Config", Type: semsourceast.TypeStruct},
			{Line: 3, NameLine: 3, Column: 20, Name: "SourceRoots", Type: semsourceast.TypeField}},
		"api/api.go":   {{Line: 3, Name: "Handler", Type: semsourceast.TypeInterface}},
		"util/util.go": {{Line: 3, Name: "Helper", Type: semsourceast.TypeFunction}},
		"use/use.go":   {{Line: 5, Name: "roots", Type: semsourceast.TypeFunction}},
	}
	l := recheckLoad(root, "use", decls)
	if l.Dir != root || l.Pattern != "./use" || !slices.Equal(l.Also, []string{"./api", "./config"}) {
		t.Errorf("load = %+v, want ./use with Also [./api ./config]", l)
	}
}
