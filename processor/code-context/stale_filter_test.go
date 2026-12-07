package codecontext

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// Code answers leave stale symbols out (#458). The fixtures mirror #593: three
// subscribeQueries methods deleted from files that still exist (marked
// symbol_removed) beside the one that is still live.
const (
	staleSystem = "github-com-acme-engine"
	liveSubQ    = depPrefix + staleSystem + ".golang.method.graph-query-query-go-Component-subscribeQueries"
	ghostSubQ   = depPrefix + staleSystem + ".golang.method.graph-index-query-go-Component-subscribeQueries"
	ghostOnly   = depPrefix + staleSystem + ".golang.function.removedHelper"
)

func addMethod(g *fusiontest.MemGraph, id, title, path string, line int, marker string) {
	props := map[string]any{ast.DcTitle: title, ast.CodeType: "method", ast.CodePath: path, ast.CodeStartLine: line}
	if marker != "" {
		props[source.EntityLifecycleStale] = marker
	}
	g.AddEntity(id, props)
}

// spec: fusion-gateway / Code answers leave out stale symbols
func TestImpactDependentsLeaveOutStaleCallers(t *testing.T) {
	g := fusiontest.NewMemGraph()
	g.AddEntity(depSeed, map[string]any{ast.DcTitle: "NewDecoder", ast.CodeType: "function", ast.CodePath: "message/decoder.go"})
	g.SetResolve("NewDecoder", depSeed)
	addMethod(g, liveSubQ, "subscribeQueries", "processor/graph-query/query.go", 40, "")
	addMethod(g, ghostSubQ, "subscribeQueries", "processor/graph-index/query.go", 54, graph.LifecycleReasonSymbolRemoved)
	deleted := depPrefix + staleSystem + ".golang.function.oldCaller"
	addMethod(g, deleted, "oldCaller", "gone.go", 3, graph.LifecycleReasonPathMissing)
	for _, caller := range []string{liveSubQ, ghostSubQ, deleted} {
		g.AddEdge(caller, ast.CodeCalls, depSeed)
	}
	c := newTestComponent("code", g, fusiontest.NewMemStore())

	raw := mustServe(t, c, "impact", []byte(`{"query":"NewDecoder","dependents":{}}`))
	var got struct {
		Dependents map[string]dependents `json:"dependents"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	d := got.Dependents[depSeed]
	var handles []string
	for _, e := range d.Entries {
		handles = append(handles, e.Handle)
	}
	if !slices.Equal(handles, []string{liveSubQ}) || d.Total != 1 || !d.Complete {
		t.Fatalf("dependents = %v total %d complete %v; want only the live caller, total 1, complete",
			handles, d.Total, d.Complete)
	}
}

// spec: fusion-gateway / Code answers leave out stale symbols
func TestExactSeedsLeaveOutStaleSymbols(t *testing.T) {
	g := fusiontest.NewMemGraph()
	addMethod(g, liveSubQ, "subscribeQueries", "processor/graph-query/query.go", 40, "")
	addMethod(g, ghostSubQ, "subscribeQueries", "processor/graph-index/query.go", 54, graph.LifecycleReasonSymbolRemoved)
	addMethod(g, ghostOnly, "removedHelper", "util.go", 9, graph.LifecycleReasonSymbolRemoved)
	g.SetResolve("subscribeQueries", ghostSubQ, liveSubQ)
	g.SetResolve("removedHelper", ghostOnly)
	g.SetResolve(ghostOnly, ghostOnly)
	c := newSeededComponent(t, "code", g, fusiontest.NewMemStore())

	for _, verb := range []string{"context", "impact", "callers", "callees"} {
		resp := decodeResp(t, mustServe(t, c, verb, mustJSON(fusion.Request{Query: "subscribeQueries"})))
		if got := nodeHandles(resp); !slices.Equal(got, []string{liveSubQ}) {
			t.Errorf("%s subscribeQueries: handles = %v, want only the live method", verb, got)
		}

		miss := decodeResp(t, mustServe(t, c, verb, mustJSON(fusion.Request{Query: "removedHelper"})))
		if len(miss.Nodes) != 0 || len(miss.Misses) != 1 {
			t.Errorf("%s removedHelper: nodes = %v, misses = %+v; want a miss", verb, nodeHandles(miss), miss.Misses)
		}
	}

	// Search keeps today's recall; the handle still reaches retained history.
	if got := nodeHandles(decodeResp(t, mustServe(t, c, "search", mustJSON(fusion.Request{Query: "subscribeQueries"})))); len(got) != 2 {
		t.Errorf("search subscribeQueries: handles = %v, want both", got)
	}
	if got := nodeHandles(decodeResp(t, mustServe(t, c, "context", mustJSON(fusion.Request{Query: ghostOnly})))); !slices.Equal(got, []string{ghostOnly}) {
		t.Errorf("context by handle: handles = %v, want [%s]", got, ghostOnly)
	}
}
