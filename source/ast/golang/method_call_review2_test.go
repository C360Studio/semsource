package golang

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// writeTree writes files under root; a value starting with "->" makes rel a
// symbolic link to the rest of the value instead.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, src := range files {
		abs := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			t.Fatal(err)
		}
		if target, ok := strings.CutPrefix(src, "->"); ok {
			if err := os.Symlink(target, abs); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(abs, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// parseNamed parses one file with p and returns its entities by name.
func parseNamed(t *testing.T, p *Parser, abs string) map[string]*ast.CodeEntity {
	t.Helper()
	res, err := p.ParseFile(context.Background(), abs)
	if err != nil {
		t.Fatalf("parse %s: %v", abs, err)
	}
	out := make(map[string]*ast.CodeEntity)
	for _, e := range res.Entities {
		out[e.Name] = e
	}
	return out
}

// TestGoParser_BuildVariantsAtTheReceiver — a receiver type that is an
// interface on Linux and a struct with the method on Darwin, a method that
// overrides a promoted one on Darwin only (by file name) or on Linux only (by
// a //go:build line) all give no edge, directly or through a field. The fixture
// compiles for both GOOS values; a method on a type every build shares still
// resolves (review round 2, finding 1).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_BuildVariantsAtTheReceiver(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"p/system_linux.go":  "package p\ntype T interface{ Run() }\n",
		"p/system_darwin.go": "package p\ntype T struct{}\nfunc (T) Run() {}\n",
		"p/s_darwin.go":      "package p\nfunc (S) Hit() {}\n",
		"p/tag_on.go":        "//go:build linux\n\npackage p\nfunc (U) Go() {}\n",
		"p/common.go": "package p\n" +
			"func Direct(x T) { x.Run() }\n" +
			"type H struct{ t T }\nfunc (h H) Via() { h.t.Run() }\n" +
			"type Base struct{}\nfunc (Base) Hit() {}\ntype S struct{ Base }\nfunc Over(s S) { s.Hit() }\n" +
			"type Gb struct{}\nfunc (Gb) Go() {}\ntype U struct{ Gb }\nfunc Tag(u U) { u.Go() }\n" +
			"func Control(b Base) { b.Hit() }\n",
	})
	for caller, forbidden := range map[string][]string{
		"Direct": {methodID("T", "Run", "p/system_darwin.go")},
		"Via":    {methodID("T", "Run", "p/system_darwin.go")},
		"Over":   {methodID("S", "Hit", "p/s_darwin.go"), methodID("Base", "Hit", "p/common.go")},
		"Tag":    {methodID("U", "Go", "p/tag_on.go"), methodID("Gb", "Go", "p/common.go")},
	} {
		calls := callsOf(t, ents, caller)
		for _, id := range forbidden {
			if slices.Contains(calls, id) {
				t.Errorf("%s picked a build variant %s: %v", caller, id, calls)
			}
		}
	}
	if want := methodID("Base", "Hit", "p/common.go"); !slices.Contains(callsOf(t, ents, "Control"), want) {
		t.Errorf("shared declaration lost its edge: want %s", want)
	}
}

// TestGoParser_GeneratorBesideLibraryKeepsBinding — an ignored `package main`
// generator beside lib.go leaves `lib` the package's name, so a method on lib.T
// still resolves (finding 3; lib.F() is function-kind: TestFunctionParity).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_GeneratorBesideLibraryKeepsBinding(t *testing.T) {
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod":      "module example.org/probe\n",
		"lib/lib.go":  "package lib\ntype T struct{}\nfunc (T) Run() {}\nfunc F() {}\n",
		"lib/gen.go":  "//go:build ignore\n\npackage main\nfunc main() {}\n",
		"app/app.go":  "package app\nimport \"example.org/probe/lib\"\nfunc Use(x lib.T) { lib.F(); x.Run() }\n",
		"app/more.go": "package app\n",
	})
	calls := callsOf(t, ents, "Use")
	if want := methodID("T", "Run", "lib/lib.go"); !slices.Contains(calls, want) {
		t.Errorf("Use.Calls = %v, want %s", calls, want)
	}
}

// TestGoParser_NestedModuleIsNotThisModule — an import path under this
// module's prefix whose directory holds its own go.mod is another module (the
// go tool here selects ./actual-dep through a replace); neither directory
// supplies a method target (finding 3), and sub.F() stays an external marker
// rather than sub/sub.go's F (#641; TestFunctionParity's one literal fix).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_NestedModuleIsNotThisModule(t *testing.T) {
	sub := "package sub\ntype T struct{}\nfunc (T) Run() {}\nfunc F() {}\n"
	ents := parseAllGo(t, "proj", map[string]string{
		"go.mod": "module example.org/probe\n\ngo 1.22\n\nrequire example.org/probe/sub v0.0.0\n\n" +
			"replace example.org/probe/sub => ./actual-dep\n",
		"sub/go.mod":        "module other.org/sub\n",
		"sub/sub.go":        sub,
		"actual-dep/go.mod": "module example.org/probe/sub\n",
		"actual-dep/sub.go": sub,
		"app/app.go":        "package app\nimport \"example.org/probe/sub\"\nfunc Use(x sub.T) { x.Run(); sub.F() }\n",
	})
	for _, c := range callsOf(t, ents, "Use") {
		if strings.Contains(c, ".golang.method.") && (strings.Contains(c, "sub-sub-go") || strings.Contains(c, "actual-dep")) {
			t.Errorf("nested module supplied a method target: %s", c)
		}
	}
	calls := callsOf(t, ents, "Use")
	if !slices.Contains(calls, "external:example.org/probe/sub.F") || slices.ContainsFunc(calls, func(c string) bool { return strings.Contains(c, ".golang.function.sub-") }) {
		t.Errorf("sub.F() = %v, want external:example.org/probe/sub.F and no sub/ function ID", calls)
	}
}

// TestGoParser_LinkedDirectoriesSupplyNoTarget — a package reached through an
// in-root directory link, directly or at an intermediate segment, is never
// walked, so it supplies no method target. A linked source root and an
// admitted in-root file link still resolve (finding 5).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_LinkedDirectoriesSupplyNoTarget(t *testing.T) {
	realRoot := t.TempDir()
	writeTree(t, realRoot, map[string]string{
		"go.mod":            "module example.com/app\n",
		"dep/types.go":      "package dep\ntype A struct{}\nfunc (A) Run() {}\n",
		"dep/link.go":       "->../store/extra.txt",
		"store/extra.txt":   "package dep\nfunc (A) Extra() {}\n",
		"mid/real/pkg/p.go": "package pkg\ntype B struct{}\nfunc (B) Run() {}\n",
		"alias":             "->dep",
		"mid/link":          "->real",
		"app/app.go": "package app\nimport (\n\tal \"example.com/app/alias\"\n\tlk \"example.com/app/mid/link/pkg\"\n" +
			"\t\"example.com/app/dep\"\n)\n" +
			"func Use(a al.A, b lk.B, d dep.A) { a.Run(); b.Run(); d.Run(); d.Extra() }\n",
	})
	linked := filepath.Join(t.TempDir(), "root")
	if err := os.Symlink(realRoot, linked); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{realRoot, linked} {
		p := NewParser(testAuthority("acme"), "proj", root)
		calls := callsOf(t, parseNamed(t, p, filepath.Join(root, "app/app.go")), "Use")
		for _, id := range []string{methodID("A", "Run", "alias/types.go"), methodID("B", "Run", "mid/link/pkg/p.go")} {
			if slices.Contains(calls, id) {
				t.Errorf("root %s: linked directory supplied %s", root, id)
			}
		}
		for _, id := range []string{methodID("A", "Run", "dep/types.go"), methodID("A", "Extra", "dep/link.go")} {
			if !slices.Contains(calls, id) {
				t.Errorf("root %s: Use.Calls = %v, want %s", root, calls, id)
			}
		}
	}
}

// TestGoParser_FileAdmissionGatesMethodTargets — a method in a file whose
// symbols the source does not publish (a per-file cap) is no target; the
// scan's symbol count equals the symbols ParseFile mints for the file
// (finding 5).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_FileAdmissionGatesMethodTargets(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"go.mod":       "module example.com/app\n",
		"dep/big.go":   "package dep\ntype Big struct{}\nfunc (Big) Run() {}\nconst _, k = 1, 2\nvar v int\nfunc init() {}\n",
		"dep/small.go": "package dep\ntype Small struct{}\nfunc (Small) Run() {}\n",
		// A field entity counts toward the cap like any symbol (#722 review
		// 1, finding 3): T, T.A and T.Run are three.
		"dep/fields.go": "package dep\ntype T struct{ A int }\nfunc (T) Run() {}\n",
		"app/app.go":    "package app\nimport \"example.com/app/dep\"\nfunc Use(b dep.Big, s dep.Small, t dep.T) { b.Run(); s.Run(); t.Run() }\n",
	})
	p := NewParser(testAuthority("acme"), "proj", root)
	for rel, want := range map[string]int{"dep/big.go": 4, "dep/small.go": 2, "dep/fields.go": 3} {
		minted := 0
		for _, e := range parseNamed(t, p, filepath.Join(root, rel)) {
			if e.Type != ast.TypeFile {
				minted++
			}
		}
		if got := p.packageScan("dep").symbols[rel]; got != want || got != minted {
			t.Errorf("%s: scan counts %d, ParseFile mints %d, want %d", rel, got, minted, want)
		}
	}
	p.SetFileAdmission(func(_ string, symbols int) bool { return symbols <= 2 })
	calls := callsOf(t, parseNamed(t, p, filepath.Join(root, "app/app.go")), "Use")
	if slices.Contains(calls, methodID("Big", "Run", "dep/big.go")) || slices.Contains(calls, methodID("T", "Run", "dep/fields.go")) {
		t.Errorf("capped file supplied a target: %v", calls)
	}
	if !slices.Contains(calls, methodID("Small", "Run", "dep/small.go")) {
		t.Errorf("admitted file lost its target: %v", calls)
	}
}

// TestGoParser_LinkedFileEditRebuildsScan — editing the target of an
// admitted file link, without replacing the link, rebuilds the package scan,
// so the caller follows the new field type (finding 4).
//
// spec: code-call-graph / Go method calls resolve through declared receiver types
func TestGoParser_LinkedFileEditRebuildsScan(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"go.mod":         "module example.com/app\n",
		"dep/types.go":   "package dep\ntype A struct{}\nfunc (*A) Run() {}\ntype B struct{}\nfunc (*B) Run() {}\n",
		"dep/deps.go":    "->../store/deps.txt",
		"store/deps.txt": "package dep\ntype Deps struct{ Client *A }\n",
		"caller/c.go":    "package caller\nimport \"example.com/app/dep\"\nfunc Call(d dep.Deps) { d.Client.Run() }\n",
	})
	p := NewParser(testAuthority("acme"), "proj", root)
	caller := filepath.Join(root, "caller/c.go")
	if calls := callsOf(t, parseNamed(t, p, caller), "Call"); !slices.Contains(calls, methodID("A", "Run", "dep/types.go")) {
		t.Fatalf("before the edit: %v", calls)
	}
	if err := os.WriteFile(filepath.Join(root, "store/deps.txt"), []byte("package dep\ntype Deps struct{ Client *B } // edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := callsOf(t, parseNamed(t, p, caller), "Call")
	if !slices.Contains(calls, methodID("B", "Run", "dep/types.go")) || slices.Contains(calls, methodID("A", "Run", "dep/types.go")) {
		t.Errorf("after editing the link target: %v, want B's Run only", calls)
	}
}

// TestGoParser_DirectoryParseHasNoDanglingMethodTargets — the standalone
// ingest path (ParseDirectory, used by handler/ast) and a later single-file
// parse (its watch path) name only method targets the directory parse itself
// minted: vendor directories, nested git roots and linked directories supply
// none (finding 5).
//
// spec: code-call-graph / Unresolved Go selector calls never produce a wrong edge
func TestGoParser_DirectoryParseHasNoDanglingMethodTargets(t *testing.T) {
	root := t.TempDir()
	m := "type T struct{}\nfunc (T) Run() {}\n"
	writeTree(t, root, map[string]string{
		"go.mod":           "module example.com/app\n",
		"vendor/x/x.go":    "package x\n" + m,
		"nested/.git/HEAD": "ref: refs/heads/main\n",
		"nested/n/n.go":    "package n\n" + m,
		"real/r/r.go":      "package r\n" + m,
		"linked":           "->real",
		"ok/o.go":          "package o\n" + m,
		"app/app.go": "package app\nimport (\n\tvx \"example.com/app/vendor/x\"\n\tnn \"example.com/app/nested/n\"\n" +
			"\tlr \"example.com/app/linked/r\"\n\t\"example.com/app/ok\"\n)\n" +
			"func Use(a vx.T, b nn.T, c lr.T, d o.T) { a.Run(); b.Run(); c.Run(); d.Run() }\n",
	})
	p := NewParser(testAuthority("acme"), "proj", root)
	results, err := p.ParseDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	var use *ast.CodeEntity
	for _, r := range results {
		for _, e := range r.Entities {
			ids[e.ID] = true
			if e.Name == "Use" {
				use = e
			}
		}
	}
	if use == nil {
		t.Fatal("missing Use")
	}
	again := callsOf(t, parseNamed(t, p, filepath.Join(root, "app/app.go")), "Use")
	for _, calls := range [][]string{use.Calls, again} {
		for _, c := range calls {
			if strings.Contains(c, ".golang.method.") && !ids[c] {
				t.Errorf("method target %s was never minted by the directory parse", c)
			}
		}
		if want := methodID("T", "Run", "ok/o.go"); !slices.Contains(calls, want) {
			t.Errorf("Use.Calls = %v, want %s", calls, want)
		}
	}
}
