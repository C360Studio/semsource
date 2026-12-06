package golang

import (
	"context"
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

// TestGoParser_ImportersFollowWalkRules — importer discovery skips what the
// source walk skips (D2): a hidden, `_`-prefixed or testdata directory and a
// nested module each import message and declare an interface
// TestStoredEntity satisfies, and none becomes a candidate.
//
// spec: code-reference-resolution / Go internal test types implement production interfaces by the same rule
func TestGoParser_ImportersFollowWalkRules(t *testing.T) {
	f := graphableFixture()
	iface := func(pkg string) string {
		return "package " + pkg + "\nimport \"example.com/app/message\"\nvar _ message.Triple\n" +
			"type Named interface { EntityID() string }\n"
	}
	f[".hidden/h.go"] = iface("h")
	f["_skip/s.go"] = iface("s")
	f["testdata/td.go"] = iface("td")
	f["nested/go.mod"] = "module example.com/app/nested\n"
	f["nested/n.go"] = iface("n")
	ents := parseGoEntities(t, f)
	stored := typeDefID(ast.TypeStruct, "TestStoredEntity", "message/storable_test.go")
	var got []string
	for _, pair := range implementsPairs(ents) {
		if strings.HasPrefix(pair, stored+" -> ") {
			got = append(got, pair)
		}
	}
	want := []string{
		stored + " -> " + ifaceID("Graphable", "graph/graphable.go"),
		stored + " -> " + ifaceID("Storable", "message/triple.go"),
	}
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Errorf("TestStoredEntity edges =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
