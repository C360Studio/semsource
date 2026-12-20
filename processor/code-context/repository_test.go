package codecontext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	handlerdoc "github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// The fixture of the fusion-gateway repository scenarios: two boot source
// systems under one authority.
const (
	repoOrg      = "acme"
	repoPlatform = "semsource-1a2b3c"
	repoA        = "github-com-acme-a"
	repoB        = "github-com-acme-b"
)

// repoID builds a code entity ID in one of the fixture's systems.
func repoID(system, kind, instance string) string {
	return repoOrg + "." + repoPlatform + "." + system + ".golang." + kind + "." + instance
}

// limitedGraph stands in for the graph the engine reads. Unlike MemGraph it
// honours Resolve's Limit, as the name index does, so the engine's 40-candidate
// cut is real here; it records each resolve and counts every read.
type limitedGraph struct {
	*fusiontest.MemGraph
	resolves []fusion.ResolveQuery
	reads    atomic.Int64
	// unreadable IDs hydrate as a per-entity fault, as a damaged entity does.
	unreadable map[string]bool
	// failing IDs fail the whole batch read that asks for them. slow IDs hold
	// it until its context ends, or, when serialized, until release: a
	// serialized graph serves one batch read at a time, as graph-ingest's one
	// subscription does, and a cancelled client does not free it.
	failing, slow map[string]bool
	serialized    bool
	release       chan struct{}
	serving       chan struct{} // the one serving slot, made on first use
	slotOnce      sync.Once
	// suggest, when set, is the name index's did_you_mean reply per query.
	suggest map[string][]string
	// unknown IDs hydrate as unaccounted for (UnhydratedUnknown). damaged and
	// namesDamaged are the damaged_entities count a Resolve or a Names reply
	// reports, per query.
	unknown               map[string]bool
	damaged, namesDamaged map[string]int
}

func (g *limitedGraph) Resolve(ctx context.Context, q fusion.ResolveQuery) (fusion.Resolution, error) {
	g.reads.Add(1)
	g.resolves = append(g.resolves, q)
	res, err := g.MemGraph.Resolve(ctx, q)
	res.DamagedEntities = g.damaged[q.Query]
	if q.Limit > 0 && len(res.Seeds) > q.Limit {
		res.Seeds = res.Seeds[:q.Limit]
	}
	return res, err
}

func (g *limitedGraph) Entity(ctx context.Context, id string) (*fusion.Entity, error) {
	g.reads.Add(1)
	return g.MemGraph.Entity(ctx, id)
}

func (g *limitedGraph) Entities(ctx context.Context, ids []string) (fusion.Hydration, error) {
	g.reads.Add(1)
	if g.serialized {
		g.slotOnce.Do(func() { g.serving = make(chan struct{}, 1) })
		select {
		case g.serving <- struct{}{}:
		case <-ctx.Done(): // the client gives up waiting; the slot stays held
			return fusion.Hydration{}, ctx.Err()
		}
		defer func() { <-g.serving }()
	}
	for _, id := range ids {
		if g.failing[id] {
			return fusion.Hydration{}, errors.New("batch read failed")
		}
		if g.slow[id] {
			if g.serialized {
				<-g.release
			} else {
				<-ctx.Done()
			}
			return fusion.Hydration{}, ctx.Err()
		}
	}
	readable := make([]string, 0, len(ids))
	var faults []fusion.Unhydrated
	for _, id := range ids {
		if g.unreadable[id] {
			faults = append(faults, fusion.Unhydrated{Handle: id, Reason: fusion.UnhydratedError})
			continue
		}
		if g.unknown[id] {
			faults = append(faults, fusion.Unhydrated{Handle: id, Reason: fusion.UnhydratedUnknown})
			continue
		}
		readable = append(readable, id)
	}
	h, err := g.MemGraph.Entities(ctx, readable)
	h.Unhydrated = append(h.Unhydrated, faults...)
	return h, err
}

func (g *limitedGraph) Neighbors(ctx context.Context, id string, preds []string, dir fusion.Direction) (fusion.Neighbors, error) {
	g.reads.Add(1)
	return g.MemGraph.Neighbors(ctx, id, preds, dir)
}

func (g *limitedGraph) Names(ctx context.Context, query string, limit int) (fusion.Names, error) {
	g.reads.Add(1)
	if g.suggest != nil {
		return fusion.Names{Names: g.suggest[query], DamagedEntities: g.namesDamaged[query]}, nil
	}
	return g.MemGraph.Names(ctx, query, limit)
}

// newRepositoryComponent wires a running component of the given lens over g the
// way Start does: the path decorator inside, the engines built by buildEngines.
func newRepositoryComponent(t *testing.T, lensKind string, g *limitedGraph) *Component {
	t.Helper()
	systems := []string{repoA, repoB}
	c := &Component{
		name:          lensKind + "-context",
		lensKind:      lensKind,
		subjectRoot:   lensKind + ".v1.",
		org:           repoOrg,
		platform:      repoPlatform,
		sourceSystems: systems,
		graph: pathSeedClient{
			RetrievalClient: g,
			lens:            lensKind,
			authority:       entityid.Authority{Org: repoOrg, Platform: repoPlatform},
			systems:         systems,
		},
		logger:    slog.Default(),
		running:   true,
		startTime: time.Now(),
	}
	resolver := fusion.NewBodyResolver(fusion.MapStoreResolver{graph.BodyStoreInstance: fusiontest.NewMemStore()})
	if err := c.buildEngines(resolver, slog.Default()); err != nil {
		t.Fatal(err)
	}
	return c
}

// addSymbol adds a code symbol with a display name and a path.
func addSymbol(g *limitedGraph, id, name, path string) {
	g.AddEntity(id, map[string]any{ast.DcTitle: name, ast.CodeType: "function", ast.CodePath: path})
}

func nodeHandles(resp fusion.Response) []string {
	out := make([]string, 0, len(resp.Nodes))
	for _, n := range resp.Nodes {
		out = append(out, n.Handle)
	}
	return out
}

// TestRepositoryScope_NLSearchNarrowsTheScope: an NL search naming a repository
// sends only that system's prefixes, which the substrate applies before ranking.
//
// spec: fusion-gateway / A fusion request can name one repository
func TestRepositoryScope_NLSearchNarrowsTheScope(t *testing.T) {
	g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
	c := newRepositoryComponent(t, "code", g)

	mustServe(t, c, "search", []byte(`{"query":"where is retry handled","repository":"github-com-acme-b"}`))

	want := []string{
		"acme.semsource-1a2b3c.github-com-acme-b.golang",
		"acme.semsource-1a2b3c.github-com-acme-b.python",
		"acme.semsource-1a2b3c.github-com-acme-b.typescript",
		"acme.semsource-1a2b3c.github-com-acme-b.javascript",
		"acme.semsource-1a2b3c.github-com-acme-b.java",
		"acme.semsource-1a2b3c.github-com-acme-b.svelte",
		"acme.semsource-1a2b3c.github-com-acme-b.c",
		"acme.semsource-1a2b3c.github-com-acme-b.cpp",
		"acme.semsource-1a2b3c.github-com-acme-b.rust",
	}
	if len(g.resolves) != 1 || !slices.Equal(g.resolves[0].Scope, want) {
		t.Fatalf("resolves = %+v, want one with scope %v", g.resolves, want)
	}
}

// fortyStarts adds 40 `Start` functions in system a, which the name index ranks
// ahead of everything in system b, and returns their IDs.
func fortyStarts(g *limitedGraph) []string {
	ids := make([]string, 0, 40)
	for i := range 40 {
		id := repoID(repoA, "function", fmt.Sprintf("pkg%02d-Start", i))
		addSymbol(g, id, "Start", fmt.Sprintf("pkg%02d/start.go", i))
		ids = append(ids, id)
	}
	return ids
}

// TestRepositoryScope_FortyFirstExactMatchIsASeed: the one `Start` in b ranks
// 41st by name, past the engine's 40-candidate cut; the repository filter runs
// before that cut, so the answer is b's `Start`, not a miss.
//
// spec: fusion-gateway / A fusion request can name one repository
func TestRepositoryScope_FortyFirstExactMatchIsASeed(t *testing.T) {
	g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
	inB := repoID(repoB, "function", "engine-Start")
	addSymbol(g, inB, "Start", "engine/start.go")
	g.SetResolve("Start", append(fortyStarts(g), inB)...)
	c := newRepositoryComponent(t, "code", g)

	resp := decodeResp(t, mustServe(t, c, "context", []byte(`{"query":"Start","repository":"github-com-acme-b"}`)))
	if got := nodeHandles(resp); !slices.Equal(got, []string{inB}) {
		t.Fatalf("context nodes = %v, misses = %+v; want only %s", got, resp.Misses, inB)
	}

	// The same request without a repository is unchanged: the cut keeps a's 40.
	resp = decodeResp(t, mustServe(t, c, "context", []byte(`{"query":"Start"}`)))
	if slices.Contains(nodeHandles(resp), inB) {
		t.Fatalf("unscoped context reached past the 40-candidate cut: %v", nodeHandles(resp))
	}
}

// TestRepositoryScope_SymbolDamageOutsideTheSystemIsNeverRead: an unreadable
// `Start` in another system is filtered out before hydration, so it neither
// fails the answer nor surfaces as an unhydrated handle in it.
//
// spec: fusion-gateway / A fusion request can name one repository
func TestRepositoryScope_SymbolDamageOutsideTheSystemIsNeverRead(t *testing.T) {
	g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
	inA := repoID(repoA, "function", "gateway-Start")
	inB := repoID(repoB, "function", "engine-Start")
	addSymbol(g, inA, "Start", "gateway/start.go")
	addSymbol(g, inB, "Start", "engine/start.go")
	g.SetResolve("Start", inA, inB)
	g.unreadable = map[string]bool{inA: true}
	c := newRepositoryComponent(t, "code", g)

	for _, verb := range []string{"context", "search"} {
		resp := decodeResp(t, mustServe(t, c, verb, []byte(`{"query":"Start","repository":"github-com-acme-b"}`)))
		if got := nodeHandles(resp); !slices.Equal(got, []string{inB}) || len(resp.Unhydrated) != 0 {
			t.Errorf("%s: nodes = %v, unhydrated = %+v; want only %s and nothing unhydrated", verb, got, resp.Unhydrated, inB)
		}
	}
}

// TestRepositoryScope_SearchKeepsFoldedMatchesPastTheFortieth: a scoped symbol
// search keeps the case-folded recall of search (b's `start` too) and nothing
// from a.
//
// spec: fusion-gateway / A fusion request can name one repository
func TestRepositoryScope_SearchKeepsFoldedMatchesPastTheFortieth(t *testing.T) {
	g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
	upper := repoID(repoB, "function", "engine-Start")
	lower := repoID(repoB, "function", "engine-start")
	addSymbol(g, upper, "Start", "engine/start.go")
	addSymbol(g, lower, "start", "engine/start.go")
	g.SetResolve("Start", append(fortyStarts(g), upper, lower)...)
	c := newRepositoryComponent(t, "code", g)

	resp := decodeResp(t, mustServe(t, c, "search", []byte(`{"query":"Start","repository":"github-com-acme-b"}`)))
	got := nodeHandles(resp)
	slices.Sort(got)
	want := []string{lower, upper}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("search nodes = %v, want exactly %v", got, want)
	}
}

// TestRepositoryScope_PathAndPrefixKeepToTheSystem: a code path, a docs path and
// a docs ID prefix each resolve only inside the named system.
//
// spec: fusion-gateway / A fusion request can name one repository
func TestRepositoryScope_PathAndPrefixKeepToTheSystem(t *testing.T) {
	t.Run("code path", func(t *testing.T) {
		g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
		fileA := repoID(repoA, "file", "reader-reader-go")
		fileB := repoID(repoB, "file", "reader-reader-go")
		for _, id := range []string{fileA, fileB} {
			g.AddEntity(id, map[string]any{ast.DcTitle: "reader.go", ast.CodeType: string(ast.TypeFile), ast.CodePath: "reader/reader.go"})
		}
		g.SetResolve("reader.go", fileA, fileB)
		c := newRepositoryComponent(t, "code", g)

		resp := decodeResp(t, mustServe(t, c, "file", []byte(`{"query":"reader/reader.go","repository":"github-com-acme-b"}`)))
		if got := nodeHandles(resp); !slices.Equal(got, []string{fileB}) {
			t.Fatalf("file nodes = %v, want only %s", got, fileB)
		}
	})

	// A same-named file in another system is never read, so its damage cannot
	// fail the scoped lookup; damage inside the system still does.
	codePathWithDamage := func(t *testing.T, damaged string) (*Component, string, string) {
		t.Helper()
		g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
		fileA := repoID(repoA, "file", "reader-reader-go")
		fileB := repoID(repoB, "file", "reader-reader-go")
		for _, id := range []string{fileA, fileB} {
			g.AddEntity(id, map[string]any{ast.DcTitle: "reader.go", ast.CodeType: string(ast.TypeFile), ast.CodePath: "reader/reader.go"})
		}
		g.SetResolve("reader.go", fileA, fileB)
		g.unreadable = map[string]bool{map[string]string{repoA: fileA, repoB: fileB}[damaged]: true}
		return newRepositoryComponent(t, "code", g), fileA, fileB
	}

	t.Run("code path beside a damaged file in another system", func(t *testing.T) {
		c, _, fileB := codePathWithDamage(t, repoA)
		resp := decodeResp(t, mustServe(t, c, "file", []byte(`{"query":"reader/reader.go","repository":"github-com-acme-b"}`)))
		if got := nodeHandles(resp); !slices.Equal(got, []string{fileB}) {
			t.Fatalf("file nodes = %v, want only %s", got, fileB)
		}
	})

	t.Run("code path whose own candidate is damaged", func(t *testing.T) {
		c, _, fileB := codePathWithDamage(t, repoB)
		_, err := c.serve(context.Background(), "file", []byte(`{"query":"reader/reader.go","repository":"github-com-acme-b"}`))
		if err == nil || !strings.Contains(err.Error(), fileB+" unreadable") {
			t.Fatalf("serve error = %v, want the unreadable %s to fail the lookup", err, fileB)
		}
	})

	t.Run("docs path", func(t *testing.T) {
		g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
		authority := entityid.Authority{Org: repoOrg, Platform: repoPlatform}
		docB, err := handlerdoc.DocumentEntityID(authority, repoB, "README.md")
		if err != nil {
			t.Fatal(err)
		}
		docA, err := handlerdoc.DocumentEntityID(authority, repoA, "README.md")
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{docA, docB} {
			g.AddEntity(id, map[string]any{ast.DcTitle: "Readme", source.DocFilePath: "README.md"})
		}
		c := newRepositoryComponent(t, "docs", g)

		resp := decodeResp(t, mustServe(t, c, "context", []byte(`{"query":"README.md","repository":"github-com-acme-b"}`)))
		if got := nodeHandles(resp); !slices.Equal(got, []string{docB}) {
			t.Fatalf("docs path nodes = %v, want only %s", got, docB)
		}
	})

	t.Run("docs prefix of another system", func(t *testing.T) {
		g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
		prefixA := "acme.semsource-1a2b3c.github-com-acme-a.web"
		docA := prefixA + ".doc.readme"
		g.AddEntity(docA, map[string]any{ast.DcTitle: "Readme"})
		g.SetResolve(prefixA, docA)
		c := newRepositoryComponent(t, "docs", g)

		resp := decodeResp(t, mustServe(t, c, "context", []byte(`{"query":"`+prefixA+`","repository":"github-com-acme-b"}`)))
		if len(resp.Nodes) != 0 {
			t.Fatalf("a prefix in another system returned %v, want nothing", nodeHandles(resp))
		}
		for _, q := range g.resolves {
			if q.Query == prefixA {
				t.Fatalf("the other system's prefix was read: %+v", g.resolves)
			}
		}
	})

}

// TestRepositoryScope_RefusedBeforeAnyRead: an unknown system, or a repository
// beside an explicit scope, is a 400 invalid_request with no graph read, on the
// HTTP route and over NATS alike.
//
// spec: fusion-gateway / A fusion request can name one repository
func TestRepositoryScope_RefusedBeforeAnyRead(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		wantText []string
	}{
		{
			name:     "unknown system",
			body:     `{"query":"Start","repository":"github-com-acme-z"}`,
			wantText: []string{"github-com-acme-z", repoA, repoB},
		},
		{
			name:     "explicit empty system",
			body:     `{"query":"Start","repository":""}`,
			wantText: []string{`unknown repository ""`, repoA, repoB},
		},
		{
			name:     "explicit null system",
			body:     `{"query":"Start","repository":null}`,
			wantText: []string{"unknown repository null", repoA, repoB},
		},
		{
			name:     "beside a scope",
			body:     `{"query":"Start","repository":"github-com-acme-b","scope":["acme.semsource-1a2b3c.github-com-acme-a.golang"]}`,
			wantText: []string{"scope"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
			c := newRepositoryComponent(t, "code", g)

			rec := httptest.NewRecorder()
			c.handleHTTP(rec, httptest.NewRequest(http.MethodPost, "/code-context/context", strings.NewReader(tt.body)), "context")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body=%s", rec.Code, rec.Body)
			}
			var env fusionHTTPErrorEnvelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("decode envelope: %v", err)
			}
			if env.Error.Code != "invalid_request" || env.Error.Class != "invalid" || env.Error.Retryable {
				t.Fatalf("envelope = %+v, want invalid_request / invalid / retryable false", env.Error)
			}
			for _, w := range tt.wantText {
				if !strings.Contains(env.Error.Message, w) {
					t.Errorf("message %q does not name %q", env.Error.Message, w)
				}
			}

			_, err := c.serve(context.Background(), "context", []byte(tt.body))
			var ce *errs.ClassifiedError
			if !errors.As(err, &ce) || ce.Class != errs.ErrorInvalid || ce.Code != "invalid_request" ||
				!strings.Contains(err.Error(), tt.wantText[0]) {
				t.Errorf("NATS serve error = %v, want an invalid invalid_request naming %q", err, tt.wantText[0])
			}
			if n := g.reads.Load(); n != 0 {
				t.Errorf("graph reads = %d, want none before the refusal", n)
			}
		})
	}
	// The control: an omitted repository is not refused, and the unscoped
	// query answers from every system over HTTP and NATS alike.
	t.Run("omitted", func(t *testing.T) {
		g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
		inA := repoID(repoA, "function", "gateway-Start")
		inB := repoID(repoB, "function", "engine-Start")
		addSymbol(g, inA, "Start", "gateway/start.go")
		addSymbol(g, inB, "Start", "engine/start.go")
		g.SetResolve("Start", inA, inB)
		c := newRepositoryComponent(t, "code", g)
		want := []string{inA, inB}

		rec := httptest.NewRecorder()
		c.handleHTTP(rec, httptest.NewRequest(http.MethodPost, "/code-context/context", strings.NewReader(`{"query":"Start"}`)), "context")
		if rec.Code != http.StatusOK {
			t.Fatalf("HTTP status = %d, want 200; body=%s", rec.Code, rec.Body)
		}
		got := nodeHandles(decodeResp(t, rec.Body.Bytes()))
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("HTTP nodes = %v, want %v", got, want)
		}

		got = nodeHandles(decodeResp(t, mustServe(t, c, "context", []byte(`{"query":"Start"}`))))
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("NATS nodes = %v, want %v", got, want)
		}
	})
}
