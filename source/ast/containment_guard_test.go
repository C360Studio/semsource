package ast_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/source/ast"
)

// containmentFixtures hold, per parser, one file with members nested under a
// class, component or namespace, so the guard cannot pass on top-level
// declarations alone.
var containmentFixtures = []struct {
	lang, name, body string
	nested           bool // a member's declared parent is not the file
}{
	{"go", "a.go", "package a\n\ntype T struct{ X int }\n\nfunc (t T) M() {}\n\nfunc F() {}\n\nconst C = 1\n\nvar V = 2\n\ntype I interface{ M() }\n", false},
	{"java", "A.java", "package p;\npublic class A {\n  int f;\n  void m() {}\n  class Inner { void n() {} }\n  enum E { X }\n}\ninterface J { void k(); }\n", true},
	{"python", "a.py", "class A:\n    def m(self):\n        pass\n\ndef f():\n    pass\n\nX = 1\n", false},
	{"typescript", "a.ts", "export class A { f = 1; m() {} }\nexport function f() {}\nexport interface I { x: number }\nexport const c = () => 1\nexport enum E { X }\n", true},
	{"svelte", "a.svelte", "<script lang=\"ts\">\n  export let p = 1;\n  function f() {}\n  const g = () => 2;\n</script>\n<div>{p}</div>\n", true},
	{"c", "a.c", "struct S { int x; };\nint f(void) { return 0; }\nstatic int g;\n#define M 1\n", false},
	{"cpp", "a.cpp", "namespace n { class A { public: void m(); int x; }; void A::m() {} struct B {}; }\nint f() { return 1; }\n", false},
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestParsers_DeclaredParentListsChild(t *testing.T) {
	// The staleness pass reads a parent that does not list its declared child
	// as that child's removal (#458). So every entity a parser gives a parent
	// must be listed in that parent's contains, or a live symbol is marked.
	for _, fx := range containmentFixtures {
		t.Run(fx.lang, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, fx.name)
			if err := os.WriteFile(path, []byte(fx.body), 0o600); err != nil {
				t.Fatal(err)
			}
			p, err := ast.DefaultRegistry.CreateParser(fx.lang, entityid.Authority{Org: "acme", Platform: "test"}, "proj", dir)
			if err != nil {
				t.Fatalf("create %s parser: %v", fx.lang, err)
			}
			res, err := p.ParseFile(context.Background(), path)
			if err != nil {
				t.Fatalf("parse %s: %v", fx.name, err)
			}
			byID := make(map[string]*ast.CodeEntity, len(res.Entities))
			for _, e := range res.Entities {
				byID[e.ID] = e
			}
			var symbols, nested, unlinked int
			for _, e := range res.Entities {
				if e == res.FileEntity {
					continue
				}
				symbols++
				if e.ContainedBy == "" {
					unlinked++
					continue
				}
				parent := byID[e.ContainedBy]
				if parent == nil {
					t.Errorf("%s declares parent %s, which the parse does not emit", e.ID, e.ContainedBy)
					continue
				}
				if !slices.Contains(parent.Contains, e.ID) {
					t.Errorf("%s declares parent %s, which does not list it", e.ID, parent.ID)
				}
				if parent != res.FileEntity {
					nested++
				}
			}
			if symbols < 3 {
				t.Fatalf("fixture yielded %d symbols; the guard needs several", symbols)
			}
			if fx.nested && nested == 0 {
				t.Errorf("no member is nested under a non-file parent; the fixture no longer exercises nesting")
			}
			// C++ namespace and class members declare no parent (#595), so the
			// containment rule leaves them on the path rule. Every other parser
			// links every symbol.
			if fx.lang == "cpp" {
				if unlinked == 0 {
					t.Errorf("every C++ member now declares a parent: remove this exception and close #595")
				}
			} else if unlinked != 0 {
				t.Errorf("%d symbols declare no parent", unlinked)
			}
		})
	}
}
