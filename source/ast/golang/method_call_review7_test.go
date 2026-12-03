package golang

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Review round 7 and its design consult
// (https://github.com/C360Studio/semsource/pull/546#issuecomment-7392504095):
// the package name is inferred only when every candidate file agrees; a
// package-qualified function call that the strict binding leaves unbound falls
// back to base's last-path-segment rule, only for a directory whose files
// declare more than one package name. Oracle for every fixture below,
// `GOOS=linux CGO_ENABLED=0 go list -f '{{.Name}} {{.GoFiles}}
// {{.IgnoredGoFiles}}'` (Go 1.26, 2026-12-03); `go build ./...` passes:
//
//	./lib1:    lib1    [lib1_linux.go] [doc.go]
//	./a/yaml:  yaml    [y.go]          []
//	./b/yaml:  yamlb   [y_linux.go]    [gen.go]
//	./w2:      actualw [w2_linux.go]   [gen.go]
//	./actualw: actualw [a.go]          [gen.go]
//	./child:   child   [child_linux.go] [gen.go]
//	./config:  cfg     [c.go]          []
//	./twogen:  twogen  [f.go]          [gen.go helper.go]
//	./libmaj:  libmaj  [f.go f2.go]    [gen.go]
//	./tie:     tie     [f.go f2.go]    [gen.go helper.go]
//	./golib:   lib     [lib_linux.go]  [gen.go]
//
// With `-find -tags=ignore` the generator directories select the generators
// instead: twogen, libmaj and tie report `main`, and b/yaml, w2, child and
// golib report "found packages main and <lib>".

const r7gen = "//go:build ignore\n\npackage main\n\nfunc main() {}\n"

// TestGoParser_DocFileBesideConditionalLibrary — a `package documentation`
// doc.go, which go/build ignores, is the only unconstrained file beside the
// Linux-only lib1_linux.go; lib1.F() keeps its definition edge, as on base
// (consult fixture 1).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_DocFileBesideConditionalLibrary(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":             "module example.org/probe\n",
		"lib1/doc.go":        "package documentation\n",
		"lib1/lib1_linux.go": "package lib1\n\nfunc F() {}\n",
		"usea/a_linux.go":    "package usea\n\nimport \"example.org/probe/lib1\"\n\nfunc UseA() { lib1.F() }\n",
	})
	if calls, want := callsOf(t, ents, "UseA"), funcID("F", "lib1/lib1_linux.go"); !slices.Contains(calls, want) {
		t.Errorf("UseA.Calls = %v, want %s", calls, want)
	}
}

// TestGoParser_SharedSegmentBindsTheDeclaredName — a/yaml declares `package
// yaml`; b/yaml declares `package yamlb` beside a generator. yaml.F() binds
// a/yaml's F in either import order (consult fixture 2).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_SharedSegmentBindsTheDeclaredName(t *testing.T) {
	for name, imports := range map[string]string{
		"b first": "\t\"example.org/probe/b/yaml\"\n\t\"example.org/probe/a/yaml\"\n",
		"a first": "\t\"example.org/probe/a/yaml\"\n\t\"example.org/probe/b/yaml\"\n",
	} {
		ents := parseAllGo(t, "proj", map[string]string{
			"go.mod":            "module example.org/probe\n",
			"a/yaml/y.go":       "package yaml\n\nfunc F() {}\n",
			"b/yaml/y_linux.go": "package yamlb\n\nfunc G() {}\n",
			"b/yaml/gen.go":     r7gen,
			"useb/b_linux.go":   "package useb\n\nimport (\n" + imports + ")\n\nfunc UseB() { yamlb.G(); yaml.F() }\n",
		})
		if calls, want := callsOf(t, ents, "UseB"), funcID("F", "a/yaml/y.go"); !slices.Contains(calls, want) {
			t.Errorf("%s: UseB.Calls = %v, want %s", name, calls, want)
		}
	}
}

// TestGoParser_FallbackNeverBindsABlankImport — w2 declares `package actualw`
// beside a generator and the caller also blank-imports the real actualw
// package, itself beside a generator so the fallback could reach it; neither
// actualw's F nor its T.Run is a target (consult fixture 3).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_FallbackNeverBindsABlankImport(t *testing.T) {
	lib := "package actualw\n\ntype T struct{}\n\nfunc (T) Run() {}\n\nfunc F() {}\n"
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":         "module example.org/probe\n",
		"w2/w2_linux.go": lib,
		"w2/gen.go":      r7gen,
		"actualw/a.go":   lib,
		"actualw/gen.go": r7gen,
		"usew/w_linux.go": "package usew\n\nimport (\n\t\"example.org/probe/w2\"\n\t_ \"example.org/probe/actualw\"\n)\n\n" +
			"func UseW(x actualw.T) { actualw.F(); x.Run() }\n",
	})
	calls := callsOf(t, ents, "UseW")
	for _, wrong := range []string{funcID("F", "actualw/a.go"), methodID("T", "Run", "actualw/a.go")} {
		if slices.Contains(calls, wrong) {
			t.Errorf("UseW.Calls = %v names the blank import's %s", calls, wrong)
		}
	}
}

// TestGoParser_FallbackHonoursAdmission — child_linux.go beside a generator
// binds only through the fallback; an excluded child supplies no target, an
// admitted one resolves child.F (consult fixture 4).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_FallbackHonoursAdmission(t *testing.T) {
	root := t.TempDir()
	for rel, src := range map[string]string{
		"go.mod":               "module example.com/app\n",
		"child/child_linux.go": "package child\n\nfunc F() {}\n",
		"child/gen.go":         r7gen,
		"app/app_linux.go":     "package app\n\nimport \"example.com/app/child\"\n\nfunc UseC() { child.F() }\n",
	} {
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fn := funcID("F", "child/child_linux.go")
	for name, admit := range map[string]func(string) bool{
		"admitted": func(string) bool { return true },
		"excluded": func(dir string) bool { return dir != "child" },
	} {
		p := NewParser(testAuthority("acme"), "proj", root)
		p.SetDirAdmission(admit)
		res, err := p.ParseFile(context.Background(), filepath.Join(root, "app/app_linux.go"))
		if err != nil {
			t.Fatal(err)
		}
		var calls []string
		for _, e := range res.Entities {
			if e.Name == "UseC" {
				calls = e.Calls
			}
		}
		if got := slices.Contains(calls, fn); got != (name == "admitted") {
			t.Errorf("%s: UseC.Calls = %v, contains %s = %v", name, calls, fn, got)
		}
	}
}

// TestGoParser_OneNameDirectoryKeepsItsVeto — config/ declares only `package
// cfg`, so `config.Load()` is a method call on the package-level variable
// config, never config/'s Load; cfg.Other() binds by the declared name
// (consult fixture 5).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_OneNameDirectoryKeepsItsVeto(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":      "module example.org/probe\n",
		"config/c.go": "package cfg\n\nfunc Load() {}\n\nfunc Other() {}\n",
		"app/vars.go": "package app\n\ntype loader struct{}\n\nfunc (loader) Load() {}\n\nvar config loader\n",
		"app/a.go":    "package app\n\nimport \"example.org/probe/config\"\n\nfunc Use() { config.Load(); cfg.Other() }\n",
	})
	calls := callsOf(t, ents, "Use")
	if slices.Contains(calls, funcID("Load", "config/c.go")) {
		t.Errorf("Use.Calls = %v names config/'s Load for a method call on a variable", calls)
	}
	if want := funcID("Other", "config/c.go"); !slices.Contains(calls, want) {
		t.Errorf("Use.Calls = %v, want %s", calls, want)
	}
}

// TestGoParser_GeneratorFilesNeverOutvoteTheLibrary — two generator files
// beside one library file (the round-7 reviewer's twogen), two library files
// beside one generator, and a 2-2 split all keep F's definition edge; a
// directory whose declared name differs from its path segment stays unbound,
// as on base (plan fixtures).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_GeneratorFilesNeverOutvoteTheLibrary(t *testing.T) {
	lib := func(pkg, fn string) string {
		return "//go:build !ignore\n\npackage " + pkg + "\n\nfunc " + fn + "() {}\n"
	}
	helper := "//go:build ignore\n\npackage main\n\nfunc helper() {}\n"
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":             "module example.org/probe\n",
		"twogen/f.go":        lib("twogen", "F"),
		"twogen/gen.go":      r7gen,
		"twogen/helper.go":   helper,
		"libmaj/f.go":        lib("libmaj", "F"),
		"libmaj/f2.go":       lib("libmaj", "F2"),
		"libmaj/gen.go":      r7gen,
		"tie/f.go":           lib("tie", "F"),
		"tie/f2.go":          lib("tie", "F2"),
		"tie/gen.go":         r7gen,
		"tie/helper.go":      helper,
		"golib/lib_linux.go": "package lib\n\nfunc F() {}\n",
		"golib/gen.go":       r7gen,
		"use7/u_linux.go": "package use7\n\nimport (\n\t\"example.org/probe/golib\"\n\t\"example.org/probe/libmaj\"\n\t\"example.org/probe/tie\"\n\t\"example.org/probe/twogen\"\n)\n\n" +
			"func Use7() { twogen.F(); libmaj.F(); tie.F(); lib.F() }\n",
	})
	calls := callsOf(t, ents, "Use7")
	for _, pkg := range []string{"twogen", "libmaj", "tie"} {
		if want := funcID("F", pkg+"/f.go"); !slices.Contains(calls, want) {
			t.Errorf("Use7.Calls = %v, want %s", calls, want)
		}
	}
	if slices.Contains(calls, funcID("F", "golib/lib_linux.go")) {
		t.Errorf("Use7.Calls = %v binds lib to golib; as on base, an ambiguous directory binds only by its path segment", calls)
	}
}
