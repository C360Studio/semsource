package golang

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// funcID is the oracle for a package function definition's entity ID.
func funcID(name, file string) string {
	return ast.NewCodeEntity(testAuthority("acme"), "golang", "proj", ast.TypeFunction, name, file).ID
}

func callsOf(t *testing.T, ents map[string]*ast.CodeEntity, name string) []string {
	t.Helper()
	e := ents[name]
	if e == nil {
		t.Fatalf("missing %s", name)
	}
	return e.Calls
}

// TestGoParser_BuildVariantsGiveNoEdge — two platform files that each declare
// a method, or each declare the struct a chain walks, leave no single target:
// no edge, whichever file sorts first. A uniquely declared method still
// resolves (review round 1, finding 1).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_BuildVariantsGiveNoEdge(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"p/p_darwin.go": "//go:build darwin\n\npackage p\nfunc (System) Start() {}\ntype State struct{ Worker B }\n",
		"p/p_linux.go":  "//go:build linux\n\npackage p\nfunc (System) Start() {}\ntype State struct{ Worker A }\n",
		"p/common.go": "package p\ntype System struct{}\n" +
			"type A struct{}\nfunc (A) Hit() {}\ntype B struct{}\nfunc (B) Hit() {}\n" +
			"func Use(s System, st State) { s.Start(); st.Worker.Hit() }\n" +
			"func Control(a A) { a.Hit() }\n",
	})
	use := callsOf(t, ents, "Use")
	for _, wrong := range []string{
		methodID("System", "Start", "p/p_darwin.go"), methodID("System", "Start", "p/p_linux.go"),
		methodID("A", "Hit", "p/common.go"), methodID("B", "Hit", "p/common.go"),
	} {
		if slices.Contains(use, wrong) {
			t.Errorf("build-variant call picked %s: %v", wrong, use)
		}
	}
	if want := methodID("A", "Hit", "p/common.go"); !slices.Contains(callsOf(t, ents, "Control"), want) {
		t.Errorf("unique declaration lost its edge: want %s", want)
	}
}

// TestGoParser_ShadowedTypeNamesGiveNoEdge — a type declared inside a function,
// and a type of an external test package in the same directory, never resolve
// to the production package-level type spelled alike; a function-literal
// parameter of the package-level type still does (finding 2).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_ShadowedTypeNamesGiveNoEdge(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"p/p.go": "package p\ntype T struct{}\nfunc (T) Run() {}\n" +
			"func Outer() { type T interface{ Run() }; f := func(x T) { x.Run() }; _ = f }\n" +
			"func Positive() { f := func(x T) { x.Run() }; _ = f }\n",
		"p/x_test.go": "package p_test\ntype T interface{ Run() }\nfunc External(x T) { x.Run() }\n",
	})
	prod := methodID("T", "Run", "p/p.go")
	for _, caller := range []string{"Outer", "External"} {
		if calls := callsOf(t, ents, caller); slices.Contains(calls, prod) {
			t.Errorf("%s resolved a shadowing T to the production method: %v", caller, calls)
		}
	}
	if calls := callsOf(t, ents, "Positive"); !slices.Contains(calls, prod) {
		t.Errorf("package-level T in a function literal lost its edge: %v", calls)
	}
}

// TestGoParser_QualifierBindsLikeTheCompiler — an unaliased import binds the
// package's declared name, not its path basename, and a blank import binds
// nothing: `actual.T` names the package at .../v2, never the blank-imported
// .../actual. Parameters, fields and package-function calls agree; an
// explicit alias binds the aliased package (finding 3).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_QualifierBindsLikeTheCompiler(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":      "module example.org/probe\n",
		"v2/v2.go":    "package actual\ntype T struct{}\nfunc (T) Run() {}\nfunc F() {}\n",
		"actual/a.go": "package unrelated\ntype T struct{}\nfunc (T) Run() {}\nfunc F() {}\n",
		"c/c.go": "package c\nimport (\n\t\"example.org/probe/v2\"\n\t_ \"example.org/probe/actual\"\n)\n" +
			"type H struct{ f actual.T }\n" +
			"func Use(x actual.T) { x.Run() }\n" +
			"func (h H) Field() { h.f.Run() }\n" +
			"func Call() { actual.F() }\n",
		"d/d.go": "package d\nimport al \"example.org/probe/actual\"\nfunc Alias(x al.T) { x.Run() }\n",
	})
	right, blank := methodID("T", "Run", "v2/v2.go"), methodID("T", "Run", "actual/a.go")
	for _, caller := range []string{"Use", "Field"} {
		calls := callsOf(t, ents, caller)
		if slices.Contains(calls, blank) || !slices.Contains(calls, right) {
			t.Errorf("%s.Calls = %v, want %s and never %s", caller, calls, right, blank)
		}
	}
	if calls := callsOf(t, ents, "Call"); slices.Contains(calls, funcID("F", "actual/a.go")) || !slices.Contains(calls, funcID("F", "v2/v2.go")) {
		t.Errorf("Call.Calls = %v, want v2's F and never the blank import's", calls)
	}
	if calls := callsOf(t, ents, "Alias"); !slices.Contains(calls, blank) {
		t.Errorf("explicit alias lost its edge: %v, want %s", calls, blank)
	}
}

// TestGoParser_AdmissionGatesLookups — a package directory the owning source's
// walk skips supplies no method or function target; admitted, it does
// (finding 5).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_AdmissionGatesLookups(t *testing.T) {
	root := t.TempDir()
	for rel, src := range map[string]string{
		"go.mod":        "module example.com/app\n",
		"child/c.go":    "package child\ntype T struct{}\nfunc (T) Run() {}\nfunc F() {}\n",
		"app/app.go":    "package app\nimport \"example.com/app/child\"\nfunc Use(x child.T) { x.Run(); child.F() }\n",
		"app/second.go": "package app\n",
		"app/alias.go":  "package app\nimport ch \"example.com/app/child\"\nfunc Aliased(x ch.T) { x.Run(); ch.F() }\n",
	} {
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	method, fn := methodID("T", "Run", "child/c.go"), funcID("F", "child/c.go")
	for _, tc := range []struct {
		name  string
		admit func(string) bool
		want  bool
	}{
		{"admitted", func(string) bool { return true }, true},
		{"excluded", func(dir string) bool { return dir != "child" }, false},
	} {
		p := NewParser(testAuthority("acme"), "proj", root)
		p.SetDirAdmission(tc.admit)
		// The unaliased import binds by the package's declared name, the
		// aliased one by its alias: both must honor admission.
		for file, caller := range map[string]string{"app/app.go": "Use", "app/alias.go": "Aliased"} {
			res, err := p.ParseFile(context.Background(), filepath.Join(root, file))
			if err != nil {
				t.Fatal(err)
			}
			var e *ast.CodeEntity
			for _, ent := range res.Entities {
				if ent.Name == caller {
					e = ent
				}
			}
			if e == nil {
				t.Fatalf("missing %s", caller)
			}
			hasM, hasF := slices.Contains(e.Calls, method), slices.Contains(e.Calls, fn)
			if tc.want && !(hasM && hasF) {
				t.Errorf("%s: %s.Calls = %v, want both child targets", tc.name, caller, e.Calls)
			}
			if !tc.want && (hasM || hasF) {
				t.Errorf("%s: excluded package supplied a target to %s: %v", tc.name, caller, e.Calls)
			}
		}
	}
}
