package golang

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/c360studio/semsource/source/ast"
)

// writeFixture writes files under a fresh root and returns it.
func writeFixture(t *testing.T, files map[string]string) string {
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
	return root
}

// parseRels parses the given repo-relative files in order with one parser.
func parseRels(t *testing.T, p *Parser, root string, rels ...string) []*ast.CodeEntity {
	t.Helper()
	var all []*ast.CodeEntity
	for _, rel := range rels {
		res, err := p.ParseFile(context.Background(), filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		all = append(all, res.Entities...)
	}
	return all
}

// graphableFixture is the #588 shape at semengine 4c91ebf8, reduced: graph
// imports message and declares Graphable; ingest's production imports graph.
// Its test-file types are the subject; everything else is a control.
func graphableFixture() map[string]string {
	return map[string]string{
		"go.mod":            "module example.com/app\n",
		"message/triple.go": "package message\ntype Triple struct{}\ntype Storable interface { EntityID() string }\n",
		// A production type of message with Graphable's methods: production
		// candidates never include graph (message does not import it).
		"message/prod.go": "package message\ntype Prod struct{}\n" +
			"func (Prod) EntityID() string { return \"\" }\nfunc (Prod) Triples() []Triple { return nil }\n",
		// The eighth implementer's shape: its test file imports neither graph
		// nor message; graph reaches it as an importer of message (D2).
		"message/storable_test.go": "package message\nimport \"testing\"\ntype TestStoredEntity struct{}\n" +
			"func (t *TestStoredEntity) EntityID() string { return \"\" }\n" +
			"func (t *TestStoredEntity) Triples() []Triple { return nil }\nfunc TestX(t *testing.T) {}\n",
		"graph/graphable.go": "package graph\nimport \"example.com/app/message\"\n" +
			"type Graphable interface {\n\tEntityID() string\n\tTriples() []message.Triple\n}\n",
		"other/ider.go":    "package other\ntype Ider interface { EntityID() string }\n",
		"ingest/ingest.go": "package ingest\nimport \"example.com/app/graph\"\nvar _ graph.Graphable\n",
		// Methods split across two internal test files; a_test.go also imports
		// other, whose Ider is reachable only through a test file's import.
		"ingest/a_test.go": "package ingest\nimport \"example.com/app/other\"\nvar _ other.Ider\n" +
			"type fake struct{}\nfunc (f *fake) EntityID() string { return \"\" }\n",
		"ingest/b_test.go": "package ingest\nimport \"example.com/app/message\"\n" +
			"func (f *fake) Triples() []message.Triple { return nil }\n",
		// An external test package's type is never a candidate implementer.
		"ingest/ext_test.go": "package ingest_test\nimport \"example.com/app/message\"\ntype extFake struct{}\n" +
			"func (extFake) EntityID() string { return \"\" }\nfunc (extFake) Triples() []message.Triple { return nil }\n",
	}
}

// TestGoParser_TestTypesImplementInterfaces — internal test types get the
// implements edges the production rule would give them, from their own
// package, their package's production imports, and (test types only) the
// packages that import theirs. The literal edge set is the oracle: the wrong
// behaviors it rules out are a missing test edge (today's behavior), a
// production type gaining a reverse-importer candidate (Prod -> Graphable), a
// test-file import widening candidates (fake -> Ider), and a p_test type
// qualifying (extFake).
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
// spec: code-reference-resolution / Go types implement in-repo interfaces their declared methods satisfy
func TestGoParser_TestTypesImplementInterfaces(t *testing.T) {
	ents := parseGoEntities(t, graphableFixture())
	graphable := ifaceID("Graphable", "graph/graphable.go")
	storable := ifaceID("Storable", "message/triple.go")
	want := []string{
		typeDefID(ast.TypeStruct, "Prod", "message/prod.go") + " -> " + storable,
		typeDefID(ast.TypeStruct, "TestStoredEntity", "message/storable_test.go") + " -> " + graphable,
		typeDefID(ast.TypeStruct, "TestStoredEntity", "message/storable_test.go") + " -> " + storable,
		typeDefID(ast.TypeStruct, "fake", "ingest/a_test.go") + " -> " + graphable,
	}
	sort.Strings(want)
	if got := implementsPairs(ents); !slices.Equal(got, want) {
		t.Errorf("implements pairs =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestGoParser_TestTypeImplementersInert — every uncertain test-type form
// gives no edge (D1, D3). Each package keeps a positive control (Good, Ok) so
// the exact edge set cannot pass vacuously.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_TestTypeImplementersInert(t *testing.T) {
	m := "func (%s) M() string { return \"\" }\n"
	meth := func(recv string) string { return strings.Replace(m, "%s", recv, 1) }
	ents := parseGoEntities(t, map[string]string{
		"go.mod": "module example.com/app\n",
		"p/i.go": "package p\ntype I interface { M() string }\ntype Shared struct{}\n",
		// Positive control; TI is a test-declared interface Good also
		// satisfies, which is never a target.
		"p/good_test.go": "package p\ntype Good struct{}\n" + meth("Good") + "type TI interface { M() string }\n",
		// Declared twice in one file.
		"p/dup_test.go": "package p\ntype Dup struct{}\ntype Dup struct{}\n" + meth("Dup"),
		// Declared in two test files.
		"p/x1_test.go": "package p\ntype Cross struct{}\n" + meth("Cross"),
		"p/x2_test.go": "package p\ntype Cross struct{}\n",
		// A constrained competitor first (con_linux_test.go sorts first)...
		"p/con_linux_test.go": "package p\ntype Con struct{}\n",
		"p/con_test.go":       "package p\ntype Con struct{}\n" + meth("Con"),
		// ...and after (con2_test.go sorts before con2_zz_linux_test.go).
		"p/con2_test.go":          "package p\ntype Con2 struct{}\n" + meth("Con2"),
		"p/con2_zz_linux_test.go": "package p\ntype Con2 struct{}\n",
		// Declared only under a //go:build line.
		"p/tag_test.go": "//go:build integration\n\npackage p\ntype Tag struct{}\n" + meth("Tag"),
		// A name production also declares.
		"p/shared_test.go": "package p\ntype Shared struct{}\n" + meth("Shared"),
		// A method declared twice, and one declared only in a constrained file.
		"p/dm1_test.go":      "package p\ntype DM struct{}\n" + meth("DM"),
		"p/dm2_test.go":      "package p\n" + meth("DM"),
		"p/cm_test.go":       "package p\ntype CM struct{}\n",
		"p/cm_linux_test.go": "package p\n" + meth("CM"),
		// A sibling test shadows the predeclared string: Sh's M returns that
		// type, not the built-in, so Sh does not implement S.
		"s/s.go":           "package s\ntype S interface { M() string }\n",
		"s/shadow_test.go": "package s\ntype string int\n",
		"s/sh_test.go":     "package s\ntype Sh struct{}\n" + meth("Sh"),
	})
	want := []string{typeDefID(ast.TypeStruct, "Good", "p/good_test.go") + " -> " + ifaceID("I", "p/i.go")}
	if got := implementsPairs(ents); !slices.Equal(got, want) {
		t.Errorf("implements pairs =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestGoParser_TestTypeSignaturesBindUniquely — on the test path a qualifier
// binds through exactly one import of the declaring file (D3): duplicate
// aliases, and an alias colliding with an unaliased package of that name in
// either import order, give no edge. The production path keeps its rule: a
// production type spelled with duplicate aliases, the matching one first,
// keeps the edge it has on main (resolveQualifier binds the first alias).
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
// spec: code-reference-resolution / Go types implement in-repo interfaces their declared methods satisfy
func TestGoParser_TestTypeSignaturesBindUniquely(t *testing.T) {
	ents := parseGoEntities(t, map[string]string{
		"go.mod":            "module example.com/app\n",
		"message/triple.go": "package message\ntype Triple struct{}\n",
		"other/other.go":    "package other\ntype Triple struct{}\n",
		"r/g.go":            "package r\nimport \"example.com/app/message\"\ntype G interface { T() []message.Triple }\n",
		"r/ok_test.go": "package r\nimport \"example.com/app/message\"\ntype Ok struct{}\n" +
			"func (Ok) T() []message.Triple { return nil }\n",
		"r/alias_test.go": "package r\nimport (\n\tq \"example.com/app/message\"\n\tq \"example.com/app/other\"\n)\n" +
			"type A struct{}\nfunc (A) T() []q.Triple { return nil }\n",
		"r/b1_test.go": "package r\nimport (\n\tmessage \"example.com/app/other\"\n\t\"example.com/app/message\"\n)\n" +
			"type B1 struct{}\nfunc (B1) T() []message.Triple { return nil }\n",
		"r/b2_test.go": "package r\nimport (\n\t\"example.com/app/message\"\n\tmessage \"example.com/app/other\"\n)\n" +
			"type B2 struct{}\nfunc (B2) T() []message.Triple { return nil }\n",
		"r/prod.go": "package r\nimport (\n\tq \"example.com/app/message\"\n\tq \"example.com/app/other\"\n)\n" +
			"type P struct{}\nfunc (P) T() []q.Triple { return nil }\n",
	})
	g := ifaceID("G", "r/g.go")
	want := []string{
		typeDefID(ast.TypeStruct, "Ok", "r/ok_test.go") + " -> " + g,
		typeDefID(ast.TypeStruct, "P", "r/prod.go") + " -> " + g,
	}
	sort.Strings(want)
	if got := implementsPairs(ents); !slices.Equal(got, want) {
		t.Errorf("implements pairs =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestGoParser_TestFilesNeverChangeProductionImplements — a test file
// declaring a missing method on a production type and a competing type of its
// name leaves the production type's edges exactly as without it, in both
// parse orders.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_TestFilesNeverChangeProductionImplements(t *testing.T) {
	root := writeFixture(t, map[string]string{
		"go.mod": "module example.com/app\n",
		"st/st.go": "package st\ntype Getter interface { Get() string }\ntype Closer interface { Close() }\n" +
			"type Store struct{}\nfunc (s *Store) Get() string { return \"\" }\n",
		"st/st_test.go": "package st\nfunc (s *Store) Close() {}\ntype Store struct{}\n",
	})
	store := typeDefID(ast.TypeStruct, "Store", "st/st.go")
	want := []string{store + " -> " + ifaceID("Getter", "st/st.go")}
	for _, order := range [][]string{{"st/st.go", "st/st_test.go"}, {"st/st_test.go", "st/st.go"}} {
		p := NewParser(testAuthority("acme"), "proj", root)
		if got := implementsPairs(parseRels(t, p, root, order...)); !slices.Equal(got, want) {
			t.Errorf("order %v: implements pairs = %v, want %v", order, got, want)
		}
	}
}

// discoveryCounter installs a directory admission that counts how often the
// marker directory is consulted. Only importer discovery reaches the marker
// (nothing imports it or is imported by it), and each discovery admits it
// once, so the count is the number of discoveries.
func discoveryCounter(p *Parser, marker string) *atomic.Int64 {
	var n atomic.Int64
	p.SetDirAdmission(func(dir string) bool {
		if dir == marker {
			n.Add(1)
		}
		return true
	})
	return &n
}

// walkFixture is graphableFixture plus a second qualifying file in message
// (sorting before storable_test.go) and a marker directory, with graph's
// import of message held in its own file so a test can remove it.
func walkFixture() map[string]string {
	f := graphableFixture()
	f["graph/graphable.go"] = "package graph\ntype Graphable interface { EntityID() string }\n"
	f["graph/use.go"] = "package graph\nimport \"example.com/app/message\"\nvar _ message.Triple\n"
	f["message/a_test.go"] = "package message\ntype helper struct{}\nfunc (helper) Name() string { return \"\" }\n"
	f["zmarker/z.go"] = "package zmarker\n"
	return f
}

// hasEdge reports whether the parse results carry typeID -> target.
func hasEdge(results []*ast.ParseResult, typeID, target string) bool {
	for _, r := range results {
		for _, e := range r.Entities {
			if e.ID == typeID && slices.Contains(e.Implements, target) {
				return true
			}
		}
	}
	return false
}

// TestGoParser_ImportersDiscoveredOncePerWalk — Go's ParseDirectory shares
// one importer discovery among its qualifying files (D5); per-file parses
// outside a walk discover for themselves; a cold single-file parse finds the
// reverse-importer edge; and after the importing package drops its import the
// next walk omits the edge.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_ImportersDiscoveredOncePerWalk(t *testing.T) {
	root := writeFixture(t, walkFixture())
	stored := typeDefID(ast.TypeStruct, "TestStoredEntity", "message/storable_test.go")
	graphable := ifaceID("Graphable", "graph/graphable.go")

	p := NewParser(testAuthority("acme"), "proj", root)
	n := discoveryCounter(p, "zmarker")
	results, err := p.ParseDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasEdge(results, stored, graphable) {
		t.Fatalf("walk: %s lacks its Graphable edge", stored)
	}
	// Qualifying files: message/a_test.go, message/storable_test.go,
	// ingest/a_test.go (b_test.go declares no type).
	if got := n.Load(); got != 1 {
		t.Errorf("discoveries in one walk = %d, want 1", got)
	}

	cold := NewParser(testAuthority("acme"), "proj", root)
	cn := discoveryCounter(cold, "zmarker")
	res, err := cold.ParseFile(context.Background(), filepath.Join(root, "message/storable_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !hasEdge([]*ast.ParseResult{res}, stored, graphable) {
		t.Errorf("cold single-file parse: %s lacks its Graphable edge", stored)
	}
	parseRels(t, cold, root, "message/a_test.go")
	if got := cn.Load(); got != 2 {
		t.Errorf("discoveries for two standalone parses = %d, want 2", got)
	}

	if err := os.Remove(filepath.Join(root, "graph/use.go")); err != nil {
		t.Fatal(err)
	}
	results, err = p.ParseDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if hasEdge(results, stored, graphable) {
		t.Errorf("next walk after the import removal still carries %s -> Graphable", stored)
	}
}

// TestGoParser_WatchParseMidWalkSeesCurrentImporters — the interleaving the
// judge named (PR #589, comment 7460893781): a walk pauses between files
// after discovery, the importing package drops its import, and a watch parse
// of the qualifying test file omits the edge while the paused walk keeps its
// own snapshot. Channels order every step; no sleeps.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_WatchParseMidWalkSeesCurrentImporters(t *testing.T) {
	root := writeFixture(t, walkFixture())
	stored := typeDefID(ast.TypeStruct, "TestStoredEntity", "message/storable_test.go")
	graphable := ifaceID("Graphable", "graph/graphable.go")

	p := NewParser(testAuthority("acme"), "proj", root)
	paused := make(chan struct{})
	resume := make(chan struct{})
	pauseAt := filepath.Join(root, "message/a_test.go") // first qualifying file: discovery has run
	p.walkFileDone = func(path string) {
		if path == pauseAt {
			close(paused)
			<-resume
		}
	}

	type walkResult struct {
		results []*ast.ParseResult
		err     error
	}
	done := make(chan walkResult, 1)
	go func() {
		r, err := p.ParseDirectory(context.Background(), root)
		done <- walkResult{r, err}
	}()

	<-paused
	if err := os.Remove(filepath.Join(root, "graph/use.go")); err != nil {
		t.Fatal(err)
	}
	watch, err := p.ParseFile(context.Background(), filepath.Join(root, "message/storable_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if hasEdge([]*ast.ParseResult{watch}, stored, graphable) {
		t.Errorf("watch parse mid-walk carries %s -> Graphable after the import was removed", stored)
	}
	close(resume)

	w := <-done
	if w.err != nil {
		t.Fatal(w.err)
	}
	// The walk's own map is its snapshot from before the removal; the next
	// walk rebuilds it (TestGoParser_ImportersDiscoveredOncePerWalk).
	if !hasEdge(w.results, stored, graphable) {
		t.Errorf("the walk lost its snapshot: %s lacks its Graphable edge", stored)
	}
}

// TestGoParser_TestTypeMethodCompetitors — review round 1 finding 1. A needed
// method counts only when it is the sole declaration in any build: a
// production competitor (plain, Linux-only, or with a parenthesized
// receiver) and a test competitor spelled with parentheses each give no edge,
// for value and pointer receivers; a parenthesized sole receiver keeps the
// edge.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_TestTypeMethodCompetitors(t *testing.T) {
	ents := parseGoEntities(t, map[string]string{
		"go.mod": "module example.com/app\n",
		"m/i.go": "package m\ntype I interface { M() }\n",
		// Sole declarations: plain and three parenthesized spellings.
		"m/sole_test.go": "package m\n" +
			"type SoleVal struct{}\nfunc (SoleVal) M() {}\n" +
			"type ParenVal struct{}\nfunc (_ (ParenVal)) M() {}\n" +
			"type ParenPtr struct{}\nfunc (_ *(ParenPtr)) M() {}\n" +
			"type ParenPtr2 struct{}\nfunc (_ (*ParenPtr2)) M() {}\n",
		// Test competitors spelled with parentheses in a Linux-only test file.
		"m/dup_test.go":       "package m\ntype DupVal struct{}\nfunc (DupVal) M() {}\ntype DupPtr struct{}\nfunc (_ *DupPtr) M() {}\n",
		"m/dup_linux_test.go": "package m\nfunc (_ (DupVal)) M() {}\nfunc (_ (*DupPtr)) M() {}\n",
		// Production competitors: ordinary, Linux-only, parenthesized.
		"m/comp_test.go": "package m\n" +
			"type ProdVal struct{}\nfunc (ProdVal) M() {}\n" +
			"type ProdPtrL struct{}\nfunc (_ *ProdPtrL) M() {}\n" +
			"type ProdParen struct{}\nfunc (ProdParen) M() {}\n",
		"m/p.go":       "package m\nfunc (ProdVal) M() {}\nfunc (_ (ProdParen)) M() {}\n",
		"m/p_linux.go": "package m\nfunc (_ *ProdPtrL) M() {}\n",
	})
	i := ifaceID("I", "m/i.go")
	want := []string{
		typeDefID(ast.TypeStruct, "ParenPtr", "m/sole_test.go") + " -> " + i,
		typeDefID(ast.TypeStruct, "ParenPtr2", "m/sole_test.go") + " -> " + i,
		typeDefID(ast.TypeStruct, "ParenVal", "m/sole_test.go") + " -> " + i,
		typeDefID(ast.TypeStruct, "SoleVal", "m/sole_test.go") + " -> " + i,
	}
	sort.Strings(want)
	if got := implementsPairs(ents); !slices.Equal(got, want) {
		t.Errorf("implements pairs =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestGoParser_IgnoredFilesNeverHideTestImplementers — review round 1
// finding 2. Files the go tool does not compile into the package (an
// `_`-prefixed or dot-prefixed name, a `package documentation` file) declare
// nothing that competes with a test type or shadows a predeclared name.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_IgnoredFilesNeverHideTestImplementers(t *testing.T) {
	ents := parseGoEntities(t, map[string]string{
		"go.mod":         "module example.com/app\n",
		"n/i.go":         "package n\ntype I interface { M() string }\n",
		"n/fake_test.go": "package n\ntype Fake struct{}\nfunc (Fake) M() string { return \"\" }\n",
		"n/_example.go":  "package n\ntype Fake int\n",
		"n/.shadow.go":   "package n\ntype string int\n",
		"n/doc.go":       "package documentation\ntype Fake struct{}\n",
	})
	want := []string{typeDefID(ast.TypeStruct, "Fake", "n/fake_test.go") + " -> " + ifaceID("I", "n/i.go")}
	if got := implementsPairs(ents); !slices.Equal(got, want) {
		t.Errorf("implements pairs =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// d2Fixture adds importers of message to graphableFixture, each declaring an
// interface TestStoredEntity satisfies: testdata and `_` directories (the
// owning source's admission decides), vendor and hidden directories (never
// searched), and a genuine nested module (another module). graph's go.mod is
// a link that leaves the root, which the module resolver ignores, so graph
// stays in the root module. It returns the root.
func d2Fixture(t *testing.T) string {
	t.Helper()
	named := func(pkg string) string {
		return "package " + pkg + "\nimport \"example.com/app/message\"\nvar _ message.Triple\n" +
			"type Named interface { EntityID() string }\n"
	}
	f := graphableFixture()
	f["testdata/td/td.go"] = named("td")
	f["_under/u.go"] = named("u")
	f["vendor/example.com/lib/lib.go"] = named("lib")
	f[".hidden/h.go"] = named("h")
	f["nested/go.mod"] = "module example.com/app/nested\n"
	f["nested/n.go"] = named("n")
	root := writeFixture(t, f)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "go.mod"), []byte("module example.com/elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "go.mod"), filepath.Join(root, "graph", "go.mod")); err != nil {
		t.Fatal(err)
	}
	return root
}

// d2Want is TestStoredEntity's exact edge set over d2Fixture when testdata
// and `_` directories are admitted.
func d2Want(id func(name, file string) string) []string {
	want := []string{
		id("Graphable", "graph/graphable.go"),
		id("Storable", "message/triple.go"),
		id("Named", "testdata/td/td.go"),
		id("Named", "_under/u.go"),
	}
	sort.Strings(want)
	return want
}

// TestGoParser_ImporterDiscoveryFollowsD2 — review round 1 finding 3, for the
// standalone parser (no owning source: every directory but vendor is
// admitted). Literal oracle: the four interfaces of d2Want and none of the
// vendor, hidden or nested-module ones.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_ImporterDiscoveryFollowsD2(t *testing.T) {
	root := d2Fixture(t)
	p := NewParser(testAuthority("acme"), "proj", root)
	res, err := p.ParseFile(context.Background(), filepath.Join(root, "message/storable_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range res.Entities {
		if e.Name == "TestStoredEntity" {
			got = append(got, e.Implements...)
		}
	}
	sort.Strings(got)
	if want := d2Want(ifaceID); !slices.Equal(got, want) {
		t.Errorf("TestStoredEntity implements =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestGoParser_ImporterDiscoveryHonorsCancellation — review round 1 finding
// 4. The parse context is canceled when discovery admits its first directory
// (aaa, which only discovery reaches): the walk admits no further directory,
// the cold parse and the bulk walk both fail with the cancellation, and a
// later parse in the same walk scope rediscovers instead of reading a partial
// map.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_ImporterDiscoveryHonorsCancellation(t *testing.T) {
	f := walkFixture()
	f["aaa/a.go"] = "package aaa\n"
	root := writeFixture(t, f)
	stored := typeDefID(ast.TypeStruct, "TestStoredEntity", "message/storable_test.go")
	graphable := ifaceID("Graphable", "graph/graphable.go")

	// cancelAtFirst installs an admission that cancels on its first sight of
	// aaa while armed, and counts every admission made after that.
	cancelAtFirst := func(p *Parser, cancel context.CancelFunc) (after, aaa *atomic.Int64, armed *atomic.Bool) {
		after, aaa, armed = new(atomic.Int64), new(atomic.Int64), new(atomic.Bool)
		armed.Store(true)
		var fired atomic.Bool
		p.SetDirAdmission(func(dir string) bool {
			if fired.Load() {
				after.Add(1)
			}
			if dir == "aaa" {
				aaa.Add(1)
				if armed.Load() && !fired.Load() {
					fired.Store(true)
					cancel()
				}
			}
			return true
		})
		return after, aaa, armed
	}

	t.Run("cold", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		p := NewParser(testAuthority("acme"), "proj", root)
		after, _, _ := cancelAtFirst(p, cancel)
		_, err := p.ParseFile(ctx, filepath.Join(root, "message/storable_test.go"))
		if !errors.Is(err, context.Canceled) {
			t.Errorf("cold parse err = %v, want context.Canceled", err)
		}
		if n := after.Load(); n != 0 {
			t.Errorf("discovery admitted %d directories after the cancellation, want 0", n)
		}
	})
	t.Run("bulk", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		p := NewParser(testAuthority("acme"), "proj", root)
		after, _, _ := cancelAtFirst(p, cancel)
		if _, err := p.ParseDirectory(ctx, root); !errors.Is(err, context.Canceled) {
			t.Errorf("ParseDirectory err = %v, want context.Canceled", err)
		}
		if n := after.Load(); n != 0 {
			t.Errorf("discovery admitted %d directories after the cancellation, want 0", n)
		}
	})
	t.Run("no partial map", func(t *testing.T) {
		scoped := ast.WithWalkScope(context.Background())
		ctx, cancel := context.WithCancel(scoped)
		defer cancel()
		p := NewParser(testAuthority("acme"), "proj", root)
		_, aaa, armed := cancelAtFirst(p, cancel)
		if _, err := p.ParseFile(ctx, filepath.Join(root, "message/storable_test.go")); !errors.Is(err, context.Canceled) {
			t.Fatalf("first parse err = %v, want context.Canceled", err)
		}
		armed.Store(false)
		res, err := p.ParseFile(scoped, filepath.Join(root, "message/storable_test.go"))
		if err != nil {
			t.Fatal(err)
		}
		if !hasEdge([]*ast.ParseResult{res}, stored, graphable) {
			t.Errorf("the second parse in the scope lacks %s -> Graphable", stored)
		}
		if n := aaa.Load(); n != 2 {
			t.Errorf("aaa admitted %d times, want 2 (the canceled map was not kept)", n)
		}
	})
}

// TestGoParser_MalformedReceiversGiveNoEdge — review round 2 finding 1. Only
// a legal receiver (one field, at most one name, T or *T with parentheses
// around the whole or the pointee) declares a method on the test type. The
// reviewer's four shapes and three more of mine each give no edge; nested
// parentheses around a legal receiver keep it.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_MalformedReceiversGiveNoEdge(t *testing.T) {
	ents := parseGoEntities(t, map[string]string{
		"go.mod": "module example.com/app\n",
		"r/i.go": "package r\ntype I interface { M() }\ntype Other struct{}\n",
		"r/bad_test.go": "package r\n" +
			"type DoubleStar struct{}\nfunc (r **DoubleStar) M() {}\n" +
			"type StarParenStar struct{}\nfunc (r *(*StarParenStar)) M() {}\n" +
			"type TwoNames struct{}\nfunc (a, b TwoNames) M() {}\n" +
			"type TwoFields struct{}\nfunc (a TwoFields, b Other) M() {}\n" +
			"type Indexed struct{}\nfunc (r Indexed[int]) M() {}\n" +
			"type Qualified struct{}\nfunc (r *r.Qualified) M() {}\n" +
			"type Array struct{}\nfunc (r [2]Array) M() {}\n",
		"r/good_test.go": "package r\n" +
			"type Nested struct{}\nfunc (r ((*(Nested)))) M() {}\n" +
			"type NamedParen struct{}\nfunc (r (*(NamedParen))) M() {}\n",
	})
	i := ifaceID("I", "r/i.go")
	want := []string{
		typeDefID(ast.TypeStruct, "NamedParen", "r/good_test.go") + " -> " + i,
		typeDefID(ast.TypeStruct, "Nested", "r/good_test.go") + " -> " + i,
	}
	if got := implementsPairs(ents); !slices.Equal(got, want) {
		t.Errorf("implements pairs =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// appModule is graphableFixture's message/graph shape as a module at prefix
// (a directory under the root, with its own go.mod named path).
func appModule(f map[string]string, prefix, path string) {
	f[prefix+"/go.mod"] = "module " + path + "\n"
	f[prefix+"/message/triple.go"] = "package message\ntype Triple struct{}\n"
	f[prefix+"/message/storable_test.go"] = "package message\ntype TestStoredEntity struct{}\n" +
		"func (t *TestStoredEntity) EntityID() string { return \"\" }\n"
	f[prefix+"/graph/graphable.go"] = "package graph\nimport \"" + path + "/message\"\nvar _ message.Triple\n" +
		"type Graphable interface { EntityID() string }\n"
}

// storedEdgeIn reports whether the TestStoredEntity of module prefix carries
// the Graphable edge of the same module.
func storedEdgeIn(results []*ast.ParseResult, prefix string) bool {
	return hasEdge(results, typeDefID(ast.TypeStruct, "TestStoredEntity", prefix+"/message/storable_test.go"),
		ifaceID("Graphable", prefix+"/graph/graphable.go"))
}

// TestGoParser_DiscoveryStartsOnlyInAdmittedModules — review round 2 finding
// 3 through Go's ParseDirectory. A module's reverse importers are searched
// only when its own path from the root passes D2: an ordinary nested module
// and one under testdata (admitted by this standalone parser) keep the edge;
// modules under vendor/, .hidden/ and an ancestor the admission refuses
// (excluded/) get none, and so does one under a nested git root when no
// owning source decides (my case, parsed cold since the walk skips it).
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_DiscoveryStartsOnlyInAdmittedModules(t *testing.T) {
	f := map[string]string{}
	appModule(f, "mod", "example.com/mod")
	appModule(f, "testdata/app", "example.com/td")
	appModule(f, "vendor/example.com/app", "example.com/app")
	appModule(f, ".hidden/app", "example.com/hidden")
	appModule(f, "excluded/app", "example.com/excluded")
	// An importer in the refused module's own root directory: only the
	// walk's admission of its starting directory keeps it out.
	f["excluded/app/root.go"] = "package app\nimport \"example.com/excluded/message\"\nvar _ message.Triple\n" +
		"type Named interface { EntityID() string }\n"
	appModule(f, "gitsub/app", "example.com/gitsub")
	f["gitsub/.git/HEAD"] = "ref: refs/heads/main\n"
	root := writeFixture(t, f)
	p := NewParser(testAuthority("acme"), "proj", root)
	p.SetDirAdmission(func(dir string) bool { return strings.Split(filepath.ToSlash(dir), "/")[0] != "excluded" })
	results, err := p.ParseDirectory(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	for prefix, want := range map[string]bool{
		"mod": true, "testdata/app": true,
		"vendor/example.com/app": false, ".hidden/app": false, "excluded/app": false,
	} {
		if got := storedEdgeIn(results, prefix); got != want {
			t.Errorf("%s: TestStoredEntity -> Graphable = %v, want %v", prefix, got, want)
		}
		if want {
			continue
		}
		// A refused module's test type has no candidates beyond its own
		// package and production imports, which declare no interface.
		stored := typeDefID(ast.TypeStruct, "TestStoredEntity", prefix+"/message/storable_test.go")
		for _, r := range results {
			for _, e := range r.Entities {
				if e.ID == stored && len(e.Implements) != 0 {
					t.Errorf("%s: TestStoredEntity implements %v, want none", prefix, e.Implements)
				}
			}
		}
	}
	// With no owning source the parser's own rule refuses a nested git root.
	bare := NewParser(testAuthority("acme"), "proj", root)
	res, err := bare.ParseFile(context.Background(), filepath.Join(root, "gitsub/app/message/storable_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if storedEdgeIn([]*ast.ParseResult{res}, "gitsub/app") {
		t.Error("gitsub/app (under a nested git root): TestStoredEntity -> Graphable emitted")
	}
}

// TestGoParser_DiscoveryNeverReadsExcludedModules — review round 2 finding 3
// and the judge's ruling on round 3: admission precedes module lookup, both
// for the directories discovery visits and for the targets of their imports,
// so discovery from the root module never reads the go.mod of a directory the
// admission refuses, even when an admitted package imports it.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_DiscoveryNeverReadsExcludedModules(t *testing.T) {
	f := graphableFixture()
	// An admitted bridge imports the excluded module through a local replace,
	// an ordinary multi-module layout (judge ruling, comment 7462014588).
	f["go.mod"] = "module example.com/app\n\nrequire example.com/app/excluded v0.0.0\n\n" +
		"replace example.com/app/excluded => ./excluded\n"
	f["excluded/go.mod"] = "module example.com/app/excluded\n"
	f["excluded/x.go"] = "package excluded\n"
	f["bridge/bridge.go"] = "package bridge\nimport \"example.com/app/excluded\"\n"
	root := writeFixture(t, f)
	p := NewParser(testAuthority("acme"), "proj", root)
	p.SetDirAdmission(func(dir string) bool { return strings.Split(filepath.ToSlash(dir), "/")[0] != "excluded" })
	res, err := p.ParseFile(context.Background(), filepath.Join(root, "message/storable_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !hasEdge([]*ast.ParseResult{res}, typeDefID(ast.TypeStruct, "TestStoredEntity", "message/storable_test.go"),
		ifaceID("Graphable", "graph/graphable.go")) {
		t.Fatal("positive control: TestStoredEntity lacks its Graphable edge")
	}
	if _, read := p.modCache["excluded"]; read {
		t.Error("discovery looked up the module of excluded/, which the admission refuses")
	}
}

// TestGoParser_CancellationInFinalCallback — review round 2 finding 4: a
// cancellation in the admission of the lexically last directory (zzz_last)
// still fails the parse, cold and walk-scoped, and the walk scope keeps no
// map: after graph drops its import, a retry in the same live scope omits the
// edge.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_CancellationInFinalCallback(t *testing.T) {
	f := walkFixture()
	// zzz_last must be empty: any file in it would be a later walk entry,
	// where the per-entry check already stops.
	mkLast := func(root string) {
		if err := os.Mkdir(filepath.Join(root, "zzz_last"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	stored := typeDefID(ast.TypeStruct, "TestStoredEntity", "message/storable_test.go")
	graphable := ifaceID("Graphable", "graph/graphable.go")
	cancelAtLast := func(p *Parser, cancel context.CancelFunc, armed *atomic.Bool) {
		p.SetDirAdmission(func(dir string) bool {
			if dir == "zzz_last" && armed.Load() {
				armed.Store(false)
				cancel()
			}
			return true
		})
	}

	t.Run("cold", func(t *testing.T) {
		root := writeFixture(t, f)
		mkLast(root)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		p := NewParser(testAuthority("acme"), "proj", root)
		var armed atomic.Bool
		armed.Store(true)
		cancelAtLast(p, cancel, &armed)
		if _, err := p.ParseFile(ctx, filepath.Join(root, "message/storable_test.go")); !errors.Is(err, context.Canceled) {
			t.Errorf("cold parse err = %v, want context.Canceled", err)
		}
		if armed.Load() {
			t.Fatal("discovery never reached zzz_last")
		}
	})
	t.Run("walk scope keeps nothing", func(t *testing.T) {
		root := writeFixture(t, f)
		mkLast(root)
		scoped := ast.WithWalkScope(context.Background())
		ctx, cancel := context.WithCancel(scoped)
		defer cancel()
		p := NewParser(testAuthority("acme"), "proj", root)
		var armed atomic.Bool
		armed.Store(true)
		cancelAtLast(p, cancel, &armed)
		if _, err := p.ParseFile(ctx, filepath.Join(root, "message/storable_test.go")); !errors.Is(err, context.Canceled) {
			t.Fatalf("scoped parse err = %v, want context.Canceled", err)
		}
		if err := os.Remove(filepath.Join(root, "graph/use.go")); err != nil {
			t.Fatal(err)
		}
		res, err := p.ParseFile(scoped, filepath.Join(root, "message/storable_test.go"))
		if err != nil {
			t.Fatal(err)
		}
		if hasEdge([]*ast.ParseResult{res}, stored, graphable) {
			t.Errorf("retry in the live scope kept %s -> Graphable from the canceled discovery", stored)
		}
	})
}
