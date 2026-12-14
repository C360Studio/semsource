package main

import (
	goast "go/ast"
	"os"
	"path/filepath"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

const judgeSrc = `package p

const X, Y = 1, 2

var L, R = X, Y

type N int

func conv() N { return N(1) }

func G[T any](v T) T { return v }

func gen() int { return G[int](1) }

var M = map[string]func(){}

func idx() { M["k"]() }

func two() { gen(); idx() }

type I interface{ Run() }

type A struct{}; type B struct{}

func (B) Run() {}
`

// TestJudgeRejectsWrongOwnersAndRoles: the oracle credits an edge only for a
// reference inside its source's own declaration with the edge's role, so the
// wrong edges review round 1 named (finding 7: L to Y, a conversion as a
// call) and their role and owner twins are rejected, and the right ones pass
// (finding 9), and implements needs the implementing type's own name.
// spec: code-call-graph / Go uses are type-checked at ingest where the toolchain can load the package
func TestJudgeRejectsWrongOwnersAndRoles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.go")
	if err := os.WriteFile(path, []byte(judgeSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	sf := (&files{}).get(path)
	if sf == nil {
		t.Fatal("fixture does not parse")
	}
	// refs is every reference to name, as gopls lists them.
	refs := func(name string) []loc {
		var out []loc
		goast.Inspect(sf.file, func(n goast.Node) bool {
			if id, ok := n.(*goast.Ident); ok && id.Name == name {
				p := sf.pos(id.Pos())
				out = append(out, loc{path, p.Line, p.Column})
			}
			return true
		})
		return out
	}
	ent := func(name string, kind ast.CodeEntityType, line int) entity {
		return entity{Name: name, Kind: string(kind), Start: line, End: line}
	}
	l, r := ent("L", ast.TypeVar, 5), ent("R", ast.TypeVar, 5)
	x, y := ent("X", ast.TypeConst, 3), ent("Y", ast.TypeConst, 3)
	n, g, m := ent("N", ast.TypeType, 7), ent("G", ast.TypeFunction, 11), ent("M", ast.TypeVar, 15)
	conv, gen, idx := ent("conv", ast.TypeFunction, 9), ent("gen", ast.TypeFunction, 13), ent("idx", ast.TypeFunction, 17)
	two := ent("two", ast.TypeFunction, 19)
	ta, tb := ent("A", ast.TypeStruct, 23), ent("B", ast.TypeStruct, 23)
	iface := ent("I", ast.TypeInterface, 21)
	// impls is where gopls lists I's implementations: B's name.
	impls := func() []loc {
		var out []loc
		goast.Inspect(sf.file, func(n goast.Node) bool {
			if ts, ok := n.(*goast.TypeSpec); ok && ts.Name.Name == "B" {
				p := sf.pos(ts.Name.Pos())
				out = append(out, loc{path, p.Line, p.Column})
			}
			return true
		})
		return out
	}

	for _, tc := range []struct {
		name     string
		src, tgt entity
		pred     string
		want     bool
	}{
		{"L uses X", l, x, ast.CodeUses, true},
		{"L uses Y (wrong owner)", l, y, ast.CodeUses, false},
		{"R uses Y", r, y, ast.CodeUses, true},
		{"R uses X (wrong owner)", r, x, ast.CodeUses, false},
		{"conv uses N", conv, n, ast.CodeUses, true},
		{"conv calls N (a conversion)", conv, n, ast.CodeCalls, false},
		{"gen calls G (an instantiation)", gen, g, ast.CodeCalls, true},
		{"gen uses G (wrong role)", gen, g, ast.CodeUses, false},
		{"idx uses M", idx, m, ast.CodeUses, true},
		{"idx calls M (indexing)", idx, m, ast.CodeCalls, false},
		{"two calls gen", two, gen, ast.CodeCalls, true},
		{"two calls conv (no reference)", two, conv, ast.CodeCalls, false},
	} {
		if got := judge(sf, path, tc.src, tc.tgt, tc.pred, refs(tc.tgt.Name)); got != tc.want {
			t.Errorf("%s: judge = %v, want %v", tc.name, got, tc.want)
		}
	}
	// Implements is credited to the implementing type's own name, not to
	// another type declared on its line (#716 review 2, finding 9).
	if !judge(sf, path, tb, iface, ast.CodeImplements, impls()) {
		t.Error("B implements I: judge = false, want true")
	}
	if judge(sf, path, ta, iface, ast.CodeImplements, impls()) {
		t.Error("A implements I (B's location on A's line): judge = true, want false")
	}
}
