package golang

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// TestCheckAttributesEachUseToItsDeclarationAndRole: in a var spec naming two,
// each value belongs to its own name; a conversion and an indexed call are
// uses, not calls; a generic instantiation is a call; a use belongs to the
// declaration whose syntax holds it, not a shorter one on its line (#716
// review 1 and 2, finding 7).
// spec: code-call-graph / Go uses are type-checked at ingest where the toolchain can load the package
func TestCheckAttributesEachUseToItsDeclarationAndRole(t *testing.T) {
	needGo(t)
	root := writeModule(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.22\n",
		"p/p.go": `package p

const X, Y = 1, 2

var L, R = X, Y

type N int

func conv() N { return N(1) }

func G[T any](v T) T { return v }

func gen() int { return G[int](1) }

var M = map[string]func(){}

func idx() { M["k"]() }

func AA() {}; func BB() int { return X +
	1 }
`,
	})
	results := parseModule(t, root)
	if f := checkModule(t, root, results); len(f) != 0 {
		t.Fatalf("failures: %v", f)
	}
	id := func(kind ast.CodeEntityType, name string) string { return tcID(kind, name, "p/p.go") }
	x, y := id(ast.TypeConst, "X"), id(ast.TypeConst, "Y")
	n, g, m := id(ast.TypeType, "N"), id(ast.TypeFunction, "G"), id(ast.TypeVar, "M")
	get := func(kind ast.CodeEntityType, name string) *ast.CodeEntity {
		e := entityByID(results, id(kind, name))
		if e == nil {
			t.Fatalf("no entity %s %s", kind, name)
		}
		return e
	}

	if l := get(ast.TypeVar, "L"); !slices.Equal(l.Uses, []string{x}) {
		t.Errorf("L uses %v, want [X]", l.Uses)
	}
	if r := get(ast.TypeVar, "R"); !slices.Equal(r.Uses, []string{y}) {
		t.Errorf("R uses %v, want [Y]", r.Uses)
	}
	if c := get(ast.TypeFunction, "conv"); slices.Contains(c.Calls, n) || !slices.Contains(c.Uses, n) {
		t.Errorf("conv calls %v, uses %v; want N as a use, not a call", c.Calls, c.Uses)
	}
	if c := get(ast.TypeFunction, "gen"); !slices.Contains(c.Calls, g) {
		t.Errorf("gen calls %v, want the generic G", c.Calls)
	}
	if c := get(ast.TypeFunction, "idx"); slices.Contains(c.Calls, m) || !slices.Contains(c.Uses, m) {
		t.Errorf("idx calls %v, uses %v; want M as a use, not a call", c.Calls, c.Uses)
	}
	// A shorter declaration sharing the use's line does not take it from the
	// declaration the use sits in (#716 review 2, finding 7).
	if aa, bb := get(ast.TypeFunction, "AA"), get(ast.TypeFunction, "BB"); len(aa.Uses) != 0 || !slices.Equal(bb.Uses, []string{x}) {
		t.Errorf("AA uses %v, BB uses %v; want none, then [X]", aa.Uses, bb.Uses)
	}
}

// TestCheckImplementsAcrossUnimportedPackages: an implementer and an interface
// in two packages of one load that do not import each other are linked (D2:
// every interface in the loaded packages; #716 review 1, finding 8).
// spec: code-call-graph / Go uses are type-checked at ingest where the toolchain can load the package
func TestCheckImplementsAcrossUnimportedPackages(t *testing.T) {
	needGo(t)
	root := writeModule(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.22\n",
		"a/a.go": "package a\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		"b/b.go": "package b\n\ntype I interface{ Run() }\n",
	})
	results := parseModule(t, root)
	if f := checkModule(t, root, results); len(f) != 0 {
		t.Fatalf("failures: %v", f)
	}
	tt := entityByID(results, tcID(ast.TypeStruct, "T", "a/a.go"))
	if tt == nil || !slices.Contains(tt.Implements, tcID(ast.TypeInterface, "I", "b/b.go")) {
		t.Fatalf("T = %+v; want it to implement b.I", tt)
	}
}

// TestCheckAdmissionMatchesTheHandResolver: a nested module the caller
// replaces with its own directory stays the external marker, and a module
// replaced outside the root never maps to a registered peer at its path,
// exactly as the hand resolver decides (code-call-graph: A nested module the
// caller replaces with its own directory stays unresolved; #716 review 1,
// finding 2).
// spec: code-call-graph / Checked Go edges target only indexed declarations
func TestCheckAdmissionMatchesTheHandResolver(t *testing.T) {
	needGo(t)
	parent := t.TempDir()
	root := filepath.Join(parent, "one")
	files := map[string]string{
		"one/go.mod": "module example.org/one\n\ngo 1.22\n\nrequire (\n\texample.org/one/api v0.0.0\n\texample.org/eng v0.0.0\n)\n\n" +
			"replace example.org/one/api => ./api\n\nreplace example.org/eng => ../eng\n",
		"one/api/go.mod": "module example.org/one/api\n\ngo 1.22\n",
		"one/api/api.go": "package api\n\nfunc Run() {}\n",
		"one/c.go":       "package one\n\nimport (\n\t\"example.org/eng\"\n\t\"example.org/one/api\"\n)\n\nfunc C() { api.Run(); eng.Run() }\n",
		"eng/go.mod":     "module example.org/eng\n\ngo 1.22\n",
		"eng/eng.go":     "package eng\n\nfunc Run() {}\n",
	}
	for rel, src := range files {
		abs := filepath.Join(parent, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const peerRun = "acme.peer.other.golang.function.eng-go-Run"
	p := NewParser(testAuthority("acme"), "proj", root)
	p.SetPeers(func(path string) *PeerPackage {
		if path == "example.org/eng" {
			return &PeerPackage{Name: "eng", Funcs: map[string]PeerFunc{"Run": {ID: peerRun}}}
		}
		return nil
	}, "example.org/one")
	var results []*ast.ParseResult
	for _, rel := range []string{"api/api.go", "c.go"} {
		res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		results = append(results, res)
	}
	cfg := CheckConfig{Root: root, Admission: p.Admission(),
		Loads: []CheckLoad{{Dir: root, Pattern: "./..."}, {Dir: filepath.Join(root, "api"), Pattern: "./..."}}}
	if f := Check(context.Background(), cfg, results); len(f) != 0 {
		t.Fatalf("failures: %v", f)
	}
	c := entityByID(results, tcID(ast.TypeFunction, "C", "c.go"))
	apiRun := tcID(ast.TypeFunction, "Run", "api/api.go")
	if c == nil || slices.Contains(c.Calls, apiRun) || slices.Contains(c.Calls, peerRun) ||
		!slices.Contains(c.Calls, "external:example.org/one/api.Run") || c.Provider != ast.ProviderChecked {
		t.Fatalf("C = %+v; want the api marker, no api/api.go Run, no peer Run, provider checked", c)
	}
	if slices.Contains(c.Uses, apiRun) || slices.Contains(c.Uses, peerRun) {
		t.Fatalf("C uses %v; want neither withheld target", c.Uses)
	}
}
