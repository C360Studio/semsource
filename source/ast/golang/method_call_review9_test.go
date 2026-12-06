package golang

import (
	"slices"
	"strings"
	"testing"
)

// Review round 9 split calls by kind
// (https://github.com/C360Studio/semsource/pull/546#issuecomment-7413718913):
// function-kind call sites resolve as base 8bb2e46 does (TestFunctionParity);
// method calls keep the strict binding. Oracle for every tree below, `GOOS=linux
// GOARCH=amd64 CGO_ENABLED=0 go list -f '{{.Name}} {{.GoFiles}}
// {{.IgnoredGoFiles}}'` (Go 1.26, 2026-12-04); `go build ./...` passes:
//
//	./q: q [q.go] []                  ./d: d [d.go] []          ./w: w [w.go] []
//	./doclibm: doclibm [a.go] [z.go]  ./doclin: doclin [a_linux.go] [z.go]
//	./v3m: actual [lib.go] [a_ignored.go]   ./v2m: actual [lib.go] [a_gen.go]
//	./ma/q: q [lib_linux.go] [gen.go]       ./mb/q: other [lib_linux.go] [gen.go]
//	./mc/q: other [c_linux.go] [a_darwin.go] ./mreal/v2: q [q_linux.go] [gen.go]
//	./w2: actualw [w2_linux.go] [gen.go]    ./actualw: actualw [a.go] [gen.go]

// TestGoParser_DedupByTargetIsTheWalkersSecondDifference — the call walker
// dedups by resolved target where base deduped by spelling, the second walker
// difference from base after D6 (declared on PR #546). Base drops a package call
// when a same-spelled call on a local value came first (A, B) and keeps a
// package function twice under two spellings (C); this walker keeps each
// package call once. A dropped chain (D6) never consumes the bare name: w.Use
// keeps Load (review round 9). Its local is a `var` declaration, which
// go-local-receiver-call-edges does not type (only `v := mk()` is typed), so
// the chain stays dropped.
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_DedupByTargetIsTheWalkersSecondDifference(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"d/d.go": "package d\n\nimport (\n\t\"example.org/probe/q\"\n\tq2 \"example.org/probe/q\"\n)\n\ntype T struct{}\n\nfunc (T) F() {}\n\nfunc g(func(T)) {}\n\nfunc A() {\n\t{\n\t\tq := T{}\n\t\tq.F()\n\t}\n\tq.F()\n}\n\nfunc B() {\n\tg(func(q T) { q.F() })\n\tq.F()\n}\n\nfunc C() {\n\tq.F()\n\tq2.F()\n}\n",
		"go.mod": "module example.org/probe\n",
		"q/q.go": "package q\n\nfunc F() {}\n",
		"w/w.go": "package w\n\ntype L struct{}\n\nfunc (L) Load() {}\n\ntype S struct{ b L }\n\nfunc mk() S { return S{} }\n\nfunc Load() {}\n\nfunc Use() {\n\tvar v = mk()\n\tv.b.Load()\n\tLoad()\n}\n",
	})
	qF := funcID("F", "q/q.go")
	for name, want := range map[string][]string{
		"A":   {"q.F", qF},
		"B":   {funcID("g", "d/d.go"), methodID("T", "F", "d/d.go"), qF},
		"C":   {qF},
		"Use": {funcID("mk", "w/w.go"), funcID("Load", "w/w.go")},
	} {
		if got := callsOf(t, ents, name); !slices.Equal(got, want) {
			t.Errorf("%s.Calls = %v, want %v", name, got, want)
		}
	}
}

// TestGoParser_DocumentationFileNeverNamesThePackage — go/build ignores a
// `package documentation` file, so it never names the directory: unaliased
// and aliased, x.Run() names a.go's Run; with only a_linux.go beside it, no
// method edge, and never z.go's (review round 9, finding 1 method form).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_DocumentationFileNeverNamesThePackage(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"doclibm/a.go":      "package doclibm\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		"doclibm/z.go":      "package documentation\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		"doclin/a_linux.go": "package doclin\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		"doclin/z.go":       "package documentation\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		"go.mod":            "module example.org/probe\n",
		"usedm/u_linux.go":  "package usedm\n\nimport (\n\t\"example.org/probe/doclibm\"\n\tlib \"example.org/probe/doclibm\"\n\t\"example.org/probe/doclin\"\n\tlin \"example.org/probe/doclin\"\n)\n\nfunc PlainDoc(x doclibm.T) { x.Run() }\n\nfunc AliasDoc(x lib.T) { x.Run() }\n\nfunc PlainLin(x doclin.T) { x.Run() }\n\nfunc AliasLin(x lin.T) { x.Run() }\n",
	})
	want := methodID("T", "Run", "doclibm/a.go")
	for _, caller := range []string{"PlainDoc", "AliasDoc"} {
		if calls := callsOf(t, ents, caller); !slices.Contains(calls, want) || slices.Contains(calls, methodID("T", "Run", "doclibm/z.go")) {
			t.Errorf("%s.Calls = %v, want %s and never z.go's", caller, calls, want)
		}
	}
	for _, caller := range []string{"PlainLin", "AliasLin"} {
		for _, c := range callsOf(t, ents, caller) {
			if strings.Contains(c, ".golang.method.") {
				t.Errorf("%s.Calls names %s; a_linux.go's Run is build-constrained and z.go is ignored", caller, c)
			}
		}
	}
}

// TestGoParser_IgnoredDefinitionIsNeverAMethodTarget — v3m declares (T) Run in
// lib.go and again in an ignored file of the same package: no edge, never
// a_ignored.go's. v2m's ignored `package main` generator declares its own
// T.Run and sorts first: the edge names lib.go's Run (review round 9).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_IgnoredDefinitionIsNeverAMethodTarget(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":           "module example.org/probe\n",
		"usev2m/u.go":      "package usev2m\n\nimport \"example.org/probe/v2m\"\n\nfunc CallGen(x actual.T) { x.Run() }\n",
		"usev3m/u.go":      "package usev3m\n\nimport \"example.org/probe/v3m\"\n\nfunc CallIgnored(x actual.T) { x.Run() }\n",
		"v2m/a_gen.go":     "//go:build ignore\n\npackage main\n\ntype T struct{}\n\nfunc (T) Run() {}\n\nfunc main() {}\n",
		"v2m/lib.go":       "package actual\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		"v3m/a_ignored.go": "//go:build ignore\n\npackage actual\n\nfunc (T) Run() {}\n",
		"v3m/lib.go":       "package actual\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
	})
	for _, c := range callsOf(t, ents, "CallIgnored") {
		if strings.Contains(c, ".golang.method.") {
			t.Errorf("CallIgnored.Calls names %s; Run is declared in an ignored file too", c)
		}
	}
	if calls, want := callsOf(t, ents, "CallGen"), methodID("T", "Run", "v2m/lib.go"); !slices.Contains(calls, want) || slices.Contains(calls, methodID("T", "Run", "v2m/a_gen.go")) {
		t.Errorf("CallGen.Calls = %v, want %s and never the generator's", calls, want)
	}
}

// TestGoParser_MixedNameDirectoriesGiveNoMethodEdge — rounds 8-9's a/q, b/q,
// c/q and real/v2 layouts, each with a T.Run: their directories declare more
// than one package name, so no call through q.T, other.T or an alias names a
// method (review round 9).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_MixedNameDirectoriesGiveNoMethodEdge(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":              "module example.org/probe\n",
		"ma/q/gen.go":         "//go:build ignore\n\npackage main\n\nfunc main() {}\n",
		"ma/q/lib_linux.go":   "package q\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		"mb/q/gen.go":         "//go:build ignore\n\npackage main\n\nfunc main() {}\n",
		"mb/q/lib_linux.go":   "package other\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		"mc/q/a_darwin.go":    "package q\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		"mc/q/c_linux.go":     "package other\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		"mreal/v2/gen.go":     "//go:build ignore\n\npackage main\n\nfunc main() {}\n",
		"mreal/v2/q_linux.go": "package q\n\ntype T struct{}\n\nfunc (T) Run() {}\n",
		"usemix1/u_linux.go":  "package usemix1\n\nimport (\n\t\"example.org/probe/ma/q\"\n\t\"example.org/probe/mb/q\"\n\taq \"example.org/probe/ma/q\"\n\tbq \"example.org/probe/mb/q\"\n)\n\nfunc MixA(x q.T, y other.T) { x.Run(); y.Run() }\n\nfunc MixAlias(x aq.T, y bq.T) { x.Run(); y.Run() }\n",
		"usemix2/u_linux.go":  "package usemix2\n\nimport (\n\t\"example.org/probe/mc/q\"\n\t\"example.org/probe/mreal/v2\"\n\tcq \"example.org/probe/mc/q\"\n\trq \"example.org/probe/mreal/v2\"\n)\n\nfunc MixC(x q.T, y other.T) { x.Run(); y.Run() }\n\nfunc MixCAlias(x cq.T, y rq.T) { x.Run(); y.Run() }\n",
	})
	for _, caller := range []string{"MixA", "MixAlias", "MixC", "MixCAlias"} {
		for _, c := range callsOf(t, ents, caller) {
			if strings.Contains(c, ".golang.method.") {
				t.Errorf("%s.Calls names %s from a mixed-name directory", caller, c)
			}
		}
	}
}

// TestGoParser_BlankImportNeverSuppliesAMethod — w2 declares `package actualw`
// beside a generator and the caller also blank-imports the real actualw
// package; x.Run() never names the blank import's T.Run (review round 7; its
// actualw.F() is function-kind, pinned by TestFunctionParity).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_BlankImportNeverSuppliesAMethod(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"actualw/a.go":    "package actualw\n\ntype T struct{}\n\nfunc (T) Run() {}\n\nfunc F() {}\n",
		"actualw/gen.go":  "//go:build ignore\n\npackage main\n\nfunc main() {}\n",
		"go.mod":          "module example.org/probe\n",
		"usew/w_linux.go": "package usew\n\nimport (\n\t\"example.org/probe/w2\"\n\t_ \"example.org/probe/actualw\"\n)\n\nfunc UseW(x actualw.T) { actualw.F(); x.Run() }\n",
		"w2/gen.go":       "//go:build ignore\n\npackage main\n\nfunc main() {}\n",
		"w2/w2_linux.go":  "package actualw\n\ntype T struct{}\n\nfunc (T) Run() {}\n\nfunc F() {}\n",
	})
	if calls := callsOf(t, ents, "UseW"); slices.Contains(calls, methodID("T", "Run", "actualw/a.go")) {
		t.Errorf("UseW.Calls = %v names the blank import's T.Run", calls)
	}
}
