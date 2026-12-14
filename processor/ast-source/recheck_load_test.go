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

// TestModuleLoadsReadFieldOwnersBesideTheWildcard: a seed's load for each
// module names, beside "./...", every directory of that module whose parse
// holds a field entity, once, including one "./..." skips, so a seed and a
// watch re-check read the same field owners from source (judge ruling on #722
// review 3). A nested module's owners go to its own load.
// spec: code-call-graph / Checked Go edges target only indexed declarations
func TestModuleLoadsReadFieldOwnersBesideTheWildcard(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{".", "_services/api"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, d, "go.mod"), []byte("module example.com/x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	field := func(path string) *semsourceast.ParseResult {
		return &semsourceast.ParseResult{Path: path, Entities: []*semsourceast.CodeEntity{{Type: semsourceast.TypeField}}}
	}
	plain := func(path string) *semsourceast.ParseResult {
		return &semsourceast.ParseResult{Path: path, Entities: []*semsourceast.CodeEntity{{Type: semsourceast.TypeFunction}}}
	}
	loads := moduleLoads(root, []*semsourceast.ParseResult{
		field("config/a.go"), field("config/b.go"), field("testdata/fx/fx.go"), plain("util/u.go"),
		field("_services/api/config/c.go"), plain("_services/api/use/use.go"),
	})
	want := []golang.CheckLoad{
		{Dir: root, Pattern: "./...", Also: []string{"./config", "./testdata/fx"}},
		{Dir: filepath.Join(root, "_services/api"), Pattern: "./...", Also: []string{"./config"}},
	}
	if len(loads) != len(want) {
		t.Fatalf("loads = %+v, want %+v", loads, want)
	}
	for i := range want {
		if loads[i].Dir != want[i].Dir || loads[i].Pattern != want[i].Pattern || !slices.Equal(loads[i].Also, want[i].Also) {
			t.Errorf("load %d = %+v, want %+v", i, loads[i], want[i])
		}
	}
}
