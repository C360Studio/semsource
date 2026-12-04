package golang

import (
	"slices"
	"testing"
)

// Review round 8 (https://github.com/C360Studio/semsource/pull/546#issuecomment-7393098710).
// Oracle, `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go list -f '{{.ImportPath}}
// {{.Name}} {{.GoFiles}} {{.IgnoredGoFiles}}'` (Go 1.26, 2026-12-04); `go build
// ./...` passes for every caller below:
//
//	example.org/probe/a/q   q      [lib_linux.go] [gen.go]
//	example.org/probe/b/q   other  [lib_linux.go] [gen.go]
//	example.org/probe/c/q   other  [c_linux.go]   [q_darwin.go]   (darwin: q [q_darwin.go])
//	example.org/probe/reg/q q      [r.go]         []
//	example.org/probe/regf/q q     [r.go]         []
//
// a/q's ignored generator also declares an F; it sorts before lib_linux.go.
//	example.org/probe/v2    actual [lib.go]       [a_gen.go]

const r8gen = "//go:build ignore\n\npackage main\n\nfunc main() {}\n"

func r8tree(callers map[string]string) map[string]string {
	files := map[string]string{
		"go.mod":           "module example.org/probe\n",
		"a/q/lib_linux.go": "package q\n\nfunc F() string { return \"a\" }\n\nfunc G() {}\n",
		"a/q/gen.go":       "//go:build ignore\n\npackage main\n\nfunc F() string { return \"gen\" }\n\nfunc main() {}\n",
		"b/q/lib_linux.go": "package other\n\nfunc F() string { return \"b\" }\n\nfunc G() {}\n",
		"b/q/gen.go":       r8gen,
		"c/q/q_darwin.go":  "package q\n\nfunc F() string { return \"c\" }\n",
		"c/q/c_linux.go":   "package other\n\nfunc H() {}\n",
		"reg/q/r.go":       "package q\n\nfunc init() {}\n",
		"regf/q/r.go":      "package q\n\nfunc F() string { return \"reg\" }\n",
	}
	for rel, src := range callers {
		files[rel] = src
	}
	return files
}

// TestGoParser_FallbackSkipsADirectoryNotDeclaringTheQualifier — a/q declares
// `package q` and b/q `package other`, each beside a generator. q.F() binds
// a/q's F in both import orders, beside a dot import of a/q or a blank
// registration import of reg/q; b/q, which never declares q, is no candidate
// (finding 1).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_FallbackSkipsADirectoryNotDeclaringTheQualifier(t *testing.T) {
	imports := func(first, second, extra string) string {
		return "import (\n\t\"example.org/probe/" + first + "\"\n\t\"example.org/probe/" + second + "\"\n\t" + extra + "\n)\n\n"
	}
	callers := map[string]string{}
	for pkg, imp := range map[string]string{
		"dot1": imports("a/q", "b/q", `. "example.org/probe/a/q"`),
		"dot2": imports("b/q", "a/q", `. "example.org/probe/a/q"`),
		"reg1": imports("a/q", "b/q", `_ "example.org/probe/reg/q"`),
		"reg2": imports("b/q", "a/q", `_ "example.org/probe/reg/q"`),
	} {
		callers[pkg+"/c_linux.go"] = "package " + pkg + "\n\n" + imp +
			"func Caller" + pkg + "() string { other.G(); return q.F() }\n"
	}
	ents := parseAllGo(t, "proj", r8tree(callers))
	for pkg := range callers {
		pkg = pkg[:4]
		calls := callsOf(t, ents, "Caller"+pkg)
		if want := funcID("F", "a/q/lib_linux.go"); !slices.Contains(calls, want) {
			t.Errorf("%s: Calls = %v, want %s", pkg, calls, want)
		}
		for _, wrong := range []string{funcID("F", "b/q/lib_linux.go"), funcID("F", "a/q/gen.go")} {
			if slices.Contains(calls, wrong) {
				t.Errorf("%s: Calls = %v name %s, outside package q", pkg, calls, wrong)
			}
		}
	}
}

// TestGoParser_FallbackKeepsOnlyAnAuthorizedBasePick — a/q and c/q both
// declare q beside another name. With c/q then a/q, base's pick (the last
// import named q) is a/q, an ordinary import, so q.F() keeps a/q's F, as Linux
// compiles it; when a trailing blank import of regf/q (which declares an F) is
// base's pick instead, no ordinary import authorizes it and the call stays
// inert (finding 1).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_FallbackKeepsOnlyAnAuthorizedBasePick(t *testing.T) {
	head := "import (\n\t\"example.org/probe/c/q\"\n\t\"example.org/probe/a/q\"\n"
	ents := parseAllGo(t, "proj", r8tree(map[string]string{
		"many1/c_linux.go": "package many1\n\n" + head + ")\n\nfunc CallerMany1() string { other.H(); return q.F() }\n",
		"many2/c_linux.go": "package many2\n\n" + head + "\t_ \"example.org/probe/regf/q\"\n)\n\nfunc CallerMany2() string { other.H(); return q.F() }\n",
	}))
	aF, cF := funcID("F", "a/q/lib_linux.go"), funcID("F", "c/q/q_darwin.go")
	if calls := callsOf(t, ents, "CallerMany1"); !slices.Contains(calls, aF) || slices.Contains(calls, cF) {
		t.Errorf("CallerMany1.Calls = %v, want %s only", calls, aF)
	}
	if calls := callsOf(t, ents, "CallerMany2"); slices.Contains(calls, aF) || slices.Contains(calls, cF) || slices.Contains(calls, funcID("F", "regf/q/r.go")) {
		t.Errorf("CallerMany2.Calls = %v, want no candidate's F and never the blank import's", calls)
	}
}

// TestGoParser_ConfirmedBindingNeverReachesAGenerator — v2/ declares `package
// actual` in lib.go beside a_gen.go, an ignored `package main` generator that
// sorts first and declares its own F. actual.F() binds actual, so its edge
// names lib.go's F and never the generator's; so does an alias into the same
// directory (finding 2).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_ConfirmedBindingNeverReachesAGenerator(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":      "module example.org/probe\n",
		"v2/lib.go":   "package actual\n\nfunc F() string { return \"library\" }\n",
		"v2/a_gen.go": "//go:build ignore\n\npackage main\n\nfunc F() string { return \"generator\" }\n\nfunc main() {}\n",
		"usev/u.go": "package usev\n\nimport (\n\t\"example.org/probe/v2\"\n\tal \"example.org/probe/v2\"\n)\n\n" +
			"func Caller() string { return actual.F() }\n\nfunc Aliased() string { return al.F() }\n",
	})
	right, gen := funcID("F", "v2/lib.go"), funcID("F", "v2/a_gen.go")
	for _, caller := range []string{"Caller", "Aliased"} {
		if calls := callsOf(t, ents, caller); !slices.Contains(calls, right) || slices.Contains(calls, gen) {
			t.Errorf("%s.Calls = %v, want %s and never the generator's %s", caller, calls, right, gen)
		}
	}
}
