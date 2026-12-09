package codecontext

import (
	"slices"
	"testing"

	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// A code miss offers only symbol-name corrections the same request would
// answer (#606). The fixture mirrors the dogfood report: invalidQueryRequest
// and queryRevision were deleted from files that still exist (symbol_removed)
// and InvalidQueryRequest replaced the first. Every case is served through the
// component's production wiring (newRepositoryComponent), not the decorator
// alone, so the engine's miss path is what builds did_you_mean.
var (
	sugRemovedIQR = repoID(repoA, "function", "graph-query-go-invalidQueryRequest")
	sugLiveIQR    = repoID(repoA, "function", "graph-query_request-go-InvalidQueryRequest")
	sugRemovedRev = repoID(repoA, "function", "graph-query-go-queryRevision")
	sugLiveSubQ   = repoID(repoA, "method", "graph-query-go-Component-subscribeQueries")
	sugGhostSubQ  = repoID(repoA, "method", "graph-index-go-Component-subscribeQueries")
	sugGhostOnly  = repoID(repoA, "function", "util-go-removedHelper")
	sugDeletedRun = repoID(repoA, "function", "greet-go-Run")
	sugHelperInB  = repoID(repoB, "function", "util-go-Helper")
	sugModule     = repoID(repoA, "module", "github-com-c360studio-semsource")
	sugProse      = repoID(repoA, "function", "invalid-query-request")
	sugGreetLive  = repoID(repoA, "function", "a-go-Greet")
	sugGreetBad   = repoID(repoA, "function", "b-go-Greet")
	sugGhostID    = repoID(repoA, "function", "gone-go-Ghost") // resolved, never stored
)

func addMarked(g *limitedGraph, id, name, path, marker string) {
	props := map[string]any{ast.DcTitle: name, ast.CodeType: "function", ast.CodePath: path}
	if marker != "" {
		props[source.EntityLifecycleStale] = marker
	}
	g.AddEntity(id, props)
}

func newSuggestFixture(t *testing.T) (*Component, *limitedGraph) {
	t.Helper()
	g := &limitedGraph{
		MemGraph: fusiontest.NewMemGraph(),
		failing:  map[string]bool{}, unreadable: map[string]bool{}, unknown: map[string]bool{},
		damaged: map[string]int{}, namesDamaged: map[string]int{},
	}
	removed := graph.LifecycleReasonSymbolRemoved
	addMarked(g, sugRemovedIQR, "invalidQueryRequest", "graph/query.go", removed)
	addMarked(g, sugLiveIQR, "InvalidQueryRequest", "graph/query_request.go", "")
	addMarked(g, sugRemovedRev, "queryRevision", "graph/query.go", removed)
	addMarked(g, sugLiveSubQ, "subscribeQueries", "graph/query.go", "")
	addMarked(g, sugGhostSubQ, "subscribeQueries", "graph/index.go", removed)
	addMarked(g, sugGhostOnly, "removedHelper", "util.go", removed)
	addMarked(g, sugDeletedRun, "Run", "greet.go", graph.LifecycleReasonPathMissing)
	addSymbol(g, sugHelperInB, "Helper", "util.go")
	// A live entity under each title a path or nl candidate carries, so only
	// the routing rule can leave those candidates out.
	addMarked(g, sugModule, "github.com/c360studio/semsource", "go.mod", "")
	addMarked(g, sugProse, "invalid query request", "graph/query.go", "")

	// The name index folds case, so both spellings reach both entities.
	g.SetResolve("invalidQueryRequest", sugRemovedIQR, sugLiveIQR)
	g.SetResolve("InvalidQueryRequest", sugRemovedIQR, sugLiveIQR)
	g.SetResolve("queryRevision", sugRemovedRev)
	g.SetResolve("subscribeQueries", sugGhostSubQ, sugLiveSubQ)
	g.SetResolve("removedHelper", sugGhostOnly)
	g.SetResolve("Run", sugDeletedRun)
	g.SetResolve("Helper", sugHelperInB)
	g.SetResolve("github.com/c360studio/semsource", sugModule)
	g.SetResolve("invalid query request", sugProse)
	addMarked(g, sugGreetLive, "Greet", "a.go", "")
	addMarked(g, sugGreetBad, "Greet", "b.go", "")
	g.SetResolve("Greet", sugGreetLive, sugGreetBad)
	g.SetResolve("Ghost", sugGhostID)

	g.suggest = map[string][]string{
		"invalidQueryRequest":             {"invalidQueryRequest", "InvalidQueryRequest"},
		"queryRevision":                   {"queryRevision"},
		"subscribeQuery":                  {"subscribeQueries", "removedHelper", "Run"},
		"helpr":                           {"Helper"},
		"helpz":                           {"Helper", "Run"},
		"helpd":                           {"Helper", "removedHelper"},
		"gret":                            {"Greet"},
		"ghostz":                          {"Ghost", "Run"},
		"github.com/c360studio/SemSource": {"github.com/c360studio/semsource", "invalid query request", sugLiveIQR, "InvalidQueryRequest"},
	}
	return newRepositoryComponent(t, "code", g), g
}

// suggestions serves one request and returns its single miss's did_you_mean.
func suggestions(t *testing.T, c *Component, verb, body string) []string {
	t.Helper()
	resp := decodeResp(t, mustServe(t, c, verb, []byte(body)))
	if len(resp.Nodes) != 0 || len(resp.Misses) != 1 || resp.Deferred {
		t.Fatalf("%s %s: nodes %v, misses %+v, deferred %v; want one miss", verb, body, nodeHandles(resp), resp.Misses, resp.Deferred)
	}
	return resp.Misses[0].DidYouMean
}

// TestCodeMissDoesNotSuggestTheRemovedName is the #606 shape (task 1.1): the
// removed spelling is not offered back, the live case variant is, and a removed
// name with no live variant leaves the miss without suggestions. Wrong
// behaviour it rules out: the name index's suggestions passed through, so
// the caller retries the name that just missed.
//
// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestCodeMissDoesNotSuggestTheRemovedName(t *testing.T) {
	c, _ := newSuggestFixture(t)
	for _, verb := range []string{"context", "callers", "callees", "impact"} {
		for _, repo := range []string{`,"repository":"github-com-acme-a"`, ""} {
			got := suggestions(t, c, verb, `{"query":"invalidQueryRequest"`+repo+`}`)
			if want := []string{"InvalidQueryRequest"}; !slices.Equal(got, want) {
				t.Errorf("%s invalidQueryRequest%s: did_you_mean = %q, want %q", verb, repo, got, want)
			}
			if got := suggestions(t, c, verb, `{"query":"queryRevision"`+repo+`}`); len(got) != 0 {
				t.Errorf("%s queryRevision%s: did_you_mean = %q, want none", verb, repo, got)
			}
		}
	}
}

// TestCodeMissSkipsTheMissedSpelling: the spelling that just missed is not
// looked up again, so the #606 query costs the engine's one resolve of it and
// one resolve of its live variant.
//
// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestCodeMissSkipsTheMissedSpelling(t *testing.T) {
	c, g := newSuggestFixture(t)
	suggestions(t, c, "context", `{"query":"invalidQueryRequest"}`)
	count := map[string]int{}
	for _, q := range g.resolves {
		count[q.Query]++
	}
	if count["invalidQueryRequest"] != 1 || count["InvalidQueryRequest"] != 1 {
		t.Fatalf("resolves = %v; want invalidQueryRequest once (the engine's) and InvalidQueryRequest once", count)
	}
}

// TestCodeMissKeepsNamesWithAnEligibleMatch (task 1.2): a name with one removed
// and one live match stays, a name only removed code carries goes, and a
// deleted file's symbol (path_missing) still counts as a match.
//
// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestCodeMissKeepsNamesWithAnEligibleMatch(t *testing.T) {
	c, _ := newSuggestFixture(t)
	got := suggestions(t, c, "context", `{"query":"subscribeQuery"}`)
	if want := []string{"subscribeQueries", "Run"}; !slices.Equal(got, want) {
		t.Fatalf("did_you_mean = %q, want %q", got, want)
	}
}

// TestCodeMissSuggestsWithinTheRequestRepository (task 1.3): a name live only
// in repository b is not offered to a request scoped to a, whose retry would
// miss, and is offered to one scoped to b or to an unscoped request.
//
// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestCodeMissSuggestsWithinTheRequestRepository(t *testing.T) {
	c, _ := newSuggestFixture(t)
	for body, want := range map[string][]string{
		`{"query":"helpr","repository":"github-com-acme-a"}`: nil,
		`{"query":"helpr","repository":"github-com-acme-b"}`: {"Helper"},
		`{"query":"helpr"}`: {"Helper"},
	} {
		if got := suggestions(t, c, "context", body); !slices.Equal(got, want) {
			t.Errorf("%s: did_you_mean = %q, want %q", body, got, want)
		}
	}
}

// TestCodeMissSuggestionReadFailureClaimsNothing (task 1.4): a failed read
// while checking one suggestion leaves did_you_mean empty, the checkable Run
// included, and the reply is still the miss, not an error or a deferral.
//
// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestCodeMissSuggestionReadFailureClaimsNothing(t *testing.T) {
	for name, fault := range map[string]func(g *limitedGraph){
		"batch refused":      func(g *limitedGraph) { g.failing[sugHelperInB] = true },
		"unhydrated error":   func(g *limitedGraph) { g.unreadable[sugHelperInB] = true },
		"unhydrated unknown": func(g *limitedGraph) { g.unknown[sugHelperInB] = true },
	} {
		c, g := newSuggestFixture(t)
		fault(g)
		if got := suggestions(t, c, "context", `{"query":"helpz"}`); len(got) != 0 {
			t.Errorf("%s: did_you_mean = %q, want none", name, got)
		}
	}
	// A not_found read is absence, not failure: Ghost goes, Run stays.
	c, _ := newSuggestFixture(t)
	if got, want := suggestions(t, c, "context", `{"query":"ghostz"}`), []string{"Run"}; !slices.Equal(got, want) {
		t.Errorf("not_found: did_you_mean = %q, want %q", got, want)
	}
	// The answer's own exact query still drops an unreadable seed (a miss on
	// Helper alone, unchanged by the strict check).
	c, g := newSuggestFixture(t)
	g.unreadable[sugHelperInB] = true
	g.suggest["Helper"] = nil
	if got := suggestions(t, c, "context", `{"query":"Helper"}`); len(got) != 0 {
		t.Errorf("exact query: did_you_mean = %q, want none", got)
	}
}

// TestCodeMissCheckStopsAtTheFirstEligibleMatch: Greet's first match is live,
// its second fails its batch read. The check reads one seed at a time and
// stops at the live one, so Greet is suggested; reading both at once (no
// limit) would fail the check and lose the correction.
//
// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestCodeMissCheckStopsAtTheFirstEligibleMatch(t *testing.T) {
	c, g := newSuggestFixture(t)
	g.failing[sugGreetBad] = true
	if got, want := suggestions(t, c, "context", `{"query":"gret"}`), []string{"Greet"}; !slices.Equal(got, want) {
		t.Fatalf("did_you_mean = %q, want %q", got, want)
	}
}

// TestCodeMissReportsTheLargestDamageItsReadsSaw: a miss's damaged_entities is
// the largest count any read behind it reported: the name index's reply, a
// candidate check that kept its name, or one that found no eligible seed.
//
// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestCodeMissReportsTheLargestDamageItsReadsSaw(t *testing.T) {
	for _, tc := range []struct {
		name         string
		names        int
		helper, gone int
		want         int
	}{
		{"kept candidate", 1, 3, 0, 3},
		{"dropped candidate", 1, 3, 4, 4},
		{"name index", 7, 3, 4, 7},
	} {
		c, g := newSuggestFixture(t)
		g.namesDamaged["helpd"] = tc.names
		g.damaged["Helper"] = tc.helper
		g.damaged["removedHelper"] = tc.gone
		resp := decodeResp(t, mustServe(t, c, "context", []byte(`{"query":"helpd"}`)))
		if len(resp.Misses) != 1 || !slices.Equal(resp.Misses[0].DidYouMean, []string{"Helper"}) || resp.DamagedEntities != tc.want {
			t.Errorf("%s: misses %+v, damaged_entities %d; want [Helper] and %d", tc.name, resp.Misses, resp.DamagedEntities, tc.want)
		}
	}
}

// TestCodeMissOmitsCandidatesRoutedAsPathHandleOrNL (task 1.5): with a live
// module titled github.com/c360studio/semsource and no file at that path, the
// mixed-case module path misses on the path route. Its folded suggestion would
// take the path route again and miss, so it is omitted, as are a handle and a
// whitespace (nl) candidate; the symbol correction beside them stays.
//
// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestCodeMissOmitsCandidatesRoutedAsPathHandleOrNL(t *testing.T) {
	c, g := newSuggestFixture(t)
	got := suggestions(t, c, "context", `{"query":"github.com/c360studio/SemSource"}`)
	if want := []string{"InvalidQueryRequest"}; !slices.Equal(got, want) {
		t.Fatalf("did_you_mean = %q, want %q", got, want)
	}
	// No title equals a handle, so a handle checked as a symbol would be
	// dropped anyway; the routing rule says it is never looked up at all.
	for _, q := range g.resolves {
		if q.Query == sugLiveIQR {
			t.Fatalf("the handle candidate was resolved as a symbol: %+v", q)
		}
	}
}

// TestSearchMissKeepsRemovedNames (task 1.6, guard): search keeps removed
// symbols in its recall, so its miss suggestions are the name index's own.
//
// spec: fusion-gateway / Code answers leave out symbols removed from a live file
func TestSearchMissKeepsRemovedNames(t *testing.T) {
	c, _ := newSuggestFixture(t)
	resp := decodeResp(t, mustServe(t, c, "search", mustJSON(fusion.Request{Query: "subscribeQuery"})))
	if len(resp.Misses) != 1 || !slices.Equal(resp.Misses[0].DidYouMean, []string{"subscribeQueries", "removedHelper", "Run"}) {
		t.Fatalf("search misses = %+v, want the index's three names", resp.Misses)
	}
}
