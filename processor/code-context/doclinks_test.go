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

	semgraph "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/fusiontest"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// Fixtures for doc-code-links: an ADR passage in the docs system linked to a
// method, a folder and a file in the code system.
const (
	linkCodeSys  = "github-com-acme-engine"
	linkDocSys   = "github-com-acme-engine-docs"
	linkPassage  = depPrefix + linkDocSys + ".web.chunk.docs_2fadr_2f0001_2emd_230001"
	linkSubReq   = depPrefix + linkCodeSys + ".golang.method.natsclient-client-go-Client-SubscribeForRequests"
	linkFolder   = depPrefix + linkCodeSys + ".code.folder.natsclient"
	linkFile     = depPrefix + linkCodeSys + ".golang.file.natsclient-client-go"
	linkCaller   = depPrefix + linkCodeSys + ".golang.function.serve"
	linkSection  = "Decision"
	linkTitle    = "ADR 0001 § Decision"
	linkDocPath  = "docs/adr/0001.md"
	linkCodePath = "natsclient/client.go"
)

// newLinkComponent builds a running gateway over g the way Start does, the
// engines from buildEngines, so the link visibility filter is in place.
func newLinkComponent(t *testing.T, lensKind string, g fusion.RetrievalClient) *Component {
	t.Helper()
	c := &Component{
		name: lensKind + "-context", lensKind: lensKind, subjectRoot: lensKind + ".v1.",
		org: "acme", platform: "semsource-1a2b3c", sourceSystems: []string{linkCodeSys, linkDocSys},
		graph: g, logger: slog.Default(), running: true, startTime: time.Now(),
	}
	if err := c.buildEngines(fusion.NewBodyResolver(fusion.MapStoreResolver{}), slog.Default()); err != nil {
		t.Fatal(err)
	}
	return c
}

// addPassage registers a passage recording mentions, spelled as the doc
// source spells them.
func addPassage(g *fusiontest.MemGraph, id, marker string, mentions ...string) {
	props := map[string]any{
		source.DcTitle: linkTitle, source.DocType: "passage", source.DocFilePath: linkDocPath, source.DocSection: linkSection,
	}
	if marker != "" {
		props[source.EntityLifecycleStale] = marker
	}
	g.AddEntity(id, props)
	for _, m := range mentions {
		g.AddTriple(message.Triple{Subject: id, Predicate: source.DocMention, Object: m})
	}
}

func addCode(g *fusiontest.MemGraph, id, kind, title, path, pkg string, line int, marker string) {
	props := map[string]any{
		ast.DcTitle: title, ast.CodeType: kind, ast.CodePath: path, ast.CodeStartLine: line, ast.CodeEndLine: line + 20,
		ast.CodeLanguage: "golang",
	}
	if pkg != "" {
		props[ast.CodePackage] = pkg
	}
	if marker != "" {
		props[source.EntityLifecycleStale] = marker
	}
	g.AddEntity(id, props)
}

// linkWorld is the ADR passage linked to SubscribeForRequests, its folder and
// its file, with serve calling SubscribeForRequests. passageMarker and
// symbolMarker stale either end.
func linkWorld(passageMarker, symbolMarker string, linked bool) *fusiontest.MemGraph {
	g := fusiontest.NewMemGraph()
	addPassage(g, linkPassage, passageMarker, "id//SubscribeForRequests", "./natsclient", linkCodePath)
	addCode(g, linkSubReq, "method", "SubscribeForRequests", linkCodePath, "natsclient", 40, symbolMarker)
	g.AddEntity(linkFolder, map[string]any{ast.DcTitle: "natsclient", ast.CodeType: "folder", ast.CodePath: "natsclient"})
	addCode(g, linkFile, "file", "client.go", linkCodePath, "natsclient", 1, "")
	addCode(g, linkCaller, "function", "serve", "cmd/serve.go", "main", 7, "")
	g.AddEdge(linkCaller, ast.CodeCalls, linkSubReq)
	g.AddEdge(linkSubReq, ast.CodeBelongsTo, linkFile)
	if linked {
		for _, target := range []string{linkSubReq, linkFolder, linkFile} {
			g.AddEdge(linkPassage, source.DocLinkMentions, target)
		}
	}
	for _, id := range []string{linkPassage, linkSubReq, linkFolder, linkFile} {
		g.SetResolve(id, id)
	}
	g.SetResolve("SubscribeForRequests", linkSubReq)
	g.SetResolve("natsclient", linkFolder)
	g.SetResolve("client.go", linkFile)
	return g
}

// relationsOf serves one query and returns its only node's relations.
func relationsOf(t *testing.T, c *Component, verb, query string) (map[string][]fusion.Ref, bool) {
	t.Helper()
	resp := decodeResp(t, mustServe(t, c, verb, mustJSON(fusion.Request{Query: query})))
	if len(resp.Nodes) != 1 {
		t.Fatalf("%s %s: nodes = %v (misses %+v), want one", verb, query, nodeHandles(resp), resp.Misses)
	}
	return resp.Nodes[0].Relations, resp.Nodes[0].RelationsTruncated
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestDocLinksShownBothWays(t *testing.T) {
	g := linkWorld("", "", true)
	passageRef := fusion.Ref{Name: linkTitle, Path: linkDocPath, Fragment: "decision"}

	// A code seed shows the passage as the docs lens would: path and section.
	// The folder is asked for by name: a folder handle (domain "code") is not
	// a code_context handle.
	codeCtx := newLinkComponent(t, "code", g)
	for _, seed := range []string{linkSubReq, "natsclient", linkFile} {
		rels, _ := relationsOf(t, codeCtx, "context", seed)
		if got := rels["mentioned_in"]; !slices.Equal(got, []fusion.Ref{passageRef}) {
			t.Errorf("code_context %s mentioned_in = %+v, want [%+v]", seed, got, passageRef)
		}
	}

	// A passage seed shows each target as the code lens would: path and line.
	rels, _ := relationsOf(t, newLinkComponent(t, "docs", g), "context", linkPassage)
	want := []fusion.Ref{
		{Name: "natsclient", Path: "natsclient"},
		{Name: "client.go", Path: linkCodePath, Line: 1},
		{Name: "SubscribeForRequests", Path: linkCodePath, Line: 40},
	}
	if got := rels["mentions"]; !slices.Equal(got, want) {
		t.Errorf("doc_context mentions = %+v, want %+v", got, want)
	}
	if got := rels["parent_document"]; got != nil {
		t.Errorf("parent_document = %+v, want none (no parent in the fixture)", got)
	}
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestDocLinksLeaveImpactUnchanged(t *testing.T) {
	// The same symbol with and without the passage's link: impact and its
	// dependents are the caller alone either way.
	for _, linked := range []bool{false, true} {
		c := newLinkComponent(t, "code", linkWorld("", "", linked))
		raw := mustServe(t, c, "impact", []byte(`{"query":"`+linkSubReq+`","dependents":{}}`))
		var got struct {
			fusion.Response
			Dependents map[string]dependents `json:"dependents"`
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		var handles []string
		for _, e := range got.Dependents[linkSubReq].Entries {
			handles = append(handles, e.Handle)
		}
		if !slices.Equal(handles, []string{linkCaller}) || got.Impact == nil || got.Impact.Nodes != 1 {
			t.Errorf("linked=%v: dependents %v impact %+v, want [%s] and one impact node", linked, handles, got.Impact, linkCaller)
		}
		// The impact verb's relations name the passage, as no dependent role.
		if n := len(got.Nodes[0].Relations["mentioned_in"]); n != map[bool]int{false: 0, true: 1}[linked] {
			t.Errorf("linked=%v: impact relations mentioned_in = %d refs", linked, n)
		}
	}
}

// spec: doc-code-links / A link goes away with its passage or its target
func TestDocLinksHiddenWhileEitherEndIsStale(t *testing.T) {
	for _, tt := range []struct{ name, passage, symbol string }{
		{"removed function", "", graph.LifecycleReasonSymbolRemoved},
		{"deleted file's function", "", graph.LifecycleReasonPathMissing},
		{"removed passage", graph.LifecycleReasonPassageRemoved, ""},
	} {
		g := linkWorld(tt.passage, tt.symbol, true)
		rels, truncated := relationsOf(t, newLinkComponent(t, "code", g), "context", linkSubReq)
		if got := rels["mentioned_in"]; got != nil || truncated {
			t.Errorf("%s: code_context mentioned_in = %+v truncated %v, want none, not truncated", tt.name, got, truncated)
		}
		rels, _ = relationsOf(t, newLinkComponent(t, "docs", g), "context", linkPassage)
		var names []string
		for _, r := range rels["mentions"] {
			names = append(names, r.Name)
		}
		want := []string{"natsclient", "client.go"}
		if tt.passage != "" {
			want = nil // a stale passage shows no link at all
		}
		if !slices.Equal(names, want) {
			t.Errorf("%s: doc_context mentions = %v, want %v", tt.name, names, want)
		}
	}
}

// spec: doc-code-links / A link goes away with its passage or its target
func TestDocLinksUnreadableEndIsLeftOutAndSaysSo(t *testing.T) {
	// An end that cannot be read cannot be judged live: the link is not
	// shown, and the relations say a ref was left out.
	g := &limitedGraph{MemGraph: linkWorld("", "", true), unreadable: map[string]bool{linkSubReq: true}}
	rels, truncated := relationsOf(t, newLinkComponent(t, "docs", g), "context", linkPassage)
	if got := rels["mentions"]; got != nil || !truncated {
		t.Errorf("mentions = %+v truncated %v, want none and truncated", got, truncated)
	}
}

// unlinkedWorld is a passage mentioning a.Start, b.Start, a bare id//Start
// and a retained bare Start; only a.Start is unique (two Start live in package
// b), and only it is linked.
func unlinkedWorld() *fusiontest.MemGraph {
	g := fusiontest.NewMemGraph()
	aStart := depPrefix + linkCodeSys + ".golang.function.a-start-go-Start"
	b1 := depPrefix + linkCodeSys + ".golang.function.b-x-go-Start"
	b2 := depPrefix + linkCodeSys + ".golang.function.b-y-go-Start"
	addPassage(g, linkPassage, "", "id//a.Start", "id//b.Start", "id//Start", "Start")
	addCode(g, aStart, "function", "Start", "a/start.go", "a", 3, "")
	addCode(g, b1, "function", "Start", "b/x.go", "b", 3, "")
	addCode(g, b2, "function", "Start", "b/y.go", "b", 3, "")
	g.AddEdge(linkPassage, source.DocLinkMentions, aStart)
	g.SetResolve(linkPassage, linkPassage)
	g.SetResolve("Start", aStart, b1, b2)
	return g
}

func unlinkedOf(t *testing.T, c *Component, query string) (*unlinkedMentions, fusion.Response) {
	t.Helper()
	raw := mustServe(t, c, "context", mustJSON(fusion.Request{Query: query}))
	var got struct {
		fusion.Response
		Unlinked map[string]*unlinkedMentions `json:"unlinked_mentions"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	return got.Unlinked[linkPassage], got.Response
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestUnlinkedMentionsJudgedOneByOne(t *testing.T) {
	u, resp := unlinkedOf(t, newLinkComponent(t, "docs", unlinkedWorld()), linkPassage)
	if u == nil || !u.Complete || !slices.Equal(u.Mentions, []string{"b.Start", "Start"}) {
		t.Fatalf("unlinked = %+v, want b.Start and Start (id// and retained, shown once), complete", u)
	}
	if got := resp.Nodes[0].Relations["mentions"]; len(got) != 1 || got[0].Path != "a/start.go" {
		t.Errorf("mentions = %+v, want only a.Start's target", got)
	}
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestUnlinkedMentionsWithoutAVisibleLink(t *testing.T) {
	// a.Start resolves uniquely, but the passage holds no link to it yet (the
	// pass has not run), or its target was just removed: either way it is
	// unlinked.
	noEdge := fusiontest.NewMemGraph()
	addPassage(noEdge, linkPassage, "", "id//a.Start")
	addCode(noEdge, depPrefix+linkCodeSys+".golang.function.a-start-go-Start", "function", "Start", "a/start.go", "a", 3, "")
	noEdge.SetResolve(linkPassage, linkPassage)
	noEdge.SetResolve("Start", depPrefix+linkCodeSys+".golang.function.a-start-go-Start")

	removed := fusiontest.NewMemGraph()
	aStart := depPrefix + linkCodeSys + ".golang.function.a-start-go-Start"
	addPassage(removed, linkPassage, "", "id//a.Start")
	addCode(removed, aStart, "function", "Start", "a/start.go", "a", 3, graph.LifecycleReasonSymbolRemoved)
	removed.AddEdge(linkPassage, source.DocLinkMentions, aStart)
	removed.SetResolve(linkPassage, linkPassage)
	removed.SetResolve("Start", aStart)

	for name, world := range map[string]*fusiontest.MemGraph{"no link yet": noEdge, "removed target": removed} {
		u, _ := unlinkedOf(t, newLinkComponent(t, "docs", world), linkPassage)
		if u == nil || !u.Complete || !slices.Equal(u.Mentions, []string{"a.Start"}) {
			t.Errorf("%s: unlinked = %+v, want [a.Start], complete", name, u)
		}
	}
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestUnlinkedMentionsReadBeforeTheRelationCap(t *testing.T) {
	// Fourteen linked mentions: the relations list stops at the engine's cap,
	// but none of the fourteen is reported unlinked.
	g := fusiontest.NewMemGraph()
	var mentions []string
	for i := range 14 {
		name := fmt.Sprintf("Fn%02d", i)
		id := depPrefix + linkCodeSys + ".golang.function.f-go-" + name
		addCode(g, id, "function", name, "f.go", "f", i+1, "")
		g.AddEdge(linkPassage, source.DocLinkMentions, id)
		g.SetResolve(name, id)
		mentions = append(mentions, "id//"+name)
	}
	addPassage(g, linkPassage, "", mentions...)
	g.SetResolve(linkPassage, linkPassage)
	u, resp := unlinkedOf(t, newLinkComponent(t, "docs", g), linkPassage)
	if n := resp.Nodes[0]; len(n.Relations["mentions"]) >= 14 || !n.RelationsTruncated {
		t.Fatalf("mentions shown = %d truncated %v; the fixture must pass the cap", len(n.Relations["mentions"]), n.RelationsTruncated)
	}
	if u == nil || !u.Complete || len(u.Mentions) != 0 {
		t.Errorf("unlinked = %+v, want none, complete", u)
	}
}

// failingResolveGraph refuses a name lookup.
type failingResolveGraph struct {
	*fusiontest.MemGraph
	refuse string
}

func (g failingResolveGraph) Resolve(ctx context.Context, q fusion.ResolveQuery) (fusion.Resolution, error) {
	if q.Query == g.refuse {
		return fusion.Resolution{}, errors.New("index refused")
	}
	return g.MemGraph.Resolve(ctx, q)
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestUnlinkedMentionsIncompleteLookup(t *testing.T) {
	// A refused lookup, a lookup reporting damaged entities and an unreadable
	// candidate each leave their mention neither linked nor unlinked, and the
	// list says it is incomplete; the other mentions are still judged.
	g := unlinkedWorld()
	other := depPrefix + linkCodeSys + ".golang.function.c-go-Other"
	addCode(g, other, "function", "Other", "c.go", "c", 1, "")
	g.AddTriple(message.Triple{Subject: linkPassage, Predicate: source.DocMention, Object: "id//Other"})
	g.SetResolve("Other", other)

	cases := map[string]fusion.RetrievalClient{
		"refused":     failingResolveGraph{MemGraph: g, refuse: "Start"},
		"unreadable":  &limitedGraph{MemGraph: g, unreadable: map[string]bool{depPrefix + linkCodeSys + ".golang.function.b-y-go-Start": true}},
		"bad lookups": damagedResolveGraph{MemGraph: g, damaged: "Start"},
	}
	for name, client := range cases {
		u, _ := unlinkedOf(t, newLinkComponent(t, "docs", client), linkPassage)
		// Only the retained bare Start (which names nothing) and Other are
		// judged; every id// Start mention needs the failed lookup or read.
		if u == nil || u.Complete || !slices.Equal(u.Mentions, []string{"Start", "Other"}) {
			t.Errorf("%s: unlinked = %+v, want [Start Other] and incomplete", name, u)
		}
	}
}

// damagedResolveGraph answers a name lookup that left damaged entities out.
type damagedResolveGraph struct {
	*fusiontest.MemGraph
	damaged string
}

func (g damagedResolveGraph) Resolve(ctx context.Context, q fusion.ResolveQuery) (fusion.Resolution, error) {
	res, err := g.MemGraph.Resolve(ctx, q)
	if q.Query == g.damaged {
		res.DamagedEntities = 1
	}
	return res, err
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestUnlinkedMentionsOnlyInDocAnswersWithRelations(t *testing.T) {
	g := unlinkedWorld()
	if u, _ := unlinkedOf(t, newLinkComponent(t, "code", g), linkPassage); u != nil {
		t.Errorf("code_context carries unlinked mentions: %+v", u)
	}
	raw := mustServe(t, newLinkComponent(t, "docs", g), "file", mustJSON(fusion.Request{Query: linkPassage}))
	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["unlinked_mentions"]; ok {
		t.Errorf("a body-only doc answer carries unlinked_mentions: %s", got["unlinked_mentions"])
	}
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestUnlinkedMentionsOfAnUnreadablePassage(t *testing.T) {
	// The engine answered from the passage, but its re-read for the check
	// fails: the passage is listed as not judged, never left out.
	g := &passageRereadFault{MemGraph: unlinkedWorld()}
	u, _ := unlinkedOf(t, newLinkComponent(t, "docs", g), linkPassage)
	if u == nil || u.Complete || len(u.Mentions) != 0 {
		t.Errorf("unlinked = %+v, want an empty, incomplete list", u)
	}
}

// passageRereadFault serves the engine's reads and refuses every batch read
// of the passage after the engine's last relations read (incoming), which is
// the unlinked-mentions check re-reading it.
type passageRereadFault struct {
	*fusiontest.MemGraph
	armed bool
}

func (g *passageRereadFault) Neighbors(ctx context.Context, id string, preds []string, dir fusion.Direction) (fusion.Neighbors, error) {
	if dir == fusion.Incoming {
		g.armed = true
	}
	return g.MemGraph.Neighbors(ctx, id, preds, dir)
}

func (g *passageRereadFault) Entities(ctx context.Context, ids []string) (fusion.Hydration, error) {
	if g.armed && slices.Contains(ids, linkPassage) {
		return fusion.Hydration{}, errors.New("batch read failed")
	}
	return g.MemGraph.Entities(ctx, ids)
}

// spec: doc-code-links / A link goes away with its passage or its target
func TestUnlinkedMentionsOfAStalePassage(t *testing.T) {
	// A stale passage shows no link, so each mention that resolves is listed.
	g := fusiontest.NewMemGraph()
	aStart := depPrefix + linkCodeSys + ".golang.function.a-start-go-Start"
	addPassage(g, linkPassage, graph.LifecycleReasonPassageRemoved, "id//a.Start")
	addCode(g, aStart, "function", "Start", "a/start.go", "a", 3, "")
	g.AddEdge(linkPassage, source.DocLinkMentions, aStart)
	g.SetResolve(linkPassage, linkPassage)
	g.SetResolve("Start", aStart)
	u, resp := unlinkedOf(t, newLinkComponent(t, "docs", g), linkPassage)
	if got := resp.Nodes[0].Relations["mentions"]; got != nil {
		t.Errorf("mentions = %+v, want none", got)
	}
	if u == nil || !u.Complete || !slices.Equal(u.Mentions, []string{"a.Start"}) {
		t.Errorf("unlinked = %+v, want [a.Start], complete", u)
	}
}

// notReadyEnds refuses entity reads of a link end as index_not_ready.
type notReadyEnds struct {
	*fusiontest.MemGraph
}

func (g notReadyEnds) Entities(ctx context.Context, ids []string) (fusion.Hydration, error) {
	if slices.Contains(ids, linkSubReq) && slices.Contains(ids, linkPassage) {
		return fusion.Hydration{}, errs.ClassifiedCode(errs.ErrorTransient, semgraph.ErrorCodeIndexNotReady, errors.New("not ready"))
	}
	return g.MemGraph.Entities(ctx, ids)
}

// spec: doc-code-links / A link goes away with its passage or its target
func TestDocLinksDeferWhileTheIndexIsNotReady(t *testing.T) {
	// The link ends cannot be judged before the index is ready: the answer is
	// deferred, as for any relations read, never shown without the check.
	resp := decodeResp(t, mustServe(t, newLinkComponent(t, "code", notReadyEnds{linkWorld("", "", true)}), "context",
		mustJSON(fusion.Request{Query: linkSubReq})))
	if !resp.Deferred || resp.DeferReason != semgraph.ErrorCodeIndexNotReady || len(resp.Nodes) != 0 {
		t.Errorf("deferred %v reason %q nodes %v, want an index_not_ready deferral", resp.Deferred, resp.DeferReason, nodeHandles(resp))
	}
}
