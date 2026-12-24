package codecontext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	"github.com/c360studio/semsource/source/fusion/lens/code"
)

// cappedGraph refuses, as natsclient's responder does, every batch whose
// entities' sizes add up to more than limit; an ID without a size weighs 1.
// Every batch sent is recorded.
type cappedGraph struct {
	*fusiontest.MemGraph
	sizes   map[string]int
	limit   int
	err     error // returned instead, when set
	batches [][]string
}

func (g *cappedGraph) Entities(ctx context.Context, ids []string) (fusion.Hydration, error) {
	g.batches = append(g.batches, slices.Clone(ids))
	if g.err != nil {
		return fusion.Hydration{}, g.err
	}
	total := 0
	for _, id := range ids {
		total += max(1, g.sizes[id])
	}
	if total > g.limit {
		return fusion.Hydration{}, errs.ClassifiedCode(errs.ErrorInvalid, natsclient.ErrorCodeResponseTooLarge,
			errors.New("response exceeds active NATS maximum payload"))
	}
	return g.MemGraph.Entities(ctx, ids)
}

// spec: fusion-gateway / The fusion graph client maps onto graph query verbs
func TestSplitBatchClient(t *testing.T) {
	mem := fusiontest.NewMemGraph()
	for _, id := range []string{"a", "b", "c", "e"} {
		mem.AddEntity(id, map[string]any{})
	}
	read := func(g *cappedGraph, ids ...string) (got, lost []string, err error) {
		h, err := splitBatchClient{g}.Entities(context.Background(), ids)
		for _, e := range h.Entities {
			got = append(got, e.ID)
		}
		for _, u := range h.Unhydrated {
			lost = append(lost, u.Handle)
		}
		return got, lost, err
	}

	t.Run("halves until each part fits", func(t *testing.T) {
		g := &cappedGraph{MemGraph: mem, limit: 10, sizes: map[string]int{"b": 10, "c": 4}}
		got, lost, err := read(g, "e", "b", "gone", "c", "b", "a")
		if err != nil || !slices.Equal(got, []string{"e", "b", "c", "a"}) || !slices.Equal(lost, []string{"gone"}) {
			t.Fatalf("got %v, unhydrated %v, err %v; want e b c a in request order, gone unhydrated", got, lost, err)
		}
		// 17 is refused; e+b is 11, refused; e, then b, fit; gone+c+a is 6.
		want := [][]string{{"e", "b", "gone", "c", "b", "a"}, {"e", "b"}, {"e"}, {"b"}, {"gone", "c", "a"}}
		if !slices.EqualFunc(g.batches, want, slices.Equal) {
			t.Fatalf("batches %v, want %v", g.batches, want)
		}
	})
	t.Run("a batch that fits is one read", func(t *testing.T) {
		g := &cappedGraph{MemGraph: mem, limit: 10}
		if got, _, err := read(g, "a", "b"); err != nil || !slices.Equal(got, []string{"a", "b"}) || len(g.batches) != 1 {
			t.Fatalf("got %v, err %v in %d reads; want a b in one", got, err, len(g.batches))
		}
	})
	t.Run("another error is not split", func(t *testing.T) {
		boom := errors.New("graph.query.batch: timeout")
		g := &cappedGraph{MemGraph: mem, err: boom}
		if _, _, err := read(g, "a", "b"); !errors.Is(err, boom) || len(g.batches) != 1 {
			t.Fatalf("err %v in %d reads, want the timeout after one", err, len(g.batches))
		}
	})
	t.Run("one ID too large on its own fails", func(t *testing.T) {
		for _, want := range [][][]string{{{"b"}}, {{"b", "b"}, {"b"}}} {
			g := &cappedGraph{MemGraph: mem, limit: 5, sizes: map[string]int{"b": 6}}
			var ce *errs.ClassifiedError
			if _, _, err := read(g, want[0]...); !errors.As(err, &ce) || ce.Code != "response_too_large" ||
				!slices.EqualFunc(g.batches, want, slices.Equal) {
				t.Fatalf("%v: err %v, batches %v; want response_too_large after %v", want[0], err, g.batches, want)
			}
		}
	})
	t.Run("one repeated ID that fits alone is read", func(t *testing.T) {
		g := &cappedGraph{MemGraph: mem, limit: 10, sizes: map[string]int{"b": 6}}
		got, _, err := read(g, "b", "b")
		if err != nil || !slices.Equal(got, []string{"b"}) || !slices.EqualFunc(g.batches, [][]string{{"b", "b"}, {"b"}}, slices.Equal) {
			t.Fatalf("got %v, err %v, batches %v; want b once, from a second read of [b]", got, err, g.batches)
		}
	})
	t.Run("a half that fails fails the read", func(t *testing.T) {
		for _, ids := range [][]string{{"b", "a"}, {"a", "b"}} {
			g := &cappedGraph{MemGraph: mem, limit: 5, sizes: map[string]int{"b": 6}}
			if got, _, err := read(g, ids...); err == nil || len(got) != 0 {
				t.Fatalf("%v: got %v, err %v; want no entities and the refusal", ids, got, err)
			}
		}
	})
}

// TestOversizedBatchStillAnswers: through the component's own client
// composition, a literal search and an exact-name lookup whose candidate batch
// is refused as too large both answer.
// spec: fusion-gateway / The fusion graph client maps onto graph query verbs
func TestOversizedBatchStillAnswers(t *testing.T) {
	mem := fusiontest.NewMemGraph()
	g := &cappedGraph{MemGraph: mem, limit: 10, sizes: map[string]int{}}
	var ids []string
	for i := range 3 {
		id := addFunc(mem, "github-com-acme-engine", fmt.Sprintf("p%d-Start", i), fmt.Sprintf("p%d/s.go", i), 1, false)
		mem.AddEntity(id, map[string]any{ast.DcTitle: "Start", ast.CodeType: "function", ast.CodePath: fmt.Sprintf("p%d/s.go", i)})
		g.sizes[id] = 6 // any two are refused
		ids = append(ids, id)
	}
	mem.SetResolve("Start", ids...)
	composed := retrievalClient(g, configWith(t, `{"lens":"code"}`), component.Dependencies{})
	c := &Component{
		name: "code-context", lensKind: "code", subjectRoot: "code.v1.",
		graph: composed, logger: slog.Default(), running: true, startTime: time.Now(),
	}
	lookup := func(_ context.Context, value string) ([]string, error) {
		if value == "graph.query.batch" {
			return ids, nil
		}
		return nil, nil
	}
	resolver := fusion.NewBodyResolver(fusion.MapStoreResolver{graph.BodyStoreInstance: fusiontest.NewMemStore()})
	if err := c.setEngines(seedClients(composed, "code", lookup), resolver, slog.Default()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ verb, query string }{{"search", "graph.query.batch"}, {"context", "Start"}} {
		body, _ := json.Marshal(fusion.Request{Query: tc.query})
		got := decodeResp(t, mustServe(t, c, tc.verb, body))
		if len(got.Nodes) != 3 {
			t.Errorf("%s %q: %d nodes, want all 3", tc.verb, tc.query, len(got.Nodes))
		}
	}
}

// The sentences a note opens with when a read left something out, copied from
// the requirement as literal oracles.
const (
	wantReadFailed = "The read of this symbol's dependents failed, so entries and total do not count them."
	wantUnreadTwo  = "Dependents that could not be read, so they are missing from entries and total: 2."
	wantDamagedTwo = "The index reported 2 damaged entities on this read, so dependents may be missing from entries and total."
)

// TestImpactDependentsNoteOpensWithWhatAReadLeftOut: each sentence that
// applies opens the note, for a Go seed ahead of its own note and for a C seed
// (no coverage row) as the whole note; a dependent with two roles is counted once.
// spec: fusion-gateway / A dependents read that leaves a dependent out says so
// spec: fusion-gateway / A Go seed's note says which provider answered
func TestImpactDependentsNoteOpensWithWhatAReadLeftOut(t *testing.T) {
	mem := fusiontest.NewMemGraph()
	read := addFunc(mem, "github-com-acme-engine", "Ingest", "a.go", 1, false)
	healthy := []fusion.Edge{{Predicate: ast.CodeCalls, Target: read}}
	lost := func(name string) string { return depPrefix + "github-com-acme-engine.golang.function." + name }
	lossy := append(slices.Clone(healthy),
		fusion.Edge{Predicate: ast.CodeCalls, Target: lost("LostA")},
		fusion.Edge{Predicate: ast.CodeReferences, Target: lost("LostA")},
		fusion.Edge{Predicate: ast.CodeCalls, Target: lost("LostB")})

	for _, seed := range []struct{ name, id, own string }{
		{"go", depSeed, wantGoCallableNote}, // never hydrates itself: no read sentence for that
		{"c", depPrefix + "github-com-acme-engine.c.function.ingest", ""},
	} {
		for _, tc := range []struct {
			name     string
			incoming fusion.Neighbors
			err      error
			total    int
			opening  string
		}{
			{"healthy", fusion.Neighbors{Edges: healthy}, nil, 1, ""},
			{"failed neighbors read", fusion.Neighbors{}, errors.New("relationships: timeout"), 0, wantReadFailed},
			{"unhydrated", fusion.Neighbors{Edges: lossy}, nil, 1, wantUnreadTwo},
			{"damaged", fusion.Neighbors{Edges: healthy, DamagedEntities: 2}, nil, 1, wantDamagedTwo},
			{"unhydrated and damaged", fusion.Neighbors{Edges: lossy, DamagedEntities: 2}, nil, 1, wantUnreadTwo + " " + wantDamagedTwo},
		} {
			t.Run(seed.name+" "+tc.name, func(t *testing.T) {
				g := &incomingGraph{MemGraph: mem, seed: seed.id, incoming: tc.incoming, err: tc.err}
				resp := fusion.Response{Nodes: []fusion.Node{{Name: "x", Handle: seed.id}}}
				d := listDependents(context.Background(), g, code.New(), resp, dependentsPage{Limit: 25})[seed.id]
				want := tc.opening
				if want != "" && seed.own != "" {
					want += " "
				}
				want += seed.own
				if d.Note != want || d.Total != tc.total || d.Complete {
					t.Fatalf("total %d, complete %v, note %q\nwant total %d, complete false, note %q",
						d.Total, d.Complete, d.Note, tc.total, want)
				}
			})
		}
	}
}
