package golang

import (
	"context"
	goast "go/ast"
	goparser "go/parser"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// ifaceID is the oracle for an interface definition's entity ID: its name,
// built against the file declaring it, with the `interface` kind segment.
func ifaceID(name, file string) string {
	return ast.NewCodeEntity(testAuthority("acme"), "golang", "proj", ast.TypeInterface, name, file).ID
}

// typeDefID is the oracle for a type definition's entity ID of the given kind.
func typeDefID(kind ast.CodeEntityType, name, file string) string {
	return ast.NewCodeEntity(testAuthority("acme"), "golang", "proj", kind, name, file).ID
}

// parseGoEntities parses every .go file of the fixture and returns all
// entities, including same-named ones in different files.
func parseGoEntities(t *testing.T, files map[string]string) []*ast.CodeEntity {
	t.Helper()
	root := t.TempDir()
	for rel, src := range files {
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := NewParser(testAuthority("acme"), "proj", root)
	var all []*ast.CodeEntity
	rels := make([]string, 0, len(files))
	for rel := range files {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	for _, rel := range rels {
		if !strings.HasSuffix(rel, ".go") {
			continue
		}
		res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		all = append(all, res.Entities...)
	}
	return all
}

// implementsPairs lists every implements edge of the fixture as
// "<type entity ID> -> <target ID>".
func implementsPairs(ents []*ast.CodeEntity) []string {
	var pairs []string
	for _, e := range ents {
		for _, target := range e.Implements {
			pairs = append(pairs, e.ID+" -> "+target)
		}
	}
	sort.Strings(pairs)
	return pairs
}

// TestGoParser_ImplementsSamePackage — value and pointer methods declared in
// sibling files, on a struct and on a non-struct named type, satisfy a
// same-package interface of explicitly declared methods; the edge byte-matches
// the interface's definition ID. Parameter names and grouping do not matter.
//
// spec: code-reference-resolution / Go types implement in-repo interfaces their declared methods satisfy
func TestGoParser_ImplementsSamePackage(t *testing.T) {
	ents := parseGoEntities(t, map[string]string{
		"go.mod":     "module example.com/app\n",
		"p/iface.go": "package p\ntype Store interface {\n\tGet(key string) []byte\n\tPut(key string, v []byte) error\n}\n",
		"p/mem.go":   "package p\ntype Mem struct{}\nfunc (m *Mem) Get(k string) []byte { return nil }\n",
		"p/put.go":   "package p\nfunc (Mem) Put(a string, b []byte) error { return nil }\n",
		"p/code.go": "package p\ntype Code int\n" +
			"func (Code) Get(string) []byte { return nil }\n" +
			"func (c Code) Put(k string, v []byte) error { return nil }\n",
	})
	store := ifaceID("Store", "p/iface.go")
	want := []string{
		typeDefID(ast.TypeType, "Code", "p/code.go") + " -> " + store,
		typeDefID(ast.TypeStruct, "Mem", "p/mem.go") + " -> " + store,
	}
	sort.Strings(want)
	if got := implementsPairs(ents); !slices.Equal(got, want) {
		t.Errorf("implements pairs =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestGoParser_ImplementsImportedInterface — #533's shape: a type in one
// package implements an interface of an in-repo package that ANOTHER file of
// its package imports. Signatures name an in-repo type through an aliased and
// an unaliased import, and a package whose declared name differs from its
// directory binds through that declared name.
//
// spec: code-reference-resolution / Go types implement in-repo interfaces their declared methods satisfy
func TestGoParser_ImplementsImportedInterface(t *testing.T) {
	ents := parseGoEntities(t, map[string]string{
		"go.mod":             "module example.com/app\n",
		"message/triple.go":  "package message\ntype Triple struct{}\n",
		"odddir/w.go":        "package odd\ntype W struct{}\n",
		"graph/graphable.go": "package graph\nimport \"example.com/app/message\"\ntype Graphable interface {\n\tEntityID() string\n\tTriples() []message.Triple\n}\n",
		"graph/sink.go":      "package graph\nimport \"example.com/app/odddir\"\ntype Sink interface { Take(w odd.W) }\n",
		"inference/hier.go":  "package inference\nimport \"example.com/app/graph\"\nfunc use(g graph.Graphable) {}\n",
		"inference/container.go": "package inference\nimport msg \"example.com/app/message\"\n" +
			"type ContainerEntity struct{}\n" +
			"func (e *ContainerEntity) EntityID() string { return \"\" }\n" +
			"func (e *ContainerEntity) Triples() []msg.Triple { return nil }\n",
		"lifecycle/emit.go": "package lifecycle\nimport \"example.com/app/graph\"\nvar _ graph.Graphable\n",
		"lifecycle/harness.go": "package lifecycle\nimport (\n\t\"example.com/app/message\"\n\t\"example.com/app/odddir\"\n)\n" +
			"type HarnessEntity struct{}\n" +
			"func (e HarnessEntity) EntityID() string { return \"\" }\n" +
			"func (e HarnessEntity) Triples() []message.Triple { return nil }\n" +
			"func (e HarnessEntity) Take(x odd.W) {}\n",
	})
	graphable := ifaceID("Graphable", "graph/graphable.go")
	want := []string{
		typeDefID(ast.TypeStruct, "ContainerEntity", "inference/container.go") + " -> " + graphable,
		typeDefID(ast.TypeStruct, "HarnessEntity", "lifecycle/harness.go") + " -> " + graphable,
		typeDefID(ast.TypeStruct, "HarnessEntity", "lifecycle/harness.go") + " -> " + ifaceID("Sink", "graph/sink.go"),
	}
	sort.Strings(want)
	if got := implementsPairs(ents); !slices.Equal(got, want) {
		t.Errorf("implements pairs =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestGoParser_ImplementsInert — every form the declarations cannot prove
// gives no edge. The fixture's only true, supported pair is Base -> Runner (the
// positive control that keeps this from passing vacuously); the exact edge set
// must be that one pair. Each other type below would be a false or unprovable
// edge if the matcher over-reached:
//   - HasOne lacks Two(); TakesInt, ArOne, ResNone differ in type, arity, result;
//   - Outer reaches Run() only by promotion;
//   - HideA's hide() is not b's unexported hide();
//   - T's seal() is not b.Sealed's seal() (the judge's sealed-interface case);
//   - MyInt meets a type-set interface; Comp names context.Context unaliased;
//   - PtrT, MapT, FnT, VarT use unsupported signature forms;
//   - Gen and GImpl involve generics; V's Vm() is a build variant;
//   - Dual and DualI are declared in t_linux.go and t_windows.go;
//   - c.Far is outside candidacy (package a never imports c); Empty has no methods.
//
// spec: code-reference-resolution / Go types implement in-repo interfaces their declared methods satisfy
func TestGoParser_ImplementsInert(t *testing.T) {
	ents := parseGoEntities(t, map[string]string{
		"go.mod":         "module example.com/app\n",
		"b/b.go":         "package b\ntype Sealed interface { seal() }\ntype Hidden interface { hide() }\n",
		"c/c.go":         "package c\ntype Far interface { One() }\n",
		"a/i_linux.go":   "package a\ntype DualI interface { Di() }\n",
		"a/i_windows.go": "package a\ntype DualI interface { Di() }\n",
		"a/t_linux.go":   "package a\ntype Dual struct{}\n",
		"a/t_windows.go": "package a\ntype Dual struct{}\n",
		"a/v_linux.go":   "package a\nfunc (V) Vm() {}\n",
		"a/v_windows.go": "package a\nfunc (V) Vm() {}\n",
		"a/a.go": "package a\nimport (\n\t\"context\"\n\t\"example.com/app/b\"\n)\n" +
			"type Two interface { One(); Two() }\ntype HasOne struct{}\nfunc (HasOne) One() {}\n" +
			"type TakesString interface { Do(s string) }\ntype TakesInt struct{}\nfunc (TakesInt) Do(i int) {}\n" +
			"type Arity interface { Ar(a, b string) }\ntype ArOne struct{}\nfunc (ArOne) Ar(a string) {}\n" +
			"type Res interface { R() error }\ntype ResNone struct{}\nfunc (ResNone) R() {}\n" +
			"type Runner interface { Run() }\ntype Base struct{}\nfunc (Base) Run() {}\ntype Outer struct{ Base }\n" +
			"type HideA struct{}\nfunc (HideA) hide() {}\n" +
			"type I interface { b.Sealed }\ntype T struct{}\nfunc (T) seal() {}\n" +
			"type Num interface { ~int; Get() }\ntype MyInt int\nfunc (MyInt) Get() {}\n" +
			"type Starter interface { Start(ctx context.Context) error }\ntype Comp struct{}\nfunc (Comp) Start(ctx context.Context) error { return nil }\n" +
			"type Box struct{}\n" +
			"type PtrI interface { P(x *Box) }\ntype PtrT struct{}\nfunc (PtrT) P(x *Box) {}\n" +
			"type MapI interface { M(m map[string]int) }\ntype MapT struct{}\nfunc (MapT) M(m map[string]int) {}\n" +
			"type FnI interface { F(f func()) }\ntype FnT struct{}\nfunc (FnT) F(f func()) {}\n" +
			"type VarI interface { Va(xs ...string) }\ntype VarT struct{}\nfunc (VarT) Va(xs ...string) {}\n" +
			"type Gen[X any] struct{}\nfunc (Gen[X]) Run() {}\n" +
			"type GenI[X any] interface { G() }\ntype GImpl struct{}\nfunc (GImpl) G() {}\n" +
			"type V struct{}\ntype VI interface { Vm() }\n" +
			"type DualUser struct{}\nfunc (DualUser) Di() {}\nfunc (Dual) Du() {}\ntype DuI interface { Du() }\n" +
			"type Empty interface{}\n",
	})
	want := []string{
		typeDefID(ast.TypeStruct, "Base", "a/a.go") + " -> " + ifaceID("Runner", "a/a.go"),
	}
	if got := implementsPairs(ents); !slices.Equal(got, want) {
		t.Errorf("implements pairs =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestGoParser_QualifiedTypeReferenceResolvesInRepo — a qualified type bound to
// an in-repo package with one unconstrained declaration of the name resolves to
// that definition, in a field, a var, an alias and an embed. Every uncertain
// case returns base's answer, written here as the literal string base produces:
// competing t_linux.go/t_windows.go declarations, an undeclared name, an
// external package.
//
// spec: code-reference-resolution / Go package-qualified type references resolve in-repo when certain
func TestGoParser_QualifiedTypeReferenceResolvesInRepo(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":               "module example.com/app\n",
		"natsclient/client.go": "package natsclient\ntype Client struct{}\ntype Iface interface{ X() }\n",
		"odddir/w.go":          "package odd\ntype W struct{}\n",
		"p/t_linux.go":         "package p\ntype T struct{}\n",
		"p/t_windows.go":       "package p\ntype T struct{}\n",
		"gw/gw.go": "package gw\nimport (\n\t\"time\"\n\t\"example.com/app/natsclient\"\n\t\"example.com/app/odddir\"\n\tpp \"example.com/app/p\"\n)\n" +
			"type Gateway struct {\n\tc *natsclient.Client\n\tt pp.T\n\td time.Duration\n\tm natsclient.Missing\n\tw []odd.W\n}\n" +
			"type Emb struct{ natsclient.Iface }\n" +
			"var V natsclient.Client\n" +
			"type Alias = natsclient.Client\n",
	})
	client := typeDefID(ast.TypeStruct, "Client", "natsclient/client.go")
	gw := ents["Gateway"]
	if gw == nil {
		t.Fatal("missing Gateway")
	}
	wantRefs := []string{
		client,
		"external:example.com/app/p.T",
		"external:time.Duration",
		"external:example.com/app/natsclient.Missing",
		typeDefID(ast.TypeStruct, "W", "odddir/w.go"),
	}
	if !slices.Equal(gw.References, wantRefs) {
		t.Errorf("Gateway.References =\n%v\nwant\n%v", gw.References, wantRefs)
	}
	if e := ents["Emb"]; e == nil || !slices.Equal(e.Embeds, []string{ifaceID("Iface", "natsclient/client.go")}) {
		t.Errorf("Emb.Embeds = %v, want the Iface interface ID", e)
	}
	if v := ents["V"]; v == nil || !slices.Equal(v.References, []string{client}) {
		t.Errorf("V.References = %v, want [%s]", v, client)
	}
	if a := ents["Alias"]; a == nil || !slices.Equal(a.References, []string{client}) {
		t.Errorf("Alias.References = %v, want [%s]", a, client)
	}
}

// TestGoSignatureNormalization — typeKey's canonical form per supported
// written type, and the forms D4 leaves unsupported. Expected keys are
// literals; ok=false is the whole-signature abstention.
//
// spec: code-reference-resolution / Go types implement in-repo interfaces their declared methods satisfy
func TestGoSignatureNormalization(t *testing.T) {
	root := t.TempDir()
	for rel, src := range map[string]string{
		"go.mod":         "module example.com/app\n",
		"p/p.go":         "package p\ntype Local struct{}\ntype error struct{}\n",
		"p/v_linux.go":   "package p\ntype Variant struct{}\n",
		"p/v_windows.go": "package p\ntype Variant struct{}\n",
		"q/q.go":         "package q\ntype Remote struct{}\n",
		"r/r.go":         "package rname\ntype R struct{}\n",
	} {
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := NewParser(testAuthority("acme"), "proj", root)
	imports := []goImport{
		{path: "example.com/app/q"},
		{name: "rr", path: "example.com/app/r"},
		{path: "example.com/app/r"},
		{path: "context"},
		{name: "yaml", path: "gopkg.in/yaml.v3"},
	}
	cases := []struct {
		src  string
		want string // "" = unsupported
	}{
		{"Local", "dir:p.Local"},
		{"string", "string"},
		{"any", "any"},
		{"error", "dir:p.error"}, // the package's own type shadows the predeclared name
		{"Variant", ""},          // competing build-variant declarations
		{"Unknown", ""},
		{"q.Remote", "dir:q.Remote"},
		{"rr.R", "dir:r.R"},
		{"rname.R", "dir:r.R"}, // unaliased in-repo import binds its declared name
		{"q.Missing", ""},
		{"context.Context", ""}, // unaliased external import never binds
		{"yaml.Node", "path:gopkg.in/yaml.v3.Node"},
		{"[]string", "[]string"},
		{"[]q.Remote", "[]dir:q.Remote"},
		{"[][]string", ""},
		{"[4]string", ""},
		{"*Local", ""},
		{"map[string]int", ""},
		{"func()", ""},
		{"chan int", ""},
		{"interface{}", ""},
		{"struct{}", ""},
	}
	for _, c := range cases {
		expr, err := goparser.ParseExpr(c.src)
		if err != nil {
			t.Fatalf("parse %q: %v", c.src, err)
		}
		got, ok := p.typeKey(expr, imports, "p/p.go", keyRules{})
		if c.want == "" {
			if ok {
				t.Errorf("typeKey(%s) = %q, want unsupported", c.src, got)
			}
			continue
		}
		if !ok || got != c.want {
			t.Errorf("typeKey(%s) = %q,%v, want %q", c.src, got, ok, c.want)
		}
	}

	// Signatures: names dropped, grouped params counted, variadics refused.
	sig := func(src string) (string, bool) {
		t.Helper()
		expr, err := goparser.ParseExpr(src)
		if err != nil {
			t.Fatalf("parse %q: %v", src, err)
		}
		return p.signatureKey(expr.(*goast.FuncType), imports, "p/p.go", keyRules{})
	}
	if got, ok := sig("func(a, b string, c []Local) (int, error)"); !ok || got != "(string,string,[]dir:p.Local,)(int,dir:p.error,)" {
		t.Errorf("signatureKey = %q,%v", got, ok)
	}
	if got, ok := sig("func(xs ...string)"); ok {
		t.Errorf("variadic signatureKey = %q, want unsupported", got)
	}
}

// TestGoParser_ImplementsBlankInterfaceSkipped — review round 1, finding 2:
// `type _ interface{ Run() }` binds nothing and is never published, so it is
// no candidate. The exact pair set is T -> Runner, and every endpoint is a
// published entity.
//
// spec: code-reference-resolution / Go types implement in-repo interfaces their declared methods satisfy
func TestGoParser_ImplementsBlankInterfaceSkipped(t *testing.T) {
	ents := parseGoEntities(t, map[string]string{
		"go.mod": "module example.com/app\n",
		"p/p.go": "package p\ntype _ interface{ Run() }\ntype Runner interface{ Run() }\ntype T struct{}\nfunc (T) Run() {}\n",
	})
	want := []string{typeDefID(ast.TypeStruct, "T", "p/p.go") + " -> " + ifaceID("Runner", "p/p.go")}
	if got := implementsPairs(ents); !slices.Equal(got, want) {
		t.Errorf("implements pairs = %v, want %v", got, want)
	}
	published := make(map[string]bool)
	for _, e := range ents {
		published[e.ID] = true
	}
	for _, e := range ents {
		for _, target := range e.Implements {
			if !published[e.ID] || !published[target] {
				t.Errorf("edge %s -> %s names an unpublished endpoint", e.ID, target)
			}
		}
	}
}

// TestGoParser_ImplementsFileProbeCount — review round 1, finding 3: the
// source's file admission callback runs only for an interface a type
// satisfies, and once per defining file in a parse. A file of 64 structs with
// methods and no interface makes no call; the same structs with one
// satisfied interface in a sibling file make exactly one.
//
// spec: code-reference-resolution / Go types implement in-repo interfaces their declared methods satisfy
func TestGoParser_ImplementsFileProbeCount(t *testing.T) {
	var many strings.Builder
	many.WriteString("package p\n")
	for i := 0; i < 64; i++ {
		name := "S" + strings.Repeat("x", i)
		many.WriteString("type " + name + " struct{}\nfunc (" + name + ") M() {}\n")
	}
	for _, c := range []struct {
		name  string
		iface string
		want  int
	}{
		{"no interface", "package p\ntype NotIface struct{}\n", 0},
		{"one satisfied interface", "package p\ntype Mer interface{ M() }\n", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			for rel, src := range map[string]string{
				"go.mod": "module example.com/app\n", "p/many.go": many.String(), "p/i.go": c.iface,
			} {
				abs := filepath.Join(root, rel)
				if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			p := NewParser(testAuthority("acme"), "proj", root)
			calls := 0
			p.SetFileAdmission(func(string, int) bool { calls++; return true })
			res, err := p.ParseFile(context.Background(), filepath.Join(root, "p/many.go"))
			if err != nil {
				t.Fatal(err)
			}
			if calls != c.want {
				t.Errorf("file admission calls = %d, want %d", calls, c.want)
			}
			edges := 0
			for _, e := range res.Entities {
				edges += len(e.Implements)
			}
			if wantEdges := 64 * c.want; edges != wantEdges {
				t.Errorf("implements edges = %d, want %d", edges, wantEdges)
			}
		})
	}
}
