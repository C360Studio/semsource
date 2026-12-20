package codecontext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	"github.com/c360studio/semsource/source/fusion/lens/code"
	"github.com/c360studio/semsource/source/fusion/lens/docs"
)

const (
	depSeed   = "acme.semsource-1a2b3c.github-com-acme-engine.golang.function.NewDecoder"
	depPrefix = "acme.semsource-1a2b3c."
)

// incomingGraph overrides the incoming neighbors read of one seed, so a test
// controls edge order, damage and failure; every other read is MemGraph's.
type incomingGraph struct {
	*fusiontest.MemGraph
	seed     string
	incoming fusion.Neighbors
	err      error
	reads    int
}

func (g *incomingGraph) Neighbors(ctx context.Context, id string, preds []string, dir fusion.Direction) (fusion.Neighbors, error) {
	g.reads++
	if id == g.seed && dir == fusion.Incoming {
		return g.incoming, g.err
	}
	return g.MemGraph.Neighbors(ctx, id, preds, dir)
}

// addFunc adds a function entity in system at path:line, marked test code when test.
func addFunc(g *fusiontest.MemGraph, system, name, path string, line int, test bool) string {
	id := depPrefix + system + ".golang.function." + name
	props := map[string]any{
		ast.DcTitle: name, ast.CodeType: "function", ast.CodePath: path, ast.CodeStartLine: line,
	}
	if test {
		props[ast.CodeTest] = "true"
	}
	g.AddEntity(id, props)
	return id
}

func seedResponse() fusion.Response {
	return fusion.Response{Nodes: []fusion.Node{{Name: "NewDecoder", Handle: depSeed}}}
}

// coverGoFunctions marks the Go function row as recording every use for the
// test's duration, note unchanged, so a test can show what read failures do to
// a seed that would otherwise be complete. No row records every use in
// production (#711); tests in this package do not run in parallel.
func coverGoFunctions(t *testing.T) {
	t.Helper()
	k := coverageKey{"golang", string(ast.TypeFunction)}
	old := coverage[k]
	row := old
	row.recordsEveryUse = true
	coverage[k] = row
	t.Cleanup(func() { coverage[k] = old })
}

// spec: fusion-gateway / An impact request can page its seeds' direct dependents
func TestImpactDependentsEntryCarriesHandleAndRepository(t *testing.T) {
	g := fusiontest.NewMemGraph()
	g.AddEntity(depSeed, map[string]any{ast.DcTitle: "NewDecoder", ast.CodeType: "function", ast.CodePath: "message/decoder.go"})
	g.SetResolve("NewDecoder", depSeed)
	caller := addFunc(g, "github-com-acme-engine", "Initialize", "processor/graph-ingest/component.go", 88, false)
	g.AddEdge(caller, ast.CodeCalls, depSeed)
	c := newTestComponent("code", g, fusiontest.NewMemStore())

	raw := mustServe(t, c, "impact", []byte(`{"query":"NewDecoder","dependents":{}}`))
	var got struct {
		Dependents map[string]json.RawMessage `json:"dependents"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := `{"entries":[{"role":"caller","name":"Initialize","kind":"function",` +
		`"path":"processor/graph-ingest/component.go","line":88,` +
		`"handle":"acme.semsource-1a2b3c.github-com-acme-engine.golang.function.Initialize",` +
		`"repository":"github-com-acme-engine","test":false}],"total":1,"offset":0,"complete":false,"note":"` +
		wantGoCallableNote + `"}`
	if string(got.Dependents[depSeed]) != want {
		t.Fatalf("dependents[seed] =\n%s\nwant\n%s", got.Dependents[depSeed], want)
	}
}

// spec: fusion-gateway / An impact request can page its seeds' direct dependents
// spec: fusion-gateway / A dependents read that leaves a dependent out says so
// spec: fusion-gateway / A dependents read that leaves a dependent out says so
func TestImpactDependentsIncompleteRead(t *testing.T) {
	coverGoFunctions(t)
	mem := fusiontest.NewMemGraph()
	read := addFunc(mem, "github-com-acme-engine", "Ingest", "a.go", 1, false)
	lost := depPrefix + "github-com-acme-engine.golang.function.Lost" // never hydrates
	edges := []fusion.Edge{{Predicate: ast.CodeCalls, Target: read}, {Predicate: ast.CodeCalls, Target: lost}}

	t.Run("damaged entities in the neighbors read", func(t *testing.T) {
		g := &incomingGraph{MemGraph: mem, seed: depSeed,
			incoming: fusion.Neighbors{Edges: edges[:1], DamagedEntities: 1}}
		d := listDependents(context.Background(), g, code.New(), seedResponse(), dependentsPage{Limit: 25})[depSeed]
		if d.Complete || d.Total != 1 || len(d.Entries) != 1 || d.Entries[0].Name != "Ingest" {
			t.Fatalf("got %+v, want complete=false with Ingest listed", d)
		}
	})
	t.Run("a dependent that does not hydrate", func(t *testing.T) {
		g := &incomingGraph{MemGraph: mem, seed: depSeed, incoming: fusion.Neighbors{Edges: edges}}
		d := listDependents(context.Background(), g, code.New(), seedResponse(), dependentsPage{Limit: 25})[depSeed]
		if d.Complete || d.Total != 1 || len(d.Entries) != 1 || d.Entries[0].Name != "Ingest" {
			t.Fatalf("got %+v, want complete=false with Ingest listed", d)
		}
	})
	t.Run("a failed neighbors read", func(t *testing.T) {
		g := &incomingGraph{MemGraph: mem, seed: depSeed, err: errors.New("relationships: timeout")}
		d := listDependents(context.Background(), g, code.New(), seedResponse(), dependentsPage{Limit: 25})[depSeed]
		raw, _ := json.Marshal(d)
		if string(raw) != `{"entries":[],"total":0,"offset":0,"complete":false,"note":"`+wantReadFailed+" "+wantGoCallableNote+`"}` {
			t.Fatalf("failed read = %s, want complete false with zero entries", raw)
		}
	})
	t.Run("a healthy read of a row recording every use is complete", func(t *testing.T) {
		g := &incomingGraph{MemGraph: mem, seed: depSeed}
		d := listDependents(context.Background(), g, code.New(), seedResponse(), dependentsPage{Limit: 25})[depSeed]
		if !d.Complete || d.Total != 0 || d.Entries == nil {
			t.Fatalf("got %+v, want complete true, total 0, entries []", d)
		}
	})
}

// spec: fusion-gateway / Dependents are listed production first, in pages, with no cutoff
// spec: fusion-gateway / Go type dependents disclose that functions using the type are not indexed
func TestImpactDependentsPagesCoverEveryDependentOnce(t *testing.T) {
	g := fusiontest.NewMemGraph()
	for i := range 30 {
		test := i%3 == 0 // 10 of the 30 are tests
		path := fmt.Sprintf("pkg/f%02d.go", i)
		if test {
			path = fmt.Sprintf("pkg/f%02d_test.go", i)
		}
		g.AddEdge(addFunc(g, "github-com-acme-engine", fmt.Sprintf("C%02d", i), path, 1, test), ast.CodeCalls, depSeed)
	}
	page1 := listDependents(context.Background(), g, code.New(), seedResponse(), dependentsPage{Limit: 25})[depSeed]
	page2 := listDependents(context.Background(), g, code.New(), seedResponse(), dependentsPage{Offset: 25, Limit: 25})[depSeed]

	// A Go function's healthy page with a successor pages unchanged and, with
	// no coverage row recording every use, is incomplete (#711).
	if page1.Total != 30 || len(page1.Entries) != 25 || page1.NextOffset == nil || *page1.NextOffset != 25 || page1.Complete {
		t.Fatalf("page 1: total %d, %d entries, next %v, complete %v; want 30, 25, 25, false", page1.Total, len(page1.Entries), page1.NextOffset, page1.Complete)
	}
	for i, e := range page1.Entries {
		if wantTest := i >= 20; e.Test != wantTest {
			t.Fatalf("page 1 entry %d (%s) test=%v, want %v: 20 production then 5 tests", i, e.Name, e.Test, wantTest)
		}
	}
	if page2.Total != 30 || len(page2.Entries) != 5 || page2.NextOffset != nil || page2.Offset != 25 {
		t.Fatalf("page 2: total %d, %d entries, next %v; want 30, 5, none", page2.Total, len(page2.Entries), page2.NextOffset)
	}
	seen := map[string]bool{}
	for _, e := range append(append([]dependent{}, page1.Entries...), page2.Entries...) {
		if seen[e.Handle] {
			t.Fatalf("%s listed twice", e.Handle)
		}
		seen[e.Handle] = true
	}
	if len(seen) != 30 {
		t.Fatalf("pages covered %d dependents, want 30", len(seen))
	}
	// Production is ordered by path: f01.go, f02.go, f04.go, ...
	if page1.Entries[0].Path != "pkg/f01.go" || page1.Entries[1].Path != "pkg/f02.go" || page1.Entries[2].Path != "pkg/f04.go" {
		t.Fatalf("production order = %s, %s, %s; want pkg/f01.go, pkg/f02.go, pkg/f04.go",
			page1.Entries[0].Path, page1.Entries[1].Path, page1.Entries[2].Path)
	}
}

// spec: fusion-gateway / Dependents are listed production first, in pages, with no cutoff
func TestImpactDependentsProductionCallerPastEdge2000(t *testing.T) {
	mem := fusiontest.NewMemGraph()
	var edges []fusion.Edge
	for i := range 2001 {
		id := addFunc(mem, "github-com-acme-engine", fmt.Sprintf("T%04d", i), fmt.Sprintf("a/t%04d_test.go", i), 1, true)
		edges = append(edges, fusion.Edge{Predicate: ast.CodeCalls, Target: id})
	}
	prod := addFunc(mem, "github-com-acme-engine", "Ingest", "z/ingest.go", 9, false)
	edges = append(edges, fusion.Edge{Predicate: ast.CodeCalls, Target: prod}) // read last
	g := &incomingGraph{MemGraph: mem, seed: depSeed, incoming: fusion.Neighbors{Edges: edges}}

	d := listDependents(context.Background(), g, code.New(), seedResponse(), dependentsPage{Limit: 25})[depSeed]
	if d.Total != 2002 || d.Entries[0].Handle != prod || d.Entries[0].Test {
		t.Fatalf("total %d, first %+v; want 2002 and the production caller Ingest first", d.Total, d.Entries[0])
	}
}

// spec: fusion-gateway / An impact request can page its seeds' direct dependents
func TestImpactDependentsRolesFromImpactPredicatesOnly(t *testing.T) {
	g := fusiontest.NewMemGraph()
	file := depPrefix + "github-com-acme-engine.golang.file.decoder-go"
	g.AddEntity(file, map[string]any{ast.DcTitle: "decoder.go", ast.CodeType: "file"})
	g.AddEdge(file, ast.CodeContains, depSeed) // containment is not a dependent
	user := addFunc(g, "github-com-acme-app", "Use", "app.go", 3, false)
	g.AddEdge(user, ast.CodeReferences, depSeed)
	g.AddEdge(user, ast.CodeReferences, depSeed) // a duplicate edge is one entry

	d := listDependents(context.Background(), g, code.New(), seedResponse(), dependentsPage{Limit: 25})[depSeed]
	if d.Total != 1 || d.Entries[0].Role != "referenced_by" || d.Entries[0].Repository != "github-com-acme-app" {
		t.Fatalf("got %+v, want one referenced_by entry from github-com-acme-app", d.Entries)
	}
}

// spec: fusion-gateway / Successful fusion semantics remain unchanged
func TestImpactDependentsPagedReplyAddsOnlyDependents(t *testing.T) {
	g := fusiontest.NewMemGraph()
	g.AddEntity(depSeed, map[string]any{ast.DcTitle: "NewDecoder", ast.CodeType: "function", ast.CodePath: "message/decoder.go"})
	g.SetResolve("NewDecoder", depSeed)
	g.AddEdge(addFunc(g, "github-com-acme-engine", "Ingest", "a.go", 1, false), ast.CodeCalls, depSeed)
	c := newTestComponent("code", g, fusiontest.NewMemStore())

	// Today's reply: the engine's response, marshalled as the route always has.
	engineResp, err := c.engine.Fuse(context.Background(),
		fusion.Request{Query: "NewDecoder", Want: defaultWants("impact")}, code.New())
	if err != nil {
		t.Fatal(err)
	}
	today, _ := json.Marshal(engineResp)

	post := func(body string) []byte {
		rec := httptest.NewRecorder()
		c.handleHTTP(rec, httptest.NewRequest(http.MethodPost, "/code-context/impact", strings.NewReader(body)), "impact")
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body)
		}
		return rec.Body.Bytes()
	}
	if unpaged := post(`{"query":"NewDecoder"}`); !bytes.Equal(unpaged, today) {
		t.Fatalf("unpaged reply changed:\n%s\nwant\n%s", unpaged, today)
	}

	var paged map[string]json.RawMessage
	if err := json.Unmarshal(post(`{"query":"NewDecoder","dependents":{"limit":5}}`), &paged); err != nil {
		t.Fatal(err)
	}
	if _, ok := paged["dependents"]; !ok {
		t.Fatal("paged reply has no dependents")
	}
	delete(paged, "dependents")
	var base map[string]json.RawMessage
	_ = json.Unmarshal(today, &base)
	if len(paged) != len(base) {
		t.Fatalf("paged reply keys %d, want the %d of today's reply plus dependents", len(paged), len(base))
	}
	for k, v := range base {
		if !bytes.Equal(paged[k], v) {
			t.Fatalf("paged reply field %q = %s, want %s", k, paged[k], v)
		}
	}
}

// spec: fusion-gateway / Dependents are listed production first, in pages, with no cutoff
func TestImpactDependentsPageOutOfRangeIsRefusedBeforeAnyRead(t *testing.T) {
	for _, tc := range []struct{ verb, body string }{
		{"impact", `{"query":"NewDecoder","dependents":{"limit":101}}`},
		{"impact", `{"query":"NewDecoder","dependents":{"limit":-1}}`},
		{"impact", `{"query":"NewDecoder","dependents":{"offset":-1}}`},
		{"impact", `{"query":"NewDecoder","dependents":{"limit":0}}`},
		{"impact", `{"query":"NewDecoder","dependents":{"limit":null}}`},
		{"impact", `{"query":"NewDecoder","dependents":{"offset":null}}`},
		{"impact", `{"query":"NewDecoder","dependents":{"limit":100.00000000000000001}}`},
		{"impact", `{"query":"NewDecoder","dependents":{"offset":-1e-324}}`},
		{"impact", `{"query":"NewDecoder","dependents":{"limit":9223372036854775808}}`},
		{"impact", `{"query":"NewDecoder","dependents":{"offset":-9223372036854775809}}`},
		{"impact", `{"query":"NewDecoder","dependents":{"limit":1.5}}`},
		{"impact", `{"query":"NewDecoder","dependents":{"limit":"5"}}`},
		{"impact", `{"query":"NewDecoder","dependents":"all"}`},
		{"impact", `{"query":"NewDecoder","dependents":null}`},
		{"context", `{"query":"NewDecoder","dependents":{}}`},
	} {
		g := &incomingGraph{MemGraph: fusiontest.NewMemGraph()}
		c := newTestComponent("code", g, fusiontest.NewMemStore())
		rec := httptest.NewRecorder()
		c.handleHTTP(rec, httptest.NewRequest(http.MethodPost, "/code-context/"+tc.verb, strings.NewReader(tc.body)), tc.verb)
		assertHTTPError(t, rec, http.StatusBadRequest, "invalid_request", "invalid", false)
		if _, err := c.serve(context.Background(), tc.verb, []byte(tc.body)); err == nil {
			t.Fatalf("%s %s: NATS serve accepted the page", tc.verb, tc.body)
		}
		if g.reads != 0 {
			t.Fatalf("%s %s: %d graph reads before the refusal", tc.verb, tc.body, g.reads)
		}
	}
}

// TestImpactDependentsMCPRequest runs the exact request MCP code_impact sends:
// nodes carry no relations, and the dependents page production first.
// spec: mcp-gateway-contract / code_impact pages every direct dependent, production first
// spec: fusion-gateway / Impact names its dependents
func TestImpactDependentsMCPRequest(t *testing.T) {
	g := fusiontest.NewMemGraph()
	g.AddEntity(depSeed, map[string]any{ast.DcTitle: "NewDecoder", ast.CodeType: "function", ast.CodePath: "message/decoder.go"})
	g.SetResolve("NewDecoder", depSeed)
	for i, p := range []string{"processor/graph-ingest/component.go", "processor/rule/processor.go",
		"service/message_logger.go", "storage/objectstore/component.go"} {
		g.AddEdge(addFunc(g, "github-com-acme-engine", fmt.Sprintf("P%d", i), p, 10, false), ast.CodeCalls, depSeed)
	}
	for i := range 12 {
		g.AddEdge(addFunc(g, "github-com-acme-engine", fmt.Sprintf("T%02d", i), fmt.Sprintf("message/d%02d_test.go", i), 1, true),
			ast.CodeCalls, depSeed)
	}
	c := newTestComponent("code", g, fusiontest.NewMemStore())

	type page struct {
		Nodes      []fusion.Node          `json:"nodes"`
		Dependents map[string]*dependents `json:"dependents"`
	}
	serve := func(body string) page {
		var p page
		if err := json.Unmarshal(mustServe(t, c, "impact", []byte(body)), &p); err != nil {
			t.Fatal(err)
		}
		if len(p.Nodes) != 1 || p.Nodes[0].Relations != nil {
			t.Fatalf("nodes = %+v, want the seed alone with no relations", p.Nodes)
		}
		return p
	}

	first := serve(`{"query":"NewDecoder","want":["body","impact"],"dependents":{"offset":0,"limit":5}}`).Dependents[depSeed]
	if first.Total != 16 || len(first.Entries) != 5 || first.NextOffset == nil || *first.NextOffset != 5 {
		t.Fatalf("first page total %d, %d entries, next %v; want 16, 5, 5", first.Total, len(first.Entries), first.NextOffset)
	}
	for i, e := range first.Entries {
		if wantTest := i == 4; e.Test != wantTest {
			t.Fatalf("entry %d %s test=%v, want the 4 production callers then a test", i, e.Path, e.Test)
		}
	}
	rest := serve(`{"query":"NewDecoder","want":["body","impact"],"dependents":{"offset":5,"limit":100}}`).Dependents[depSeed]
	if len(rest.Entries) != 11 || rest.NextOffset != nil {
		t.Fatalf("rest = %d entries, next %v; want the 11 remaining test callers and no next_offset", len(rest.Entries), rest.NextOffset)
	}
	for _, e := range rest.Entries {
		if !e.Test {
			t.Fatalf("rest lists production caller %s", e.Path)
		}
	}
}

// batchGraph answers each seed's incoming read from a fixed list, records every
// batch hydration's size, and fails any batch holding failID.
type batchGraph struct {
	*fusiontest.MemGraph
	incoming map[string][]fusion.Edge
	failID   string
	batches  []int
}

func (g *batchGraph) Neighbors(ctx context.Context, id string, preds []string, dir fusion.Direction) (fusion.Neighbors, error) {
	if dir == fusion.Incoming {
		return fusion.Neighbors{Edges: g.incoming[id]}, nil
	}
	return g.MemGraph.Neighbors(ctx, id, preds, dir)
}

func (g *batchGraph) Entities(ctx context.Context, ids []string) (fusion.Hydration, error) {
	g.batches = append(g.batches, len(ids))
	for _, id := range ids {
		if id == g.failID {
			return fusion.Hydration{}, errors.New("graph.query.batch: response exceeds active NATS maximum payload")
		}
	}
	return g.MemGraph.Entities(ctx, ids)
}

// TestImpactDependentsSeedHydratesInTheDependentsBatch: a Go seed hydrates
// for its provider in its dependents' batch, so a healthy read of one seed and
// two dependents is one batch of three (D4: no second query). When that batch
// fails because of the seed, the dependents are read again alone: every
// dependent is listed and the seed keeps the hand note (#712: the seed took
// its dependents' last batch down with it).
// spec: fusion-gateway / A Go seed's note says which provider answered
func TestImpactDependentsSeedHydratesInTheDependentsBatch(t *testing.T) {
	coverGoFunctions(t)
	const sys = "github-com-acme-engine"
	seed := depPrefix + sys + ".golang.function.S"
	read := func(failSeed bool) (dependents, []int) {
		mem := fusiontest.NewMemGraph()
		g := &batchGraph{MemGraph: mem, incoming: map[string][]fusion.Edge{}}
		for _, name := range []string{"p0", "p1"} {
			g.incoming[seed] = append(g.incoming[seed], fusion.Edge{Predicate: ast.CodeCalls,
				Target: addFunc(mem, sys, name, "p/"+name+".go", 1, false)})
		}
		if failSeed {
			g.failID = seed
		} else {
			addFunc(mem, sys, "S", "s/s.go", 1, false)
		}
		d := listDependents(context.Background(), g, code.New(), fusion.Response{Nodes: []fusion.Node{{Handle: seed}}},
			dependentsPage{Limit: 25})[seed]
		return *d, g.batches
	}

	if d, batches := read(false); !slices.Equal(batches, []int{3}) || d.Total != 2 {
		t.Fatalf("healthy: batches %v, total %d; want one batch of 3 and both dependents", batches, d.Total)
	}
	d, batches := read(true)
	if !slices.Equal(batches, []int{3, 2}) || d.Total != 2 || len(d.Entries) != 2 || !strings.HasPrefix(d.Note, wantHandOpening) {
		t.Fatalf("seed fails: batches %v, total %d, entries %+v, note %q; want [3 2], both dependents and the hand note",
			batches, d.Total, d.Entries, d.Note)
	}
}

// spec: fusion-gateway / An impact request can page its seeds' direct dependents
// spec: fusion-gateway / A dependents read that leaves a dependent out says so
func TestImpactDependentsHydrateInBatchesOfAtMost50(t *testing.T) {
	coverGoFunctions(t)
	const sys = "github-com-acme-engine"
	seed := func(name string) string { return depPrefix + sys + ".golang.function." + name }
	mem := fusiontest.NewMemGraph()
	g := &batchGraph{MemGraph: mem, incoming: map[string][]fusion.Edge{}}
	call := func(s, source string) {
		g.incoming[s] = append(g.incoming[s], fusion.Edge{Predicate: ast.CodeCalls, Target: source})
	}
	var a []string
	for i := range 60 {
		a = append(a, addFunc(mem, sys, fmt.Sprintf("a%02d", i), fmt.Sprintf("a/a%02d.go", i), 1, false))
		call(seed("A"), a[i])
	}
	call(seed("B"), a[0]) // shared with A: hydrated once
	call(seed("B"), addFunc(mem, sys, "b0", "b/b0.go", 1, false))
	call(seed("C"), a[1])
	call(seed("D"), addFunc(mem, sys, "d0", "d/d0.go", 1, false))
	// Distinct sources in read order: a00..a59, b0, d0 = 62, then the four Go
	// seeds for their providers, so batches of 50 and 16. The first batch
	// (a00..a49) fails; the second must still be read.
	g.failID = a[5]
	resp := fusion.Response{Nodes: []fusion.Node{
		{Handle: seed("A")}, {Handle: seed("B")}, {Handle: seed("C")}, {Handle: seed("D")},
	}}

	got := listDependents(context.Background(), g, code.New(), resp, dependentsPage{Limit: 100})

	if !slices.Equal(g.batches, []int{50, 16}) {
		t.Fatalf("batch sizes = %v, want [50 16]", g.batches)
	}
	if d := got[seed("A")]; d.Complete || d.Total != 10 || d.Entries[0].Name != "a50" {
		t.Fatalf("A: complete %v, total %d; want incomplete with a50..a59 kept", d.Complete, d.Total)
	}
	if d := got[seed("B")]; d.Complete || d.Total != 1 || d.Entries[0].Name != "b0" {
		t.Fatalf("B: %+v; want incomplete with b0 kept and a00 missing", d)
	}
	if d := got[seed("C")]; d.Complete || d.Total != 0 {
		t.Fatalf("C: %+v; want incomplete with no entries", d)
	}
	if d := got[seed("D")]; !d.Complete || d.Total != 1 || d.Entries[0].Name != "d0" {
		t.Fatalf("D: %+v; want complete with d0, read after the failed batch", d)
	}
}

// TestImpactDependentsUnscopedUnderARepository: a repository limits where the
// impact starts, never which dependents are listed.
// spec: mcp-gateway-contract / A read tool can be scoped to one repository
func TestImpactDependentsUnscopedUnderARepository(t *testing.T) {
	g := fusiontest.NewMemGraph()
	g.AddEntity(depSeed, map[string]any{ast.DcTitle: "NewDecoder", ast.CodeType: "function", ast.CodePath: "message/decoder.go"})
	g.SetResolve("NewDecoder", depSeed)
	g.AddEdge(addFunc(g, "github-com-acme-app", "Main", "cmd/app/main.go", 7, false), ast.CodeCalls, depSeed)
	c := newTestComponent("code", g, fusiontest.NewMemStore())
	c.sourceSystems = []string{"github-com-acme-engine", "github-com-acme-app"}

	var got struct {
		Dependents map[string]*dependents `json:"dependents"`
	}
	raw := mustServe(t, c, "impact", []byte(`{"query":"NewDecoder","repository":"github-com-acme-engine","dependents":{}}`))
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	d := got.Dependents[depSeed]
	if d == nil || d.Total != 1 || d.Entries[0].Repository != "github-com-acme-app" || d.Entries[0].Name != "Main" {
		t.Fatalf("dependents = %+v, want the github-com-acme-app caller Main", d)
	}
}

// bothHandlers answers body through the NATS handler and the HTTP handler and
// returns the two replies, which must both succeed.
func bothHandlers(t *testing.T, c *Component, verb, body string) map[string][]byte {
	t.Helper()
	rec := httptest.NewRecorder()
	c.handleHTTP(rec, httptest.NewRequest(http.MethodPost, "/"+c.name+"/"+verb, strings.NewReader(body)), verb)
	if rec.Code != http.StatusOK {
		t.Fatalf("HTTP %s %s: status %d: %s", verb, body, rec.Code, rec.Body)
	}
	return map[string][]byte{"nats": mustServe(t, c, verb, []byte(body)), "http": rec.Body.Bytes()}
}

// recordingGraph counts neighbors reads and, like the pinned NATS client, reads
// an empty predicate list as no filter.
type recordingGraph struct {
	*fusiontest.MemGraph
	unfiltered int
}

func (g *recordingGraph) Neighbors(ctx context.Context, id string, preds []string, dir fusion.Direction) (fusion.Neighbors, error) {
	if len(preds) == 0 {
		g.unfiltered++
	}
	return g.MemGraph.Neighbors(ctx, id, preds, dir)
}

// spec: fusion-gateway / An impact request can page its seeds' direct dependents
func TestImpactDependentsLensWithoutImpactPredicatesReadsNothing(t *testing.T) {
	g := &recordingGraph{MemGraph: fusiontest.NewMemGraph()}
	d := listDependents(context.Background(), g, docs.New(), seedResponse(), dependentsPage{Limit: 25})[depSeed]
	raw, _ := json.Marshal(d)
	if string(raw) != `{"entries":[],"total":0,"offset":0,"complete":false,"note":"`+wantGoCallableNote+`"}` || g.unfiltered != 0 {
		t.Fatalf("docs lens page = %s after %d unfiltered reads; want an empty incomplete page and no read", raw, g.unfiltered)
	}
}

// TestImpactDependentsLensWithoutImpactPredicatesKeepsInterfaceNote: a caller
// may scope docs impact to Go, so a Go interface seed reaches the docs lens's
// no-read branch; its page still carries the note, with no read made.
// spec: fusion-gateway / Go interface dependents disclose what the index omits
// spec: fusion-gateway / An impact request can page its seeds' direct dependents
func TestImpactDependentsLensWithoutImpactPredicatesKeepsInterfaceNote(t *testing.T) {
	const iface = depPrefix + "github-com-acme-engine.golang.interface.Graphable"
	g := &recordingGraph{MemGraph: fusiontest.NewMemGraph()}
	resp := fusion.Response{Nodes: []fusion.Node{{Name: "Graphable", Handle: iface}}}
	d := listDependents(context.Background(), g, docs.New(), resp, dependentsPage{Limit: 25})[iface]
	raw, _ := json.Marshal(d)
	want := `{"entries":[],"total":0,"offset":0,"complete":false,"note":"` + wantInterfaceNote + `"}`
	if string(raw) != want || g.unfiltered != 0 {
		t.Fatalf("docs lens page = %s after %d unfiltered reads\nwant %s and no read", raw, g.unfiltered, want)
	}
}

// spec: fusion-gateway / Dependents are listed production first, in pages, with no cutoff
func TestImpactDependentsEmptyPageDefaultsTo25(t *testing.T) {
	g := fusiontest.NewMemGraph()
	g.AddEntity(depSeed, map[string]any{ast.DcTitle: "NewDecoder", ast.CodeType: "function", ast.CodePath: "message/decoder.go"})
	g.SetResolve("NewDecoder", depSeed)
	for i := range 30 {
		g.AddEdge(addFunc(g, "github-com-acme-engine", fmt.Sprintf("C%02d", i), fmt.Sprintf("p/c%02d.go", i), 1, false), ast.CodeCalls, depSeed)
	}
	c := newTestComponent("code", g, fusiontest.NewMemStore())
	for name, raw := range bothHandlers(t, c, "impact", `{"query":"NewDecoder","dependents":{}}`) {
		var got struct {
			Dependents map[string]*dependents `json:"dependents"`
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		d := got.Dependents[depSeed]
		if len(d.Entries) != 25 || d.NextOffset == nil || *d.NextOffset != 25 || d.Total != 30 {
			t.Fatalf("%s: %d entries, next %v, total %d; want the default limit 25 of 30", name, len(d.Entries), d.NextOffset, d.Total)
		}
	}
}

// spec: fusion-gateway / Successful fusion semantics remain unchanged
func TestImpactDependentsPagedMissAndDeferralCarryTheField(t *testing.T) {
	for name, g := range map[string]fusion.RetrievalClient{
		"ready miss":      fusiontest.NewMemGraph(),
		"index not ready": &errorGraph{MemGraph: fusiontest.NewMemGraph(), resolveErr: indexNotReadyErr()},
	} {
		c := newTestComponent("code", g, fusiontest.NewMemStore())
		for handler, raw := range bothHandlers(t, c, "impact", `{"query":"NewDecoder","dependents":{}}`) {
			var got map[string]json.RawMessage
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if string(got["dependents"]) != `{}` {
				t.Fatalf("%s via %s: dependents = %q, want {}: %s", name, handler, got["dependents"], raw)
			}
		}
		for handler, raw := range bothHandlers(t, c, "impact", `{"query":"NewDecoder"}`) {
			if bytes.Contains(raw, []byte(`"dependents"`)) {
				t.Fatalf("%s via %s: an unpaged reply carries dependents: %s", name, handler, raw)
			}
		}
	}
}

// spec: fusion-gateway / An impact request can page its seeds' direct dependents
func TestImpactDependentsSparseEntryKeepsEveryKey(t *testing.T) {
	g := fusiontest.NewMemGraph()
	g.AddEntity(depSeed, map[string]any{ast.DcTitle: "NewDecoder", ast.CodeType: "function", ast.CodePath: "message/decoder.go"})
	g.SetResolve("NewDecoder", depSeed)
	sparse := depPrefix + "github-com-acme-engine.golang.function.OnEvent"
	g.AddEntity(sparse, map[string]any{ast.DcTitle: "OnEvent"}) // no kind, path or line
	g.AddEdge(sparse, ast.CodeCalls, depSeed)
	c := newTestComponent("code", g, fusiontest.NewMemStore())
	want := `{"entries":[{"role":"caller","name":"OnEvent","kind":"","path":"","line":0,` +
		`"handle":"` + sparse + `","repository":"github-com-acme-engine","test":false}],"total":1,"offset":0,"complete":false,` +
		`"note":"` + wantGoCallableNote + `"}`
	for handler, raw := range bothHandlers(t, c, "impact", `{"query":"NewDecoder","dependents":{}}`) {
		var got struct {
			Dependents map[string]json.RawMessage `json:"dependents"`
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if string(got.Dependents[depSeed]) != want {
			t.Fatalf("%s: %s\nwant %s", handler, got.Dependents[depSeed], want)
		}
	}
}

// TestImpactDependentsExactOffsetIsKept: a large offset is read exactly, never
// through a float, and echoed back unchanged on both handlers.
// spec: fusion-gateway / Dependents are listed production first, in pages, with no cutoff
func TestImpactDependentsExactOffsetIsKept(t *testing.T) {
	g := fusiontest.NewMemGraph()
	g.AddEntity(depSeed, map[string]any{ast.DcTitle: "NewDecoder", ast.CodeType: "function", ast.CodePath: "message/decoder.go"})
	g.SetResolve("NewDecoder", depSeed)
	g.AddEdge(addFunc(g, "github-com-acme-engine", "Ingest", "a.go", 1, false), ast.CodeCalls, depSeed)
	c := newTestComponent("code", g, fusiontest.NewMemStore())
	for _, offset := range []string{"9007199254740993", "9223372036854775807", "1e2", "25.0"} {
		want := map[string]string{"9007199254740993": "9007199254740993", "9223372036854775807": "9223372036854775807",
			"1e2": "100", "25.0": "25"}[offset]
		for handler, raw := range bothHandlers(t, c, "impact", `{"query":"NewDecoder","dependents":{"offset":`+offset+`}}`) {
			var got struct {
				Dependents map[string]json.RawMessage `json:"dependents"`
			}
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if d := string(got.Dependents[depSeed]); d != `{"entries":[],"total":1,"offset":`+want+`,"complete":false,"note":"`+wantGoCallableNote+`"}` {
				t.Fatalf("offset %s via %s: %s, want offset %s and an empty page of 1", offset, handler, d, want)
			}
		}
	}
}

// TestImpactDependentsNullOmittedAndEmptyPage: on both lenses and both
// handlers, an explicit "dependents":null is refused before any graph read, an
// omitted key stays unpaged, and {} requests the default page.
// spec: fusion-gateway / Dependents are listed production first, in pages, with no cutoff
// spec: fusion-gateway / Successful fusion semantics remain unchanged
func TestImpactDependentsNullOmittedAndEmptyPage(t *testing.T) {
	for _, lens := range []string{"code", "docs"} {
		g := &incomingGraph{MemGraph: fusiontest.NewMemGraph()}
		c := newTestComponent(lens, g, fusiontest.NewMemStore())

		null := `{"query":"NewDecoder","dependents":null}`
		rec := httptest.NewRecorder()
		c.handleHTTP(rec, httptest.NewRequest(http.MethodPost, "/x/impact", strings.NewReader(null)), "impact")
		assertHTTPError(t, rec, http.StatusBadRequest, "invalid_request", "invalid", false)
		_, err := c.serve(context.Background(), "impact", []byte(null))
		var ce *errs.ClassifiedError
		if !errors.As(err, &ce) || ce.Class != errs.ErrorInvalid || ce.Code != "invalid_request" {
			t.Fatalf("%s: NATS null page err = %v, want class invalid, code invalid_request", lens, err)
		}
		if g.reads != 0 {
			t.Fatalf("%s: %d graph reads before the null refusal", lens, g.reads)
		}

		for handler, raw := range bothHandlers(t, c, "impact", `{"query":"NewDecoder"}`) {
			if bytes.Contains(raw, []byte(`"dependents"`)) {
				t.Fatalf("%s via %s: an omitted page carries dependents: %s", lens, handler, raw)
			}
		}
		for handler, raw := range bothHandlers(t, c, "impact", `{"query":"NewDecoder","dependents":{}}`) {
			if !bytes.Contains(raw, []byte(`"dependents":{}`)) {
				t.Fatalf("%s via %s: {} did not request a page: %s", lens, handler, raw)
			}
		}
	}
}

// wantInterfaceNote is the requirement's sentence, copied as a literal oracle.
const wantInterfaceNote = wantHandOpening + wantOtherRepo + " " + wantImplementer + " " + "In hand-resolved packages, this index can omit implementers declared " +
	"in external test packages or build-constrained files, implementers outside the interface's own package and " +
	"its importing packages, other interfaces with the same or a larger method set, and references in function " +
	"signatures and bodies."

// The sentences every Go seed's note opens with, copied from the
// fusion-gateway delta as literal oracles (go-type-checked-uses-trial D4).
const (
	wantCheckedLead = "This symbol's package was type-checked, so uses from type-checked packages, functions used " +
		"as values included, are linked by the type checker."
	wantHandLead    = "This symbol's package was not type-checked and uses the hand resolver."
	wantEither      = "Dependents can come from either provider; the limits below apply only to dependents in hand-resolved packages."
	wantStale       = "An importer not re-checked since this symbol changed can still point to the wrong live target until it is edited or reindexed."
	wantHandOpening = wantHandLead + " " + wantEither + " " + wantStale + " "
	wantConstNote   = "In hand-resolved packages, this index links no use of a Go constant or variable."
	// Copied from the fusion-gateway delta of link-cross-repo-go-uses (D3).
	wantOtherRepo = "Whatever the provider, a use from another repository can be missing when the using module is in a " +
		"Go workspace or has a replacement covering the import, when the using file is under a build constraint, when that " +
		"repository was last indexed before this one, or when this symbol is declared more than once or in a " +
		"build-constrained file."
	wantImplementer  = "A type in another repository that implements this interface without naming it is not linked."
	wantValueUseText = "In hand-resolved packages, this index links only calls made inside function and method " +
		"bodies, so it can omit uses as a value (a struct field, an argument, a map or slice entry) and calls in " +
		"package-level variable initializers."
)

// TestImpactDependentsGoInterfaceCarriesNote: a Go interface seed's dependents
// carry the note beside complete and total on a healthy read, and keep it when
// the neighbors read fails (#575: total 3, complete true read as "three things
// depend on this").
// spec: fusion-gateway / Go interface dependents disclose what the index omits
// spec: fusion-gateway / Go type and value dependents disclose uses from other repositories that may be missing
func TestImpactDependentsGoInterfaceCarriesNote(t *testing.T) {
	const iface = depPrefix + "github-com-acme-engine.golang.interface.Graphable"
	g := fusiontest.NewMemGraph()
	g.AddEntity(iface, map[string]any{ast.DcTitle: "Graphable", ast.CodeType: "interface", ast.CodePath: "graph/graphable.go"})
	g.SetResolve("Graphable", iface)
	for _, s := range []struct{ name, path string }{
		{"ContainerEntity", "graph/inference/container_entity.go"},
		{"HarnessEntity", "pkg/lifecycle/harness_entity.go"},
		{"StoredMessage", "storage/objectstore/stored_message.go"},
	} {
		id := depPrefix + "github-com-acme-engine.golang.struct." + s.name
		g.AddEntity(id, map[string]any{ast.DcTitle: s.name, ast.CodeType: "struct", ast.CodePath: s.path, ast.CodeStartLine: 30})
		g.AddEdge(id, ast.CodeImplements, iface)
	}

	t.Run("healthy read", func(t *testing.T) {
		c := newTestComponent("code", g, fusiontest.NewMemStore())
		var got struct {
			Dependents map[string]struct {
				Entries  []dependent `json:"entries"`
				Total    int         `json:"total"`
				Complete bool        `json:"complete"`
				Note     *string     `json:"note"`
			} `json:"dependents"`
		}
		if err := json.Unmarshal(mustServe(t, c, "impact", []byte(`{"query":"Graphable","dependents":{}}`)), &got); err != nil {
			t.Fatal(err)
		}
		d := got.Dependents[iface]
		if d.Complete || d.Total != 3 || d.Note == nil || *d.Note != wantInterfaceNote {
			t.Fatalf("dependents = %+v, want complete false, total 3 and the note", d)
		}
		for _, e := range d.Entries {
			if e.Role != "implemented_by" {
				t.Fatalf("entry %s role %q, want implemented_by", e.Name, e.Role)
			}
		}
	})
	t.Run("failed read keeps the note", func(t *testing.T) {
		ig := &incomingGraph{MemGraph: g, seed: iface, err: errors.New("relationships: timeout")}
		resp := fusion.Response{Nodes: []fusion.Node{{Name: "Graphable", Handle: iface}}}
		d := listDependents(context.Background(), ig, code.New(), resp, dependentsPage{Limit: 25})[iface]
		raw, _ := json.Marshal(d)
		want := `{"entries":[],"total":0,"offset":0,"complete":false,"note":"` + wantReadFailed + " " + wantInterfaceNote + `"}`
		if string(raw) != want {
			t.Fatalf("failed read = %s\nwant %s", raw, want)
		}
	})
}

// wantValueUseNote is the requirement's sentence, copied as a literal oracle.
const wantValueUseNote = wantHandOpening + wantValueUseText

// TestImpactDependentsGoCallablesCarryValueUseNote: a Go function or method
// seed's dependents begin their note with the value-use sentence beside
// complete and total, and keep it when the neighbors read fails (#605:
// CreateGraphIndexSpatial listed four test callers, complete true, no note,
// while its one production use was Factory: CreateGraphIndexSpatial).
// spec: fusion-gateway / Go function and method dependents disclose uses as a value
func TestImpactDependentsGoCallablesCarryValueUseNote(t *testing.T) {
	const (
		factory = depPrefix + "github-com-acme-engine.golang.function.CreateGraphIndexSpatial"
		method  = depPrefix + "github-com-acme-engine.golang.method.Component-handleQuery"
	)
	g := fusiontest.NewMemGraph()
	g.AddEntity(factory, map[string]any{ast.DcTitle: "CreateGraphIndexSpatial", ast.CodeType: "function", ast.CodePath: "processor/graph-index-spatial/component.go"})
	g.SetResolve("CreateGraphIndexSpatial", factory)
	for _, name := range []string{"newSpatial", "createFromJSON", "TestRegisterAddsGraphIndexSpatial", "BenchmarkSpatialAtScale"} {
		id := depPrefix + "github-com-acme-engine.golang.function." + name
		g.AddEntity(id, map[string]any{ast.DcTitle: name, ast.CodeType: "function", ast.CodePath: "processor/graph-index-spatial/component_test.go", ast.CodeTest: "true"})
		g.AddEdge(id, ast.CodeCalls, factory)
	}

	t.Run("healthy read of a factory used only as a value", func(t *testing.T) {
		c := newTestComponent("code", g, fusiontest.NewMemStore())
		var got struct {
			Dependents map[string]struct {
				Total    int     `json:"total"`
				Complete bool    `json:"complete"`
				Note     *string `json:"note"`
			} `json:"dependents"`
		}
		if err := json.Unmarshal(mustServe(t, c, "impact", []byte(`{"query":"CreateGraphIndexSpatial","dependents":{}}`)), &got); err != nil {
			t.Fatal(err)
		}
		d := got.Dependents[factory]
		if d.Complete || d.Total != 4 || d.Note == nil || !strings.HasPrefix(*d.Note, wantValueUseNote) {
			t.Fatalf("dependents = %+v, want complete false, total 4 and a note beginning with the sentence", d)
		}
	})
	for _, seed := range []string{factory, method} {
		t.Run("failed read keeps the note: "+seed, func(t *testing.T) {
			ig := &incomingGraph{MemGraph: fusiontest.NewMemGraph(), seed: seed, err: errors.New("relationships: timeout")}
			resp := fusion.Response{Nodes: []fusion.Node{{Name: "x", Handle: seed}}}
			d := listDependents(context.Background(), ig, code.New(), resp, dependentsPage{Limit: 25})[seed]
			if d.Complete || !strings.HasPrefix(d.Note, wantReadFailed+" "+wantValueUseNote) {
				t.Fatalf("failed read = %+v, want complete false and a note beginning with the read and value-use sentences", d)
			}
		})
		t.Run("healthy read of a seed with no dependents: "+seed, func(t *testing.T) {
			ig := &incomingGraph{MemGraph: fusiontest.NewMemGraph(), seed: seed}
			resp := fusion.Response{Nodes: []fusion.Node{{Name: "x", Handle: seed}}}
			d := listDependents(context.Background(), ig, code.New(), resp, dependentsPage{Limit: 25})[seed]
			if d.Complete || d.Total != 0 || !strings.HasPrefix(d.Note, wantValueUseNote) {
				t.Fatalf("healthy read = %+v, want complete false, no entries and a note beginning with the sentence", d)
			}
		})
	}
}

// wantTypeUseNote is the requirement's sentence, copied as a literal oracle.
const wantTypeUseNote = wantHandOpening + wantOtherRepo + " " + "In hand-resolved packages, this index links a Go type from type declarations, package-level variable and " +
	"constant types, and function signatures and receivers in the same module, so it can omit functions that " +
	"build or convert it in their bodies, map, channel, function, generic and variadic types that use it, uses " +
	"it cannot bind to one declaration across build variants or test packages, and references from another module."

// TestImpactDependentsGoTypesCarryTypeUseNote: a Go struct or named type
// seed's dependents carry the type-use note with complete false, on a healthy
// read with no dependent and on one with a referencing struct, and keep both
// when the neighbors read fails (#637: ManifestPayload, returned and built by
// marshalManifest, read total 0, complete true and no note; #670: the note
// beside complete true still told a flag-only reader the list was whole).
// spec: fusion-gateway / Go type dependents disclose that functions using the type are not indexed
// spec: fusion-gateway / Go type and value dependents disclose uses from other repositories that may be missing
func TestImpactDependentsGoTypesCarryTypeUseNote(t *testing.T) {
	const (
		manifest = depPrefix + "github-com-acme-semsource.golang.struct.ManifestPayload"
		phase    = depPrefix + "github-com-acme-semsource.golang.type.Phase"
		holder   = depPrefix + "github-com-acme-semsource.golang.struct.StatusPayload"
	)
	g := fusiontest.NewMemGraph()
	g.AddEntity(manifest, map[string]any{ast.DcTitle: "ManifestPayload", ast.CodeType: "struct", ast.CodePath: "processor/source-manifest/payloads.go"})
	g.SetResolve("ManifestPayload", manifest)
	g.AddEntity(phase, map[string]any{ast.DcTitle: "Phase", ast.CodeType: "type", ast.CodePath: "processor/source-manifest/payloads.go"})
	g.SetResolve("Phase", phase)
	g.AddEntity(holder, map[string]any{ast.DcTitle: "StatusPayload", ast.CodeType: "struct", ast.CodePath: "processor/source-manifest/payloads.go", ast.CodeStartLine: 40})
	g.AddEdge(holder, ast.CodeReferences, phase)
	c := newTestComponent("code", g, fusiontest.NewMemStore())

	for _, tc := range []struct {
		query, seed string
		total       int
	}{
		{"ManifestPayload", manifest, 0},
		{"Phase", phase, 1},
	} {
		t.Run("healthy read: "+tc.query, func(t *testing.T) {
			var got struct {
				Dependents map[string]struct {
					Total    int     `json:"total"`
					Complete bool    `json:"complete"`
					Note     *string `json:"note"`
				} `json:"dependents"`
			}
			if err := json.Unmarshal(mustServe(t, c, "impact", []byte(`{"query":"`+tc.query+`","dependents":{}}`)), &got); err != nil {
				t.Fatal(err)
			}
			d := got.Dependents[tc.seed]
			if d.Complete || d.Total != tc.total || d.Note == nil || *d.Note != wantTypeUseNote {
				t.Fatalf("dependents = %+v, want complete false, total %d and the note", d, tc.total)
			}
		})
	}
	t.Run("failed read keeps the note", func(t *testing.T) {
		ig := &incomingGraph{MemGraph: g, seed: manifest, err: errors.New("relationships: timeout")}
		resp := fusion.Response{Nodes: []fusion.Node{{Name: "ManifestPayload", Handle: manifest}}}
		d := listDependents(context.Background(), ig, code.New(), resp, dependentsPage{Limit: 25})[manifest]
		raw, _ := json.Marshal(d)
		want := `{"entries":[],"total":0,"offset":0,"complete":false,"note":"` + wantReadFailed + " " + wantTypeUseNote + `"}`
		if string(raw) != want {
			t.Fatalf("failed read = %s\nwant %s", raw, want)
		}
	})
}

// TestImpactDependentsOtherSeedsCarryNoNote: only Go seeds get a note (Go
// constants and variables too, since go-type-checked-uses-trial D4); a TypeScript interface,
// function, method and class and a Python class (other languages, kinds a Go
// note covers or neighbours) each kill a check of the kind alone; a handle that
// is not an entity ID carries none either.
// spec: fusion-gateway / Go interface dependents disclose what the index omits
// spec: fusion-gateway / A dependents read that leaves a dependent out says so
func TestImpactDependentsOtherSeedsCarryNoNote(t *testing.T) {
	for _, seed := range []string{
		depPrefix + "github-com-acme-web.typescript.class.Widget",
		depPrefix + "github-com-acme-web.typescript.type.Props",
		depPrefix + "github-com-acme-web.typescript.function.render",
		depPrefix + "github-com-acme-web.typescript.method.Widget-render",
		depPrefix + "github-com-acme-engine.python.class.User",
		depPrefix + "github-com-acme-web.typescript.interface.Props",
		"golang.interface.NotAnID",
		"golang.function.NotAnID",
		"golang.struct.NotAnID",
	} {
		g := &incomingGraph{MemGraph: fusiontest.NewMemGraph(), seed: seed}
		resp := fusion.Response{Nodes: []fusion.Node{{Name: "x", Handle: seed}}}
		d := listDependents(context.Background(), g, code.New(), resp, dependentsPage{Limit: 25})[seed]
		raw, _ := json.Marshal(d)
		if strings.Contains(string(raw), `"note"`) || !strings.Contains(string(raw), `"complete":false`) {
			t.Fatalf("%s: dependents = %s, want no note and complete false on a healthy read", seed, raw)
		}
	}
}

// TestImpactDependentsCoverageRowsNameTheirTests: every coverage row names a
// test declared in this package's test files, and no row says the index
// records every use: no kind has a test showing that yet (#711), so a row
// flipped to complete without one fails here.
// spec: fusion-gateway / A dependents read that leaves a dependent out says so
func TestImpactDependentsCoverageRowsNameTheirTests(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("glob test files: %v (%d files)", err, len(files))
	}
	var src strings.Builder
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src.Write(b)
	}
	if len(coverage) != 19 {
		t.Fatalf("coverage has %d rows, want the 8 Go rows and the 11 Rust rows", len(coverage))
	}
	for k, row := range coverage {
		if row.test == "" || !strings.Contains(src.String(), "\nfunc "+row.test+"(t *testing.T) {") {
			t.Errorf("%v: row names test %q, which no test file in this package declares", k, row.test)
		}
		if row.recordsEveryUse {
			t.Errorf("%v: row says the index records every use; no test shows that for any kind yet", k)
		}
	}
}

// wantCrossRepoNote is the requirement's sentence, copied as a literal oracle.
const wantCrossRepoNote = "Go callers in another module, including a module in the same repository, may be " +
	"missing when the caller is in a Go workspace or its module has a replacement covering the import. " +
	"Cross-repository callers may also be missing when the caller's local package could not be inspected."

// wantOneShotNote is the one-shot requirement's sentence (the judge's ruling
// text, curly apostrophe included), copied as a literal oracle.
const wantOneShotNote = "A caller indexed once may be missing if its walk began before the target " +
	"repository’s declarations were available and its original checkout could not be verified for re-linking."

// wantGoCallableNote is a Go function's or method's whole note: the value-use
// sentence, the cross-repository sentence and the one-shot sentence, one space
// apart (go-function-value-uses-disclosed D4, one-shot-relationship-links D3).
const wantGoCallableNote = wantValueUseNote + " " + wantCrossRepoNote + " " + wantOneShotNote

// TestImpactDependentsGoCallablesEndWithOneShotNote: a Go function's and a Go
// method's dependents end with the one-shot sentence and say complete false on
// a healthy read and on a failed one.
// spec: fusion-gateway / Go function and method dependents disclose one-shot callers that could not be re-linked
func TestImpactDependentsGoCallablesEndWithOneShotNote(t *testing.T) {
	for _, seed := range []string{
		depPrefix + "github-com-acme-engine.golang.function.NewBodyResolver",
		depPrefix + "github-com-acme-engine.golang.method.natsclient-client-go-Client-Close",
	} {
		for _, readErr := range []error{nil, errors.New("relationships: timeout")} {
			g := &incomingGraph{MemGraph: fusiontest.NewMemGraph(), seed: seed, err: readErr}
			resp := fusion.Response{Nodes: []fusion.Node{{Name: "x", Handle: seed}}}
			d := listDependents(context.Background(), g, code.New(), resp, dependentsPage{Limit: 25})[seed]
			if !strings.HasSuffix(d.Note, " "+wantOneShotNote) || d.Complete {
				t.Fatalf("%s (read error %v): note %q complete %v, want the one-shot sentence last and complete false",
					seed, readErr, d.Note, d.Complete)
			}
		}
	}
}

// TestImpactDependentsGoCallablesCarryCrossRepositoryNote: a Go function or
// method seed's dependents carry the cross-repository note on a page with
// callers from its own and another repository, on a page with no caller, and
// on a failed read, each with complete false; linked_by keeps its meaning.
// spec: fusion-gateway / Go function and method dependents disclose cross-repository callers that may be missing
func TestImpactDependentsGoCallablesCarryCrossRepositoryNote(t *testing.T) {
	g := fusiontest.NewMemGraph()
	method := depPrefix + "github-com-acme-engine.golang.method.natsclient-client-go-Client-SubscribeForRequests"
	g.AddEntity(method, map[string]any{ast.DcTitle: "SubscribeForRequests", ast.CodeType: "method", ast.CodePath: "natsclient/client.go"})
	g.SetResolve("SubscribeForRequests", method)
	local := addFunc(g, "github-com-acme-engine", "Initialize", "processor/graph-ingest/component.go", 88, false)
	cross := addFunc(g, "github-com-acme-semsource", "subscribeVerb", "processor/code-context/component.go", 281, false)
	g.AddEdge(local, ast.CodeCalls, method)
	g.AddEdge(cross, ast.CodeCalls, method)
	lonely := depPrefix + "github-com-acme-engine.golang.function.Unused"
	g.AddEntity(lonely, map[string]any{ast.DcTitle: "Unused", ast.CodeType: "function", ast.CodePath: "util/unused.go"})
	g.SetResolve("Unused", lonely)
	c := newTestComponent("code", g, fusiontest.NewMemStore())

	type page struct {
		Entries []struct {
			Name     string `json:"name"`
			LinkedBy string `json:"linked_by"`
		} `json:"entries"`
		Complete bool    `json:"complete"`
		Note     *string `json:"note"`
	}
	serve := func(query, seed string) page {
		t.Helper()
		var got struct {
			Dependents map[string]page `json:"dependents"`
		}
		if err := json.Unmarshal(mustServe(t, c, "impact", []byte(`{"query":"`+query+`","dependents":{}}`)), &got); err != nil {
			t.Fatal(err)
		}
		return got.Dependents[seed]
	}

	mixed := serve("SubscribeForRequests", method)
	if mixed.Complete || mixed.Note == nil || !strings.Contains(*mixed.Note, " "+wantCrossRepoNote+" ") {
		t.Fatalf("mixed page = %+v, want complete false and the note", mixed)
	}
	labels := map[string]string{}
	for _, e := range mixed.Entries {
		labels[e.Name] = e.LinkedBy
	}
	if labels["subscribeVerb"] != "import_path_and_symbol" || labels["Initialize"] != "" || len(labels) != 2 {
		t.Fatalf("mixed page callers = %v, want subscribeVerb labelled and Initialize not", labels)
	}

	empty := serve("Unused", lonely)
	if empty.Complete || len(empty.Entries) != 0 || empty.Note == nil || !strings.Contains(*empty.Note, " "+wantCrossRepoNote+" ") {
		t.Fatalf("zero-caller page = %+v, want no entries, complete false and the note", empty)
	}

	// #641's canonical layout: the caller's call to the nested module's
	// api.Run was withheld as external:example.org/one/api.Run, so the seed
	// has no caller edge, and the note is the warning.
	withheld := depPrefix + "github-com-acme-one.golang.function.api-api-go-Run"
	g.AddEntity(withheld, map[string]any{ast.DcTitle: "Run", ast.CodeType: "function", ast.CodePath: "api/api.go"})
	g.SetResolve("Run", withheld)
	if got := serve("Run", withheld); got.Complete || len(got.Entries) != 0 || got.Note == nil || *got.Note != wantGoCallableNote {
		t.Fatalf("withheld same-repository caller page = %+v, want no entries, complete false and the note", got)
	}

	ig := &incomingGraph{MemGraph: g, seed: lonely, err: errors.New("relationships: timeout")}
	resp := fusion.Response{Nodes: []fusion.Node{{Name: "Unused", Handle: lonely}}}
	d := listDependents(context.Background(), ig, code.New(), resp, dependentsPage{Limit: 25})[lonely]
	raw, _ := json.Marshal(d)
	if want := `{"entries":[],"total":0,"offset":0,"complete":false,"note":"` + wantReadFailed + " " + wantGoCallableNote + `"}`; string(raw) != want {
		t.Fatalf("failed read = %s\nwant %s", raw, want)
	}
}

// TestImpactCallersLinkedByAcrossRepositories: a caller in another repository
// says it was linked by import path and symbol; a same-repository caller and
// cross-repository implementers and references carry no label, and the label
// leaves complete alone.
// spec: fusion-gateway / A caller in another repository says how it is linked
func TestImpactCallersLinkedByAcrossRepositories(t *testing.T) {
	coverGoFunctions(t)
	g := fusiontest.NewMemGraph()
	g.AddEntity(depSeed, map[string]any{ast.DcTitle: "NewDecoder", ast.CodeType: "function", ast.CodePath: "message/decoder.go"})
	g.SetResolve("NewDecoder", depSeed)
	local := addFunc(g, "github-com-acme-engine", "Initialize", "processor/graph-ingest/component.go", 88, false)
	cross := addFunc(g, "github-com-acme-semsource", "subscribeVerb", "processor/code-context/component.go", 281, false)
	impl := addFunc(g, "github-com-acme-semsource", "Decoder", "graph/decoder.go", 12, false)
	ref := addFunc(g, "github-com-acme-semsource", "decodeRef", "graph/ref.go", 7, false)
	g.AddEdge(local, ast.CodeCalls, depSeed)
	g.AddEdge(cross, ast.CodeCalls, depSeed)
	g.AddEdge(impl, ast.CodeImplements, depSeed)
	g.AddEdge(ref, ast.CodeReferences, depSeed)
	c := newTestComponent("code", g, fusiontest.NewMemStore())

	for handler, raw := range bothHandlers(t, c, "impact", `{"query":"NewDecoder","dependents":{}}`) {
		var got struct {
			Dependents map[string]struct {
				Entries []struct {
					Role     string  `json:"role"`
					Handle   string  `json:"handle"`
					Path     string  `json:"path"`
					Line     int     `json:"line"`
					LinkedBy *string `json:"linked_by"`
				} `json:"entries"`
				Complete bool `json:"complete"`
			} `json:"dependents"`
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		d := got.Dependents[depSeed]
		if !d.Complete || len(d.Entries) != 4 {
			t.Fatalf("%s: complete=%v with %d entries, want true with 4", handler, d.Complete, len(d.Entries))
		}
		for _, e := range d.Entries {
			labelled := e.LinkedBy != nil
			want := e.Handle == cross
			if labelled != want || (labelled && *e.LinkedBy != "import_path_and_symbol") {
				gotLabel := "<absent>"
				if labelled {
					gotLabel = *e.LinkedBy
				}
				t.Errorf("%s: %s (%s) linked_by=%s, want labelled=%v", handler, e.Handle, e.Role, gotLabel, want)
			}
			if e.Handle == cross && (e.Path != "processor/code-context/component.go" || e.Line != 281) {
				t.Errorf("%s: the cross-repository caller is at %s:%d", handler, e.Path, e.Line)
			}
		}
	}
}
