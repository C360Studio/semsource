package codecontext

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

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
	// of 40, a failing read of a candidate past the answer (the 46th, inside
	// the first batch of 50) cannot fail the answer.
	g := &limitedGraph{MemGraph: fusiontest.NewMemGraph(), failing: map[string]bool{}}
	var order []string
	for i := range 51 {
		id := repoID(repoA, "method", fmt.Sprintf("a-%02d-go-Run", i))
		addMethod(g.MemGraph, id, "Run", fmt.Sprintf("a%02d.go", i), 1, "")
		order = append(order, id)
	}
	g.failing[order[45]] = true
	g.SetResolve("Run", order...)

	res, err := exactSeedClient{RetrievalClient: g}.Resolve(context.Background(),
		fusion.ResolveQuery{Query: "Run", Mode: fusion.ResolveModeSymbol, Limit: 40})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got := fusion.SeedIDs(res.Seeds); !slices.Equal(got, order[:40]) {
		t.Fatalf("seeds = %d %v, want the first 40 in resolve order", len(got), got)
	}

	// A read the answer does need still fails it (ready ≠ not-found).
	// A fresh graph value: the cancelled read-ahead above may still be reading
	// g's fault set.
	needed := &limitedGraph{MemGraph: g.MemGraph, failing: map[string]bool{order[10]: true}}
	if _, err := (exactSeedClient{RetrievalClient: needed}).Resolve(context.Background(),
		fusion.ResolveQuery{Query: "Run", Mode: fusion.ResolveModeSymbol, Limit: 40}); err == nil {
		t.Fatal("a failed read inside the answer was not reported")
	}

	c := newRepositoryComponent(t, "code", &limitedGraph{MemGraph: g.MemGraph, failing: map[string]bool{order[45]: true}})
	for _, verb := range []string{"context", "callers", "callees", "impact"} {
		mustServe(t, c, verb, []byte(`{"query":"Run"}`))
	}
}

// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestExactSeedsReadFullBatchesPastLookalikes(t *testing.T) {
	// A few exact matches followed by many case lookalikes are read in full
	// batches, not one candidate per read (component specialist, PR #594
	// round 2: 39 exact Run and 300 run took 301 reads).
	g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
	var order []string
	for i := range 339 {
		title, name := "Run", fmt.Sprintf("a-%03d-go-Run", i)
		if i >= 39 {
			title, name = "run", fmt.Sprintf("b-%03d-py-run", i)
		}
		id := repoID(repoA, "method", name)
		addMethod(g.MemGraph, id, title, "x.go", 1, "")
		order = append(order, id)
	}
	g.SetResolve("Run", order...)
	// Reads run in the order they are started, so the count is exact.
	inOrder := exactSeedClient{RetrievalClient: g, spawn: func(read func()) { read() }}
	res, err := inOrder.Resolve(context.Background(),
		fusion.ResolveQuery{Query: "Run", Mode: fusion.ResolveModeSymbol, Limit: 40})
	if err != nil {
		t.Fatal(err)
	}
	if got := fusion.SeedIDs(res.Seeds); !slices.Equal(got, order[:39]) {
		t.Fatalf("seeds = %d, want the 39 exact matches", len(got))
	}
	// One resolve, then per batch of 50 a short needed read and the
	// read-ahead behind it: 15, not one read per candidate (301).
	if reads := g.reads.Load(); reads != 15 {
		t.Errorf("reads = %d, want 15", reads)
	}
}

// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestExactSeedsDoNotWaitOnASlowCandidatePastTheAnswer(t *testing.T) {
	// Review round 3, finding 1: 51 live Run methods, the first 40 readable at
	// once and only the 46th slow until the caller's deadline. The answer is
	// the first 40, without spending the deadline on a candidate it does not
	// need, for the resolver and for every exact-answer verb.
	g := &limitedGraph{MemGraph: fusiontest.NewMemGraph(), slow: map[string]bool{}}
	var order []string
	for i := range 51 {
		id := repoID(repoA, "method", fmt.Sprintf("a-%02d-go-Run", i))
		addMethod(g.MemGraph, id, "Run", fmt.Sprintf("a%02d.go", i), 1, "")
		order = append(order, id)
	}
	g.slow[order[45]] = true
	g.SetResolve("Run", order...)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := exactSeedClient{RetrievalClient: g}.Resolve(ctx,
		fusion.ResolveQuery{Query: "Run", Mode: fusion.ResolveModeSymbol, Limit: 40})
	if err != nil {
		t.Fatalf("resolve: %v (waited on the slow surplus candidate)", err)
	}
	if got := fusion.SeedIDs(res.Seeds); !slices.Equal(got, order[:40]) {
		t.Fatalf("seeds = %d, want the first 40 in resolve order", len(got))
	}

	c := newRepositoryComponent(t, "code", g)
	for _, repository := range []string{"", repoA} {
		for _, verb := range []string{"context", "callers", "callees", "impact"} {
			body := `{"query":"Run"`
			if repository != "" {
				body += `,"repository":"` + repository + `"`
			}
			if _, err := c.serve(ctx, verb, []byte(body+`}`)); err != nil {
				t.Errorf("%s, repository %q: %v", verb, repository, err)
			}
		}
	}
	if ctx.Err() != nil {
		t.Fatal("the deadline was spent")
	}
}

// runGraph builds 51 Run methods in resolve order, with a case lookalike at
// index 5, so the first needed read of 40 keeps 39 and a second step needs 1.
func runGraph() (*limitedGraph, []string) {
	g := &limitedGraph{MemGraph: fusiontest.NewMemGraph(), failing: map[string]bool{}, slow: map[string]bool{}}
	var order []string
	for i := range 51 {
		id := repoID(repoA, "method", fmt.Sprintf("a-%02d-go-Run", i))
		title := "Run"
		if i == 5 {
			title = "run"
		}
		addMethod(g.MemGraph, id, title, fmt.Sprintf("a%02d.go", i), 1, "")
		order = append(order, id)
	}
	g.SetResolve("Run", order...)
	return g, order
}

// wantRun is the 40 exact matches of runGraph: every index but 5, to 40.
func wantRun(order []string) []string {
	return append(slices.Clone(order[:5]), order[6:41]...)
}

// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestExactSeedsSecondStepRacesTheReadAhead(t *testing.T) {
	// Component specialist on 7122a24: the second step, with a read-ahead of
	// [40,50) still pending, must race a needed read of the one remaining
	// slot against it and never wait on it alone.
	resolve := func(g *limitedGraph) ([]string, error, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		res, err := exactSeedClient{RetrievalClient: g}.Resolve(ctx,
			fusion.ResolveQuery{Query: "Run", Mode: fusion.ResolveModeSymbol, Limit: 40})
		return fusion.SeedIDs(res.Seeds), err, ctx.Err()
	}

	t.Run("needed read wins", func(t *testing.T) {
		// The read-ahead holds a slow surplus candidate (45) and never ends.
		g, order := runGraph()
		g.slow[order[45]] = true
		got, err, spent := resolve(g)
		if err != nil || spent != nil || !slices.Equal(got, wantRun(order)) {
			t.Fatalf("seeds %d err %v deadline %v; want the 40 matches, deadline unspent", len(got), err, spent)
		}
	})
	t.Run("read-ahead wins", func(t *testing.T) {
		// Every one-ID read is slow: the second step's needed read never
		// ends, and the read-ahead, held until that read has started,
		// answers it from the race.
		g, order := runGraph()
		g.slowSingles = true
		g.aheadWaits = make(chan struct{})
		got, err, spent := resolve(g)
		if err != nil || spent != nil || !slices.Equal(got, wantRun(order)) {
			t.Fatalf("seeds %d err %v deadline %v; want the 40 matches, deadline unspent", len(got), err, spent)
		}
	})
	t.Run("needed read fails beside a pending read-ahead", func(t *testing.T) {
		// Candidate 40 is needed and its one-ID read fails, while the
		// read-ahead covering it is held by 45: the resolve fails at once.
		g, order := runGraph()
		g.slow[order[45]] = true
		g.failSize = 1
		_, err, spent := resolve(g)
		if err == nil || spent != nil {
			t.Fatalf("err %v deadline %v; want the needed read's error, deadline unspent", err, spent)
		}
	})
}

// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestExactSeedsReadAgainWhatAFailedReadAheadHeld(t *testing.T) {
	// A read-ahead that failed is dropped and the needed part of its range is
	// read again. Reads run in order, so the drop is the path taken.
	g, order := runGraph()
	g.failSize = 10
	inOrder := exactSeedClient{RetrievalClient: g, spawn: func(read func()) { read() }}
	res, err := inOrder.Resolve(context.Background(),
		fusion.ResolveQuery{Query: "Run", Mode: fusion.ResolveModeSymbol, Limit: 40})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got := fusion.SeedIDs(res.Seeds); !slices.Equal(got, wantRun(order)) {
		t.Fatalf("seeds = %d, want the 40 matches", len(got))
	}
	// resolve, 40, the failed 10, the remaining 1, and the next read-ahead of
	// [41,51), which fails too and is never needed.
	if reads := g.reads.Load(); reads != 5 {
		t.Errorf("reads = %d, want 5", reads)
	}
}
