package codecontext

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	"github.com/c360studio/semsource/source/fusion/lens/docs"
	srcvocab "github.com/c360studio/semsource/source/vocabulary"
)

// newSeededComponent builds a component whose engines wrap g exactly as
// buildEngine does (seedClients), so the handle path under test is production's.
func newSeededComponent(t *testing.T, lensKind string, g fusion.RetrievalClient, store *fusiontest.MemStore) *Component {
	t.Helper()
	resolver := fusion.NewBodyResolver(fusion.MapStoreResolver{graph.BodyStoreInstance: store})
	search, exact := seedClients(g, lensKind, nil)
	eng, err := fusion.NewEngine(search, resolver, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	c := &Component{
		name: "code-context", lensKind: lensKind, subjectRoot: lensKind + ".v1.",
		graph: g, engine: eng, exactEngine: eng,
		logger: slog.Default(), running: true, startTime: time.Now(),
	}
	if exact != nil {
		if c.exactEngine, err = fusion.NewEngine(exact, resolver, slog.Default()); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

// TestHandleSeedCode: a full code handle answers exactly its entity on the
// exact (context) and folded (search) engines alike, although the name index
// would also have returned the StartAll neighbour sharing its prefix; an absent
// handle is a miss. Wrong behaviour it rules out: the handle routed to symbol
// mode, where the exact-title filter drops it, or to a prefix read that also
// seeds StartAll.
// spec: fusion-gateway / A full handle resolves as one exact seed
func TestHandleSeedCode(t *testing.T) {
	const (
		start    = "acme.semsource-1a2b3c.github-com-acme-svc.golang.function.Start"
		startAll = "acme.semsource-1a2b3c.github-com-acme-svc.golang.function.StartAll"
		absent   = "acme.semsource-1a2b3c.github-com-acme-svc.golang.function.Sta"
	)
	g := fusiontest.NewMemGraph()
	store := fusiontest.NewMemStore()
	store.Set("body:start", "func Start() {}")
	g.AddEntity(start, map[string]any{
		ast.DcTitle: "Start", ast.CodeType: "function", ast.CodePath: "svc.go",
		ast.CodeBodyStore: graph.BodyStoreInstance, ast.CodeBodyKey: "body:start",
	})
	g.AddEntity(startAll, map[string]any{ast.DcTitle: "StartAll", ast.CodeType: "function", ast.CodePath: "svc.go"})
	// What an underlying prefix-style resolve would hand back for each query.
	g.SetResolve(start, start, startAll)
	g.SetResolve(absent, start, startAll)
	c := newSeededComponent(t, "code", g, store)

	for _, verb := range []string{"context", "search"} {
		resp := decodeResp(t, mustServe(t, c, verb, mustJSON(fusion.Request{Query: start, Want: []fusion.Want{fusion.WantBody}})))
		if got := nodeHandles(resp); len(got) != 1 || got[0] != start {
			t.Fatalf("%s %s: handles = %v, want exactly [%s]", verb, start, got, start)
		}
		if resp.Nodes[0].Body != "func Start() {}" {
			t.Errorf("%s: body = %q, want the verbatim body", verb, resp.Nodes[0].Body)
		}

		miss := decodeResp(t, mustServe(t, c, verb, mustJSON(fusion.Request{Query: absent})))
		if len(miss.Nodes) != 0 || len(miss.Misses) != 1 || miss.Misses[0].Query != absent {
			t.Errorf("%s absent handle: nodes = %v, misses = %+v; want a miss and no nodes", verb, nodeHandles(miss), miss.Misses)
		}
	}
}

// TestHandleSeedDocs: a passage handle seeds that passage alone, not its "-10"
// sibling an ID-prefix read also matches; a partial prefix keeps prefix
// resolution and still returns both.
// spec: fusion-gateway / A full handle resolves as one exact seed
func TestHandleSeedDocs(t *testing.T) {
	const (
		p1    = "acme.semsource-1a2b3c.github-com-acme-svc.web.passage.readme-1"
		p10   = "acme.semsource-1a2b3c.github-com-acme-svc.web.passage.readme-10"
		alone = "acme.semsource-1a2b3c.github-com-acme-svc.web.passage.readme-2"
	)
	g := fusiontest.NewMemGraph()
	store := fusiontest.NewMemStore()
	store.Set("body:p1", "Passage one.")
	store.Set("body:p10", "Passage ten.")
	for id, key := range map[string]string{p1: "body:p1", p10: "body:p10"} {
		g.AddEntity(id, map[string]any{
			srcvocab.DocType: "passage", srcvocab.DcTitle: id, srcvocab.DocFilePath: "README.md",
			srcvocab.DocBodyStore: graph.BodyStoreInstance, srcvocab.DocBodyKey: key,
		})
	}
	g.SetResolve(p1, p1, p10)
	g.SetResolve(alone, p1, p10)
	prefix := "acme.semsource-1a2b3c.github-com-acme-svc.web.passage"
	g.SetResolve(prefix, p1, p10)
	c := newSeededComponent(t, "docs", g, store)

	resp := decodeResp(t, mustServe(t, c, "context", mustJSON(fusion.Request{Query: p1})))
	if got := nodeHandles(resp); len(got) != 1 || got[0] != p1 || resp.Nodes[0].Body != "Passage one." {
		t.Fatalf("passage handle: handles = %v, nodes = %+v; want exactly [%s] with its body", got, resp.Nodes, p1)
	}

	miss := decodeResp(t, mustServe(t, c, "context", mustJSON(fusion.Request{Query: alone})))
	if len(miss.Nodes) != 0 || len(miss.Misses) != 1 {
		t.Errorf("absent passage handle: nodes = %v, misses = %+v; want a miss", nodeHandles(miss), miss.Misses)
	}

	partial := decodeResp(t, mustServe(t, c, "context", mustJSON(fusion.Request{Query: prefix})))
	if got := nodeHandles(partial); len(got) != 2 {
		t.Errorf("partial prefix: handles = %v, want both passages (prefix resolution unchanged)", got)
	}
}

// TestHandleSeedReadFailure: a handle whose one read failed for that ID is
// still a seed, so the engine reports it unhydrated instead of claiming a miss
// the read never established.
// spec: fusion-gateway / A full handle resolves as one exact seed
func TestHandleSeedReadFailure(t *testing.T) {
	const id = "acme.semsource-1a2b3c.github-com-acme-svc.golang.function.Start"
	c := handleSeedClient{erroringHydration{fusiontest.NewMemGraph()}, func(string) bool { return true }}
	res, err := c.Resolve(t.Context(), fusion.ResolveQuery{Query: id, Mode: fusion.ResolveModeSymbol})
	if err != nil || len(res.Seeds) != 1 || res.Seeds[0].ID != id {
		t.Fatalf("resolve = %+v, %v; want the handle kept as the one seed", res, err)
	}
}

type erroringHydration struct{ *fusiontest.MemGraph }

func (erroringHydration) Entities(_ context.Context, ids []string) (fusion.Hydration, error) {
	out := fusion.Hydration{}
	for _, id := range ids {
		out.Unhydrated = append(out.Unhydrated, fusion.Unhydrated{Handle: id, Reason: fusion.UnhydratedError})
	}
	return out, nil
}

// TestHandleSeedRepository: under a request repository a handle in that
// repository answers its one entity, and a handle in another repository is a
// miss, on both lenses, through the engines Start builds. Wrong behaviour it
// rules out: the handle read bypassing the repository because handleSeedClient
// wraps outside repositoryClient.
// spec: fusion-gateway / A full handle resolves as one exact seed
// spec: fusion-gateway / A fusion request can name one repository
func TestHandleSeedRepository(t *testing.T) {
	cases := []struct {
		lens, verb, id string
		props          map[string]any
	}{
		{"code", "context", repoOrg + "." + repoPlatform + "." + repoA + ".golang.function.Start",
			map[string]any{ast.DcTitle: "Start", ast.CodeType: "function", ast.CodePath: "svc.go"}},
		{"code", "search", repoOrg + "." + repoPlatform + "." + repoA + ".golang.function.Start",
			map[string]any{ast.DcTitle: "Start", ast.CodeType: "function", ast.CodePath: "svc.go"}},
		{"docs", "context", repoOrg + "." + repoPlatform + "." + repoA + ".web.passage.readme-1",
			map[string]any{srcvocab.DocType: "passage", srcvocab.DcTitle: "Readme", srcvocab.DocFilePath: "README.md"}},
	}
	for _, tc := range cases {
		g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
		g.AddEntity(tc.id, tc.props)
		c := newRepositoryComponent(t, tc.lens, g)

		in := decodeResp(t, mustServe(t, c, tc.verb, []byte(`{"query":"`+tc.id+`","repository":"`+repoA+`"}`)))
		if got := nodeHandles(in); len(got) != 1 || got[0] != tc.id {
			t.Errorf("%s %s in %s: handles = %v, want exactly [%s]", tc.lens, tc.verb, repoA, got, tc.id)
		}
		out := decodeResp(t, mustServe(t, c, tc.verb, []byte(`{"query":"`+tc.id+`","repository":"`+repoB+`"}`)))
		if len(out.Nodes) != 0 || len(out.Misses) != 1 {
			t.Errorf("%s %s in %s: handles = %v, misses = %+v; want a miss", tc.lens, tc.verb, repoB, nodeHandles(out), out.Misses)
		}
	}
}

// TestHandleSeedConfig: a full config handle on the docs routes is answered by
// exact resolution, never by the nl search the reviewer reproduced (round 1 on
// PR #553): there, with a lexical candidate in another repository, repo A gave
// a miss and repo B returned B's unrelated passage. Present, absent and
// other-repository handles are checked through the engines Start builds, and
// the underlying resolver must never be asked for the handle.
// spec: fusion-gateway / A full handle resolves as one exact seed
// spec: fusion-gateway / A fusion request can name one repository
func TestHandleSeedConfig(t *testing.T) {
	cfg := repoOrg + "." + repoPlatform + "." + repoA + ".config.dependency.yaml-v3"
	absent := repoOrg + "." + repoPlatform + "." + repoA + ".config.dependency.yaml-v4"
	decoy := repoOrg + "." + repoPlatform + "." + repoB + ".web.passage.readme-1"
	g := &limitedGraph{MemGraph: fusiontest.NewMemGraph()}
	g.AddEntity(cfg, map[string]any{srcvocab.DcTitle: "gopkg.in/yaml.v3"})
	g.AddEntity(decoy, map[string]any{srcvocab.DocType: "passage", srcvocab.DcTitle: "Readme", srcvocab.DocFilePath: "README.md"})
	// What an nl search would hand back for either handle: B's passage.
	g.SetResolve(cfg, decoy)
	g.SetResolve(absent, decoy)
	c := newRepositoryComponent(t, "docs", g)

	ask := func(query, repository string) fusion.Response {
		body := `{"query":"` + query + `"`
		if repository != "" {
			body += `,"repository":"` + repository + `"`
		}
		return decodeResp(t, mustServe(t, c, "context", []byte(body+`}`)))
	}
	for _, repo := range []string{"", repoA} {
		resp := ask(cfg, repo)
		if got := nodeHandles(resp); len(got) != 1 || got[0] != cfg || resp.Provenance != fusion.ProvenanceDeterministic {
			t.Errorf("config handle, repository %q: handles = %v, provenance %q; want exactly [%s], deterministic", repo, got, resp.Provenance, cfg)
		}
	}
	for _, tc := range []struct{ query, repo string }{{cfg, repoB}, {absent, ""}, {absent, repoA}} {
		resp := ask(tc.query, tc.repo)
		if len(resp.Nodes) != 0 || len(resp.Misses) != 1 {
			t.Errorf("%s, repository %q: handles = %v, misses = %+v; want a miss and no node", tc.query, tc.repo, nodeHandles(resp), resp.Misses)
		}
	}
	// The decorator answers a handle in every mode, so a lens that sent one to
	// nl search would still get the exact entity.
	res, err := handleSeedClient{g, docs.IsHandle}.Resolve(t.Context(), fusion.ResolveQuery{Query: cfg, Mode: fusion.ResolveModeNL})
	if err != nil || len(res.Seeds) != 1 || res.Seeds[0].ID != cfg || res.Provenance != fusion.ProvenanceDeterministic {
		t.Errorf("nl-mode handle resolve = %+v, %v; want exactly [%s], deterministic", res, err, cfg)
	}
	for _, q := range g.resolves {
		if q.Query == cfg || q.Query == absent {
			t.Errorf("the resolver was asked for handle %s in mode %v; want exact resolution only", q.Query, q.Mode)
		}
	}
}
