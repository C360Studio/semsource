package golang

import (
	"slices"
	"testing"
)

// TestGoParser_FirstDotAndCgoOverridesAreConditional — two overrides of a
// promoted method that only some builds compile, so a common caller gives no
// edge; an unconditional direct method still resolves. Oracle, `go list -f
// '{{.GoFiles}} {{.CgoFiles}}' ./p` on this fixture (Go 1.26, 2026-12-03):
//
//	GOOS=linux  CGO_ENABLED=0: GoFiles=[common.go impl_linux.gen.go] CgoFiles=[]
//	GOOS=darwin CGO_ENABLED=0: GoFiles=[common.go]                   CgoFiles=[]
//	GOOS=darwin CGO_ENABLED=1: GoFiles=[common.go]                   CgoFiles=[cgo.go]
//
// impl_linux.gen.go is Linux-only by the name before its first dot; cgo.go
// imports "C" (review round 3, finding 1).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_FirstDotAndCgoOverridesAreConditional(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"p/common.go": "package p\ntype Base struct{}\nfunc (Base) Run() {}\ntype S struct{ Base }\ntype T struct{ Base }\n" +
			"type V struct{}\nfunc (V) Run() {}\n" +
			"func UseS(s S) { s.Run() }\nfunc UseT(t T) { t.Run() }\nfunc Control(v V) { v.Run() }\n",
		"p/impl_linux.gen.go": "package p\nfunc (S) Run() {}\n",
		"p/cgo.go":            "package p\n\nimport \"C\"\n\nfunc (T) Run() {}\n",
	})
	for caller, forbidden := range map[string][]string{
		"UseS": {methodID("S", "Run", "p/impl_linux.gen.go"), methodID("Base", "Run", "p/common.go")},
		"UseT": {methodID("T", "Run", "p/cgo.go"), methodID("Base", "Run", "p/common.go")},
	} {
		calls := callsOf(t, ents, caller)
		for _, id := range forbidden {
			if slices.Contains(calls, id) {
				t.Errorf("%s names %s, which some builds do not compile: %v", caller, id, calls)
			}
		}
	}
	if want := methodID("V", "Run", "p/common.go"); !slices.Contains(callsOf(t, ents, "Control"), want) {
		t.Errorf("unconditional method lost its edge: want %s", want)
	}
}

// TestGoParser_LinuxOnlyLibraryKeepsItsName — a package whose only library
// file is lib_linux.go, beside an ignored `package main` generator, is still
// named lib, so lib.F() keeps its definition edge. Oracle, `GOOS=linux go list
// -f '{{.Name}} {{.GoFiles}} {{.IgnoredGoFiles}}' ./lib`: lib [lib_linux.go]
// [gen.go] (finding 3).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_LinuxOnlyLibraryKeepsItsName(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":           "module example.org/probe\n",
		"lib/lib_linux.go": "package lib\nfunc F() {}\n",
		"lib/gen.go":       "//go:build ignore\n\npackage main\nfunc main() {}\n",
		"app/app_linux.go": "package app\nimport \"example.org/probe/lib\"\nfunc Use() { lib.F() }\n",
	})
	if calls, want := callsOf(t, ents, "Use"), funcID("F", "lib/lib_linux.go"); !slices.Contains(calls, want) {
		t.Errorf("Use.Calls = %v, want %s", calls, want)
	}
}

// TestGoParser_LibraryMentioningIgnoreKeepsItsName — a library file whose
// constraint mentions the ignore tag without requiring it is compiled by an
// ordinary build, so it still names its package beside an ignored generator
// and lib.F keeps its definition edge. Oracle, `GOOS=linux go list -f
// '{{.Name}} {{.GoFiles}} {{.IgnoredGoFiles}}'` on this fixture (Go 1.26,
// 2026-12-03):
//
//	./neg:  neg  [f.go] [gen.go]   (f.go: //go:build !ignore)
//	./disj: disj [f.go] [gen.go]   (f.go: //go:build linux || ignore)
//
// (final review round, finding 3).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_LibraryMentioningIgnoreKeepsItsName(t *testing.T) {
	gen := "//go:build ignore\n\npackage main\n\nfunc main() {}\n"
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":      "module example.org/probe\n",
		"neg/f.go":    "//go:build !ignore\n\npackage neg\n\nfunc F() {}\n",
		"neg/gen.go":  gen,
		"disj/f.go":   "//go:build linux || ignore\n\npackage disj\n\nfunc F() {}\n",
		"disj/gen.go": gen,
		"app/app_linux.go": "package app\n\nimport (\n\t\"example.org/probe/disj\"\n\t\"example.org/probe/neg\"\n)\n\n" +
			"func Use() { neg.F(); disj.F() }\n",
	})
	calls := callsOf(t, ents, "Use")
	for _, want := range []string{funcID("F", "neg/f.go"), funcID("F", "disj/f.go")} {
		if !slices.Contains(calls, want) {
			t.Errorf("Use.Calls = %v, want %s", calls, want)
		}
	}
}

// TestGoParser_GeneratorPastTheTagCapIsIgnored — a generator whose constraint
// requires the ignore tag never ties the `!ignore` library beside it, however
// many other tags it names (12 and 13 probed the round-5 enumeration cap, which
// round 6 removed), so F keeps its definition edge.
// Oracle, `GOOS=linux CGO_ENABLED=0 go list -f '{{.Name}} {{.GoFiles}}
// {{.IgnoredGoFiles}}'` on this fixture (Go 1.26, 2026-12-03):
//
//	./wide12:    wide12    [f.go] [gen.go]   (ignore && (12 OS tags))
//	./wide13:    wide13    [f.go] [gen.go]   (ignore && (13 OS tags))
//	./negated13: negated13 [f.go] [gen.go]   (!(!ignore || !(13 OS tags)))
//
// (review round 5, finding 3).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_GeneratorPastTheTagCapIsIgnored(t *testing.T) {
	os12 := "aix || android || darwin || dragonfly || freebsd || illumos || ios || linux || netbsd || openbsd || plan9 || solaris"
	os13 := os12 + " || windows"
	files := map[string]string{"go.mod": "module example.org/probe\n"}
	for pkg, expr := range map[string]string{
		"wide12":    "ignore && (" + os12 + ")",
		"wide13":    "ignore && (" + os13 + ")",
		"negated13": "!(!ignore || !(" + os13 + "))",
	} {
		files[pkg+"/f.go"] = "//go:build !ignore\n\npackage " + pkg + "\n\nfunc F() {}\n"
		files[pkg+"/gen.go"] = "//go:build " + expr + "\n\npackage main\n\nfunc main() {}\n"
	}
	files["app/app_linux.go"] = "package app\n\nimport (\n\t\"example.org/probe/negated13\"\n\t\"example.org/probe/wide12\"\n\t\"example.org/probe/wide13\"\n)\n\n" +
		"func Use() { wide12.F(); wide13.F(); negated13.F() }\n"
	calls := callsOf(t, parseAllGo(t, "proj", files), "Use")
	for _, pkg := range []string{"wide12", "wide13", "negated13"} {
		if want := funcID("F", pkg+"/f.go"); !slices.Contains(calls, want) {
			t.Errorf("Use.Calls = %v, want %s", calls, want)
		}
	}
}

// TestGoParser_GeneratorThroughTwoConjunctsKeepsTheLibraryName — the round-6
// reviewer's generator requires ignore through `(ignore || windows) &&
// !windows`, beside a `!ignore` library. With no constraint solving, the
// directory's names disagree and the call binds by base's path-segment rule,
// at 12 and at 13 OS tags. Oracle, `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go list -f
// '{{.Name}} {{.GoFiles}} {{.IgnoredGoFiles}}'` and the same with `-find
// -tags=ignore` (Go 1.26, 2026-12-03):
//
//	./bound12: bound12 [f.go] [gen.go]   -tags=ignore: [gen.go] [f.go]
//	./bound13: bound13 [f.go] [gen.go]   -tags=ignore: [gen.go] [f.go]
//
// (review round 6, finding 3).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_GeneratorThroughTwoConjunctsKeepsTheLibraryName(t *testing.T) {
	os11 := "aix || android || darwin || dragonfly || freebsd || illumos || ios || linux || netbsd || openbsd || plan9"
	files := map[string]string{"go.mod": "module example.org/probe\n"}
	for pkg, oses := range map[string]string{"bound12": os11, "bound13": os11 + " || solaris"} {
		files[pkg+"/f.go"] = "//go:build !ignore\n\npackage " + pkg + "\n\nfunc F() {}\n"
		files[pkg+"/gen.go"] = "//go:build (ignore || windows) && !windows && (" + oses + ")\n\npackage main\n\nfunc main() {}\n"
	}
	files["app/app_linux.go"] = "package app\n\nimport (\n\t\"example.org/probe/bound12\"\n\t\"example.org/probe/bound13\"\n)\n\n" +
		"func Use() { bound12.F(); bound13.F() }\n"
	calls := callsOf(t, parseAllGo(t, "proj", files), "Use")
	for _, pkg := range []string{"bound12", "bound13"} {
		if want := funcID("F", pkg+"/f.go"); !slices.Contains(calls, want) {
			t.Errorf("Use.Calls = %v, want %s", calls, want)
		}
	}
}
