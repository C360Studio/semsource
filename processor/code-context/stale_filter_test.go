package codecontext

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// Code answers leave symbols removed from a live file out (#458). The fixtures
// mirror #593: subscribeQueries methods deleted from files that still exist
// (marked symbol_removed) beside the one that is still live. A deleted file's
// symbols (path_missing) keep their visibility, as Tier 0 requires.
const (
	staleSystem = "github-com-acme-engine"
	liveSubQ    = depPrefix + staleSystem + ".golang.method.graph-query-query-go-Component-subscribeQueries"
	ghostSubQ   = depPrefix + staleSystem + ".golang.method.graph-index-query-go-Component-subscribeQueries"
	ghostOnly   = depPrefix + staleSystem + ".golang.function.removedHelper"
	deletedRun  = depPrefix + staleSystem + ".golang.function.Run"
)

func addMethod(g *fusiontest.MemGraph, id, title, path string, line int, marker string) {
	props := map[string]any{ast.DcTitle: title, ast.CodeType: "method", ast.CodePath: path, ast.CodeStartLine: line}
	if marker != "" {
		props[source.EntityLifecycleStale] = marker
	}
	g.AddEntity(id, props)
}

// spec: fusion-gateway / Code answers leave out symbols removed from a live file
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
	// Ordered by path: gone.go (the deleted file's caller) before processor/.
	if want := []string{deleted, liveSubQ}; !slices.Equal(handles, want) || d.Total != 2 || !d.Complete {
		t.Fatalf("dependents = %v total %d complete %v; want %v (symbol_removed left out, path_missing kept), total 2, complete",
			handles, d.Total, d.Complete, want)
	}
}

// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestExactSeedsLeaveOutStaleSymbols(t *testing.T) {
	g := fusiontest.NewMemGraph()
	addMethod(g, liveSubQ, "subscribeQueries", "processor/graph-query/query.go", 40, "")
	addMethod(g, ghostSubQ, "subscribeQueries", "processor/graph-index/query.go", 54, graph.LifecycleReasonSymbolRemoved)
	addMethod(g, ghostOnly, "removedHelper", "util.go", 9, graph.LifecycleReasonSymbolRemoved)
	g.SetResolve("subscribeQueries", ghostSubQ, liveSubQ)
	g.SetResolve("removedHelper", ghostOnly)
	g.SetResolve(ghostOnly, ghostOnly)
	addMethod(g, deletedRun, "Run", "alpha/greet.go", 5, graph.LifecycleReasonPathMissing)
	g.SetResolve("Run", deletedRun)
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

		// A deleted file's symbol is still an exact match (Tier 0).
		hit := decodeResp(t, mustServe(t, c, verb, mustJSON(fusion.Request{Query: "Run"})))
		if got := nodeHandles(hit); !slices.Equal(got, []string{deletedRun}) {
			t.Errorf("%s Run (path_missing): handles = %v, want [%s]", verb, got, deletedRun)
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

// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestExactSeedsKeepALiveMatchPastTheCandidateWindow(t *testing.T) {
	// Review round 1, finding 1: the name index honours the engine's
	// 40-candidate limit and orders equal titles by ID, so removed Run methods
	// sorting first must not hide the live one after them. 60 crosses more
	// than one read (round 2, finding 1). limitedGraph cuts at the limit as
	// the index does.
	for _, removed := range []int{40, 60} {
		g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
		var order []string
		for i := range removed {
			id := repoID(repoA, "method", fmt.Sprintf("a-%02d-go-Run", i))
			addMethod(g.MemGraph, id, "Run", fmt.Sprintf("a%02d.go", i), 1, graph.LifecycleReasonSymbolRemoved)
			order = append(order, id)
		}
		live := repoID(repoA, "method", "z-go-Run")
		addMethod(g.MemGraph, live, "Run", "z.go", 1, "")
		order = append(order, live)
		g.SetResolve("Run", order...)
		c := newRepositoryComponent(t, "code", g)

		for _, repository := range []string{"", repoA} {
			for _, verb := range []string{"context", "callers", "callees", "impact"} {
				body := `{"query":"Run"`
				if repository != "" {
					body += `,"repository":"` + repository + `"`
				}
				resp := decodeResp(t, mustServe(t, c, verb, []byte(body+`}`)))
				if got := nodeHandles(resp); !slices.Equal(got, []string{live}) {
					t.Errorf("%d removed, %s, repository %q: handles = %v (misses %+v), want [%s]",
						removed, verb, repository, got, resp.Misses, live)
				}
			}
		}
	}
}

// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestExactSeedsStopReadingOnceTheAnswerIsFull(t *testing.T) {
	// Review round 2, finding 1: with 51 live matches and the engine's limit
	// of 40, a candidate past the answer is never read, so its failing read
	// cannot fail the answer.
	g := &limitedGraph{MemGraph: fusiontest.NewMemGraph(), failing: map[string]bool{}}
	var order []string
	for i := range 51 {
		id := repoID(repoA, "method", fmt.Sprintf("a-%02d-go-Run", i))
		addMethod(g.MemGraph, id, "Run", fmt.Sprintf("a%02d.go", i), 1, "")
		order = append(order, id)
	}
	g.failing[order[50]] = true
	g.SetResolve("Run", order...)

	res, err := exactSeedClient{g}.Resolve(context.Background(),
		fusion.ResolveQuery{Query: "Run", Mode: fusion.ResolveModeSymbol, Limit: 40})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got := fusion.SeedIDs(res.Seeds); !slices.Equal(got, order[:40]) {
		t.Fatalf("seeds = %d %v, want the first 40 in resolve order", len(got), got)
	}

	// A read the answer does need still fails it (ready ≠ not-found).
	g.failing = map[string]bool{order[10]: true}
	if _, err := (exactSeedClient{g}).Resolve(context.Background(),
		fusion.ResolveQuery{Query: "Run", Mode: fusion.ResolveModeSymbol, Limit: 40}); err == nil {
		t.Fatal("a failed read inside the answer was not reported")
	}

	c := newRepositoryComponent(t, "code", &limitedGraph{MemGraph: g.MemGraph, failing: map[string]bool{order[50]: true}})
	for _, verb := range []string{"context", "callers", "callees", "impact"} {
		mustServe(t, c, verb, []byte(`{"query":"Run"}`))
	}
}
