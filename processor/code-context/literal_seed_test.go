package codecontext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
	"github.com/c360studio/semsource/source/ast/ts"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// literalFixture parses Go source with the real parser and loads every
// entity's triples into a MemGraph. The lookup is the requirement's reference:
// graph-index lists the holders of the value's partition predicate, then keeps
// those holding a triple on it equal to the value byte for byte.
func literalFixture(t *testing.T, code string) (*fusiontest.MemGraph, map[string]string, literalLookup, *int) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "lits.go")
	if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := golang.NewParser(entityid.Authority{Org: "o", Platform: "semsource"}, "lits", dir).ParseFile(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	return parsedLiteralFixture(res)
}

// parsedLiteralFixture loads parse results, of any language, as literalFixture
// does; file entities are left out.
func parsedLiteralFixture(results ...*ast.ParseResult) (*fusiontest.MemGraph, map[string]string, literalLookup, *int) {
	g := fusiontest.NewMemGraph()
	ids := map[string]string{}
	var entities []*ast.CodeEntity
	for _, res := range results {
		for _, e := range res.Entities {
			if e == res.FileEntity {
				continue
			}
			entities = append(entities, e)
			ids[e.Name] = e.ID
			g.AddEntity(e.ID, map[string]any{})
			for _, tr := range e.Triples() {
				g.AddTriple(tr)
			}
		}
	}
	calls := 0
	lookup := func(_ context.Context, value string) ([]string, error) {
		calls++
		var out []string
		for _, e := range entities {
			for _, tr := range e.Triples() {
				if tr.Predicate == ast.LiteralPredicate(value) && tr.Object == value {
					out = append(out, e.ID)
					break
				}
			}
		}
		return out, nil
	}
	return g, ids, lookup, &calls
}

const literalCode = "package p\n\n" +
	"func QueryVerbs() []string { return []string{\"graph.query.entity\", \"graph.query.batch\"} }\n\n" +
	"type ManifestSource struct {\n" +
	"\tInterval string `json:\"index_interval,omitempty\"`\n" +
	"\tSkip string `json:\"-\"`\n" +
	"}\n\n" +
	"var a, b = \"x\", \"y\"\n"

func seedNames(t *testing.T, c fusion.RetrievalClient, ids map[string]string, q fusion.ResolveQuery) []string {
	t.Helper()
	res, err := c.Resolve(context.Background(), q)
	if err != nil {
		t.Fatalf("resolve %q: %v", q.Query, err)
	}
	byID := map[string]string{}
	for name, id := range ids {
		byID[id] = name
	}
	var names []string
	for _, s := range res.Seeds {
		names = append(names, byID[s.ID])
	}
	return names
}

// TestLiteralSeeds pins go-literal-search D3 on parser output: a held literal
// or normalized tag key seeds its holder; a prefix, case variant, raw tag or
// ignored tag does not; x finds a alone.
// spec: fusion-gateway / Code search finds Go symbols by the string literals and struct tags they hold
func TestLiteralSeeds(t *testing.T) {
	g, ids, lookup, _ := literalFixture(t, literalCode)
	c := literalSeedClient{RetrievalClient: g, lookup: lookup}
	sym := func(q string) fusion.ResolveQuery {
		return fusion.ResolveQuery{Query: q, Mode: fusion.ResolveModeSymbol}
	}

	cases := map[string][]string{
		"graph.query.entity":              {"QueryVerbs"},
		"  graph.query.entity ":           {"QueryVerbs"},
		`json:"index_interval"`:           {"ManifestSource"},
		"x":                               {"a"},
		"graph.query":                     nil,
		"Graph.Query.Entity":              nil,
		`json:"index_interval,omitempty"`: nil,
		`json:"-"`:                        nil,
		"-":                               nil,
	}
	for q, want := range cases {
		if got := seedNames(t, c, ids, sym(q)); !slices.Equal(got, want) {
			t.Errorf("search %q seeds %v, want %v", q, got, want)
		}
	}

	// A name hit stays first and is not repeated.
	g.SetResolve("QueryVerbs", ids["QueryVerbs"])
	g.SetResolve("graph.query.batch", ids["a"])
	if got := seedNames(t, c, ids, sym("graph.query.batch")); !slices.Equal(got, []string{"a", "QueryVerbs"}) {
		t.Errorf("name hit then literal = %v, want [a QueryVerbs]", got)
	}
	g.SetResolve("x", ids["a"])
	if got := seedNames(t, c, ids, sym("x")); !slices.Equal(got, []string{"a"}) {
		t.Errorf("already seeded holder repeated: %v", got)
	}
}

// TestLiteralPartitionCollision pins go-literal-search D1's exactness: two
// values hashed to one partition predicate share it, and searching one finds
// only its own holder.
// spec: fusion-gateway / Code search finds Go symbols by the string literals and struct tags they hold
func TestLiteralPartitionCollision(t *testing.T) {
	a, b := "collide-0", ""
	for i := 1; b == ""; i++ {
		if v := fmt.Sprintf("collide-%d", i); ast.LiteralPredicate(v) == ast.LiteralPredicate(a) {
			b = v
		}
	}
	code := fmt.Sprintf("package p\n\nfunc A() string { return %q }\n\nfunc B() string { return %q }\n", a, b)
	g, ids, lookup, _ := literalFixture(t, code)
	c := literalSeedClient{RetrievalClient: g, lookup: lookup}
	for q, want := range map[string]string{a: "A", b: "B"} {
		got := seedNames(t, c, ids, fusion.ResolveQuery{Query: q, Mode: fusion.ResolveModeSymbol})
		if !slices.Equal(got, []string{want}) {
			t.Errorf("search %q (partition %s) seeds %v, want [%s]", q, ast.LiteralPredicate(q), got, want)
		}
	}
}

// TestLiteralSeedsFilters pins the holder filters and skips: a removed
// symbol, another repository or scope, a full answer, and a query no stored
// value can equal send or keep nothing.
// spec: fusion-gateway / Code search finds Go symbols by the string literals and struct tags they hold
func TestLiteralSeedsFilters(t *testing.T) {
	g, ids, lookup, calls := literalFixture(t, literalCode)
	c := literalSeedClient{RetrievalClient: g, lookup: lookup}
	q := fusion.ResolveQuery{Query: "graph.query.entity", Mode: fusion.ResolveModeSymbol}

	if got := seedNames(t, c, ids, fusion.ResolveQuery{Query: q.Query, Mode: q.Mode, Scope: []string{"o.semsource.other.golang"}}); got != nil {
		t.Errorf("out-of-scope holder seeded: %v", got)
	}
	ctx := withRepository(context.Background(), "another-repo")
	if res, err := c.Resolve(ctx, q); err != nil || len(res.Seeds) != 0 {
		t.Errorf("other-repository holder seeded: %v %v", res.Seeds, err)
	}

	*calls = 0
	for _, skip := range []string{"", "   ", string(make([]byte, ast.MaxLiteralBytes+1))} {
		seedNames(t, c, ids, fusion.ResolveQuery{Query: skip, Mode: fusion.ResolveModeSymbol})
	}
	g.SetResolve("full", ids["a"])
	seedNames(t, c, ids, fusion.ResolveQuery{Query: "full", Mode: fusion.ResolveModeSymbol, Limit: 1})
	if *calls != 0 {
		t.Errorf("lookup sent %d times for queries that cannot add a seed", *calls)
	}

	removed := ids["QueryVerbs"]
	g.AddTriple(tripleOf(removed, source.EntityLifecycleStale, graph.LifecycleReasonSymbolRemoved))
	if got := seedNames(t, c, ids, q); got != nil {
		t.Errorf("removed holder seeded: %v", got)
	}
}

// TestLiteralSeedsFailure pins D5: a failed lookup fails the resolve rather
// than answering the other seeds alone.
// spec: fusion-gateway / Code search finds Go symbols by the string literals and struct tags they hold
func TestLiteralSeedsFailure(t *testing.T) {
	g, ids, _, _ := literalFixture(t, literalCode)
	g.SetResolve("graph.query.entity", ids["a"])
	boom := errors.New("graph.query.predicate: timeout")
	c := literalSeedClient{RetrievalClient: g, lookup: func(context.Context, string) ([]string, error) { return nil, boom }}
	if _, err := c.Resolve(context.Background(), fusion.ResolveQuery{Query: "graph.query.entity", Mode: fusion.ResolveModeSymbol}); !errors.Is(err, boom) {
		t.Errorf("failed lookup returned %v, want the lookup's error", err)
	}
}

// TestLiteralSeedsOnlyOnSearch pins D3 end to end through serve: search finds
// the holder, while context and impact keep their exact miss.
// spec: fusion-gateway / Code search finds Go symbols by the string literals and struct tags they hold
func TestLiteralSeedsOnlyOnSearch(t *testing.T) {
	g, ids, lookup, calls := literalFixture(t, literalCode)
	resolver := fusion.NewBodyResolver(fusion.MapStoreResolver{graph.BodyStoreInstance: fusiontest.NewMemStore()})
	c := &Component{
		name: "code-context", lensKind: "code", subjectRoot: "code.v1.",
		graph: g, logger: slog.Default(), running: true, startTime: time.Now(),
	}
	if err := c.setEngines(seedClients(g, "code", lookup), resolver, slog.Default()); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(fusion.Request{Query: "graph.query.entity"})
	got := decodeResp(t, mustServe(t, c, "search", body))
	if len(got.Nodes) != 1 || got.Nodes[0].Name != "QueryVerbs" {
		t.Errorf("search nodes = %+v, want QueryVerbs", got.Nodes)
	}
	if *calls != 1 {
		t.Fatalf("search sent %d lookups, want 1", *calls)
	}
	// A folded name hit leaves room for more seeds, so a decorated file verb
	// would look the literal up here too.
	g.SetResolve("graph.query.entity", ids["a"])
	for _, verb := range []string{"file", "context", "callers", "callees", "impact"} {
		*calls = 0
		mustServe(t, c, verb, body)
		if *calls != 0 {
			t.Errorf("%s sent %d literal lookups, want none", verb, *calls)
		}
	}
	if got := decodeResp(t, mustServe(t, c, "file", body)); len(got.Nodes) == 0 || got.Nodes[0].Name != "a" {
		t.Errorf("file nodes = %+v, want the folded hit a alone", got.Nodes)
	} else if len(got.Nodes) != 1 {
		t.Errorf("file nodes = %+v, want no literal holder", got.Nodes)
	}
}

func tripleOf(subject, predicate string, object any) message.Triple {
	return message.Triple{Subject: subject, Predicate: predicate, Object: object}
}

// TestLiteralSeedsTypeScript pins ts-literal-search: a TypeScript holder is
// seeded by the same lookup as a Go holder, so a route finds both halves of a
// contract, and a literal only TypeScript holds is not a miss.
// spec: fusion-gateway / Code search finds TypeScript, JavaScript and Svelte literal holders
func TestLiteralSeedsTypeScript(t *testing.T) {
	dir := t.TempDir()
	auth := entityid.Authority{Org: "o", Platform: "semsource"}
	goPath := filepath.Join(dir, "mux.go")
	tsPath := filepath.Join(dir, "runStatusApi.ts")
	if err := os.WriteFile(goPath, []byte("package p\n\nfunc prepareFullMux() string { return \"/graph/triples\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tsPath, []byte("export const TRIPLES_ENDPOINT = \"/graph/triples\";\nexport const FLOWS = `${base}/flowbuilder/flows`;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	goRes, err := golang.NewParser(auth, "lits", dir).ParseFile(context.Background(), goPath)
	if err != nil {
		t.Fatal(err)
	}
	tsRes, err := ts.NewParser(auth, "lits", dir).ParseFile(context.Background(), tsPath)
	if err != nil {
		t.Fatal(err)
	}
	g, ids, lookup, _ := parsedLiteralFixture(goRes, tsRes)
	c := literalSeedClient{RetrievalClient: g, lookup: lookup}
	q := func(s string) fusion.ResolveQuery {
		return fusion.ResolveQuery{Query: s, Mode: fusion.ResolveModePrefix}
	}

	got := seedNames(t, c, ids, q("/graph/triples"))
	slices.Sort(got)
	if !slices.Equal(got, []string{"TRIPLES_ENDPOINT", "prepareFullMux"}) {
		t.Errorf("/graph/triples seeds %v, want both halves", got)
	}
	if got := seedNames(t, c, ids, q("/flowbuilder/flows")); !slices.Equal(got, []string{"FLOWS"}) {
		t.Errorf("/flowbuilder/flows seeds %v, want [FLOWS]", got)
	}
}
