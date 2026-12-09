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
	linkDoc      = depPrefix + linkDocSys + ".web.doc.docs_2fadr_2f0001_2emd"
	linkSubReq   = depPrefix + linkCodeSys + ".golang.method.natsclient-client-go-Client-SubscribeForRequests"
	linkFolder   = depPrefix + linkCodeSys + ".code.folder.natsclient"
	linkFile     = depPrefix + linkCodeSys + ".golang.file.natsclient-client-go"
	linkCaller   = depPrefix + linkCodeSys + ".golang.function.serve"
	linkSection  = "Decision"
	linkTitle    = "ADR 0001 § Decision"
	linkDocPath  = "docs/adr/0001.md"
	linkCodePath = "natsclient/client.go"
	// linkHead is the ENTITY_STATES head the tests report.
	linkHead = 100
)

// fakeIndex answers graph.query.byName as graph-index does, from names, at
// the revision indexed. A name in raw answers with that body instead, one in
// unreadable reports skipped rows, one in refused is refused. With block set,
// a request signals entered and is held until its context ends.
type fakeIndex struct {
	mu         sync.Mutex
	names      map[string][]string
	indexed    uint64
	raw        map[string]string
	unreadable map[string]int
	refused    map[string]bool
	block      bool
	entered    chan struct{}
}

func newFakeIndex(names map[string][]string) *fakeIndex {
	return &fakeIndex{names: names, indexed: linkHead, raw: map[string]string{}, unreadable: map[string]int{},
		refused: map[string]bool{}, entered: make(chan struct{}, 1)}
}

func (f *fakeIndex) RequestClassified(ctx context.Context, subject string, data []byte, _ time.Duration) ([]byte, error) {
	if subject != "graph.query.byName" {
		return nil, fmt.Errorf("unexpected subject %s", subject)
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	f.mu.Lock()
	block, raw, refused := f.block, f.raw[req.Name], f.refused[req.Name]
	ids, indexed, unreadable := f.names[req.Name], f.indexed, f.unreadable[req.Name]
	f.mu.Unlock()
	if block {
		select {
		case f.entered <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if refused {
		return nil, errs.ClassifiedCode(errs.ErrorTransient, semgraph.ErrorCodeIndexNotReady, errors.New("index refused"))
	}
	if raw != "" {
		return []byte(raw), nil
	}
	matches := []semgraph.NameMatch{}
	for _, id := range ids {
		matches = append(matches, semgraph.NameMatch{EntityID: id, MatchedName: req.Name, ExactCase: true})
	}
	return json.Marshal(semgraph.QueryResponse[semgraph.NameData]{
		Data:            semgraph.NameData{Matches: matches, UnreadableRecords: unreadable},
		IndexedRevision: indexed, Producer: "graph-index",
	})
}

// newLinkComponent builds a running gateway over g the way Start does, the
// engines from buildEngines, so the link visibility filter is in place; idx
// answers the unlinked-mentions lookups (an empty index when nil).
func newLinkComponent(t *testing.T, lensKind string, g fusion.RetrievalClient, idx *fakeIndex) *Component {
	t.Helper()
	if idx == nil {
		idx = newFakeIndex(nil)
	}
	c := &Component{
		name: lensKind + "-context", lensKind: lensKind, subjectRoot: lensKind + ".v1.",
		org: "acme", platform: "semsource-1a2b3c", sourceSystems: []string{linkCodeSys, linkDocSys},
		graph: g, logger: slog.Default(), running: true, startTime: time.Now(),
		index: idx, entityHead: func(context.Context) (uint64, error) { return linkHead, nil },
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

// link records a passage's link as the lifecycle pass writes it: a triple on
// the passage, which the edge index then serves.
func link(g *fusiontest.MemGraph, passage, target string) {
	g.AddTriple(message.Triple{Subject: passage, Predicate: source.DocLinkMentions, Object: target, Datatype: message.EntityReferenceDatatype})
	g.AddEdge(passage, source.DocLinkMentions, target)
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

// linkWorld is the ADR passage, under its document, linked to
// SubscribeForRequests, its folder and its file, with serve calling
// SubscribeForRequests. passageMarker and symbolMarker stale either end.
func linkWorld(passageMarker, symbolMarker string, linked bool) *fusiontest.MemGraph {
	g := fusiontest.NewMemGraph()
	addPassage(g, linkPassage, passageMarker, "id//SubscribeForRequests", "./natsclient", linkCodePath)
	g.AddEntity(linkDoc, map[string]any{source.DcTitle: "ADR 0001", source.DocType: "document", source.DocFilePath: linkDocPath})
	g.AddEdge(linkPassage, source.CodeBelongs, linkDoc)
	addCode(g, linkSubReq, "method", "SubscribeForRequests", linkCodePath, "natsclient", 40, symbolMarker)
	g.AddEntity(linkFolder, map[string]any{ast.DcTitle: "natsclient", ast.CodeType: "folder", ast.CodePath: "natsclient"})
	addCode(g, linkFile, "file", "client.go", linkCodePath, "natsclient", 1, "")
	addCode(g, linkCaller, "function", "serve", "cmd/serve.go", "main", 7, "")
	g.AddEdge(linkCaller, ast.CodeCalls, linkSubReq)
	g.AddEdge(linkSubReq, ast.CodeBelongsTo, linkFile)
	if linked {
		for _, target := range []string{linkSubReq, linkFolder, linkFile} {
			link(g, linkPassage, target)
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

var (
	passageRef = fusion.Ref{Name: linkTitle, Path: linkDocPath, Fragment: "decision"}
	callerRef  = fusion.Ref{Name: "serve", Path: "cmd/serve.go", Line: 7}
	parentRef  = fusion.Ref{Name: "ADR 0001", Path: linkDocPath}
	folderRef  = fusion.Ref{Name: "natsclient", Path: "natsclient"}
	fileRef    = fusion.Ref{Name: "client.go", Path: linkCodePath, Line: 1}
	subReqRef  = fusion.Ref{Name: "SubscribeForRequests", Path: linkCodePath, Line: 40}
)

// spec: doc-code-links / Doc and code answers show links both ways
func TestDocLinksShownBothWays(t *testing.T) {
	g := linkWorld("", "", true)

	// A code seed shows the passage as the docs lens would: path and section.
	// The folder is asked for by name: a folder handle (domain "code") is not
	// a code_context handle.
	codeCtx := newLinkComponent(t, "code", g, nil)
	for _, seed := range []string{linkSubReq, "natsclient", linkFile} {
		rels, _ := relationsOf(t, codeCtx, "context", seed)
		if got := rels["mentioned_in"]; !slices.Equal(got, []fusion.Ref{passageRef}) {
			t.Errorf("code_context %s mentioned_in = %+v, want [%+v]", seed, got, passageRef)
		}
	}

	// A passage seed shows each target as the code lens would: path and line.
	rels, _ := relationsOf(t, newLinkComponent(t, "docs", g, nil), "context", linkPassage)
	if got, want := rels["mentions"], []fusion.Ref{folderRef, fileRef, subReqRef}; !slices.Equal(got, want) {
		t.Errorf("doc_context mentions = %+v, want %+v", got, want)
	}
	if got := rels["parent_document"]; !slices.Equal(got, []fusion.Ref{parentRef}) {
		t.Errorf("parent_document = %+v, want [%+v]", got, parentRef)
	}
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestDocLinksLeaveImpactUnchanged(t *testing.T) {
	// The same symbol with and without the passage's link: impact and its
	// dependents are the caller alone either way.
	for _, linked := range []bool{false, true} {
		c := newLinkComponent(t, "code", linkWorld("", "", linked), nil)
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
		rels, truncated := relationsOf(t, newLinkComponent(t, "code", g, nil), "context", linkSubReq)
		if got := rels["mentioned_in"]; got != nil || truncated {
			t.Errorf("%s: code_context mentioned_in = %+v truncated %v, want none, not truncated", tt.name, got, truncated)
		}
		rels, _ = relationsOf(t, newLinkComponent(t, "docs", g, nil), "context", linkPassage)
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
func TestDocLinksUnreadableEndKeepsTheOtherRelations(t *testing.T) {
	// An end that cannot be read cannot be judged live: that link is left
	// out and the node says so, while every readable relation in the same
	// direction stays: the caller beside an unreadable passage, the parent
	// and the other targets beside an unreadable method.
	code := &limitedGraph{MemGraph: linkWorld("", "", true), unreadable: map[string]bool{linkPassage: true}}
	rels, truncated := relationsOf(t, newLinkComponent(t, "code", code, nil), "context", linkSubReq)
	if !slices.Equal(rels["caller"], []fusion.Ref{callerRef}) || rels["mentioned_in"] != nil || !truncated {
		t.Errorf("code_context: caller %+v mentioned_in %+v truncated %v, want [%+v], none, truncated",
			rels["caller"], rels["mentioned_in"], truncated, callerRef)
	}

	docs := &limitedGraph{MemGraph: linkWorld("", "", true), unreadable: map[string]bool{linkSubReq: true}}
	rels, truncated = relationsOf(t, newLinkComponent(t, "docs", docs, nil), "context", linkPassage)
	if !slices.Equal(rels["parent_document"], []fusion.Ref{parentRef}) ||
		!slices.Equal(rels["mentions"], []fusion.Ref{folderRef, fileRef}) || !truncated {
		t.Errorf("doc_context: parent %+v mentions %+v truncated %v, want [%+v], [%+v %+v], truncated",
			rels["parent_document"], rels["mentions"], truncated, parentRef, folderRef, fileRef)
	}
}

// failedLinkBatch fails the batch read that judges the code seed's link
// ends, and serves every other read.
type failedLinkBatch struct {
	*fusiontest.MemGraph
}

func (g failedLinkBatch) Entities(ctx context.Context, ids []string) (fusion.Hydration, error) {
	if slices.Equal(ids, []string{linkSubReq, linkPassage}) {
		return fusion.Hydration{}, errors.New("batch read failed")
	}
	return g.MemGraph.Entities(ctx, ids)
}

// spec: doc-code-links / A link goes away with its passage or its target
func TestDocLinksFailedEndReadKeepsTheOtherRelations(t *testing.T) {
	// A batch read of the link ends that fails outright leaves the seed's
	// links unjudged and still keeps the caller.
	rels, truncated := relationsOf(t, newLinkComponent(t, "code", failedLinkBatch{linkWorld("", "", true)}, nil), "context", linkSubReq)
	if !slices.Equal(rels["caller"], []fusion.Ref{callerRef}) || rels["mentioned_in"] != nil || !truncated {
		t.Errorf("caller %+v mentioned_in %+v truncated %v, want [%+v], none, truncated", rels["caller"], rels["mentioned_in"], truncated, callerRef)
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
	resp := decodeResp(t, mustServe(t, newLinkComponent(t, "code", notReadyEnds{linkWorld("", "", true)}, nil), "context",
		mustJSON(fusion.Request{Query: linkSubReq})))
	if !resp.Deferred || resp.DeferReason != semgraph.ErrorCodeIndexNotReady || len(resp.Nodes) != 0 {
		t.Errorf("deferred %v reason %q nodes %v, want an index_not_ready deferral", resp.Deferred, resp.DeferReason, nodeHandles(resp))
	}
}

// The unlinked-mentions world: a passage mentioning a.Start, b.Start, a bare
// id//Start and a retained bare Start. Only a.Start is unique (two Start live
// in package b), and only it is linked.
const (
	aStart = depPrefix + linkCodeSys + ".golang.function.a-start-go-Start"
	bStart = depPrefix + linkCodeSys + ".golang.function.b-x-go-Start"
	bOther = depPrefix + linkCodeSys + ".golang.function.b-y-go-Start"
)

func unlinkedWorld() (*fusiontest.MemGraph, *fakeIndex) {
	g := fusiontest.NewMemGraph()
	addPassage(g, linkPassage, "", "id//a.Start", "id//b.Start", "id//Start", "Start")
	addCode(g, aStart, "function", "Start", "a/start.go", "a", 3, "")
	addCode(g, bStart, "function", "Start", "b/x.go", "b", 3, "")
	addCode(g, bOther, "function", "Start", "b/y.go", "b", 3, "")
	link(g, linkPassage, aStart)
	g.SetResolve(linkPassage, linkPassage)
	return g, newFakeIndex(map[string][]string{"Start": {aStart, bStart, bOther}})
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
	g, idx := unlinkedWorld()
	u, resp := unlinkedOf(t, newLinkComponent(t, "docs", g, idx), linkPassage)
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
	noLink := fusiontest.NewMemGraph()
	addPassage(noLink, linkPassage, "", "id//a.Start")
	addCode(noLink, aStart, "function", "Start", "a/start.go", "a", 3, "")
	noLink.SetResolve(linkPassage, linkPassage)

	removed := fusiontest.NewMemGraph()
	addPassage(removed, linkPassage, "", "id//a.Start")
	addCode(removed, aStart, "function", "Start", "a/start.go", "a", 3, graph.LifecycleReasonSymbolRemoved)
	link(removed, linkPassage, aStart)
	removed.SetResolve(linkPassage, linkPassage)

	for name, world := range map[string]*fusiontest.MemGraph{"no link yet": noLink, "removed target": removed} {
		u, _ := unlinkedOf(t, newLinkComponent(t, "docs", world, newFakeIndex(map[string][]string{"Start": {aStart}})), linkPassage)
		if u == nil || !u.Complete || !slices.Equal(u.Mentions, []string{"a.Start"}) {
			t.Errorf("%s: unlinked = %+v, want [a.Start], complete", name, u)
		}
	}
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestUnlinkedMentionsReadThePassagesOwnLinks(t *testing.T) {
	// The passage holds its link, but the edge index has not caught up: the
	// mention is linked all the same, since the passage's own links are the
	// set the check reads.
	g := fusiontest.NewMemGraph()
	addPassage(g, linkPassage, "", "id//a.Start")
	addCode(g, aStart, "function", "Start", "a/start.go", "a", 3, "")
	g.AddTriple(message.Triple{Subject: linkPassage, Predicate: source.DocLinkMentions, Object: aStart})
	g.SetResolve(linkPassage, linkPassage)
	u, resp := unlinkedOf(t, newLinkComponent(t, "docs", g, newFakeIndex(map[string][]string{"Start": {aStart}})), linkPassage)
	if resp.Nodes[0].Relations["mentions"] != nil {
		t.Fatalf("the fixture's edge index must lag: mentions = %+v", resp.Nodes[0].Relations["mentions"])
	}
	if u == nil || !u.Complete || len(u.Mentions) != 0 {
		t.Errorf("unlinked = %+v, want none, complete", u)
	}
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestUnlinkedMentionsReadBeforeTheRelationCap(t *testing.T) {
	// Fourteen linked mentions: the relations list stops at the engine's cap,
	// but none of the fourteen is reported unlinked.
	g := fusiontest.NewMemGraph()
	names := map[string][]string{}
	var mentions, ids []string
	for i := range 14 {
		name := fmt.Sprintf("Fn%02d", i)
		id := depPrefix + linkCodeSys + ".golang.function.f-go-" + name
		addCode(g, id, "function", name, "f.go", "f", i+1, "")
		names[name] = []string{id}
		mentions = append(mentions, "id//"+name)
		ids = append(ids, id)
	}
	addPassage(g, linkPassage, "", mentions...)
	for _, id := range ids {
		link(g, linkPassage, id)
	}
	g.SetResolve(linkPassage, linkPassage)
	u, resp := unlinkedOf(t, newLinkComponent(t, "docs", g, newFakeIndex(names)), linkPassage)
	if n := resp.Nodes[0]; len(n.Relations["mentions"]) >= 14 || !n.RelationsTruncated {
		t.Fatalf("mentions shown = %d truncated %v; the fixture must pass the cap", len(n.Relations["mentions"]), n.RelationsTruncated)
	}
	if u == nil || !u.Complete || len(u.Mentions) != 0 {
		t.Errorf("unlinked = %+v, want none, complete", u)
	}
}

// otherWorld is unlinkedWorld plus a mention of Other, which names one
// function no Start lookup touches.
func otherWorld() (*fusiontest.MemGraph, *fakeIndex) {
	g, idx := unlinkedWorld()
	other := depPrefix + linkCodeSys + ".golang.function.c-go-Other"
	addCode(g, other, "function", "Other", "c.go", "c", 1, "")
	g.AddTriple(message.Triple{Subject: linkPassage, Predicate: source.DocMention, Object: "id//Other"})
	idx.names["Other"] = []string{other}
	return g, idx
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestUnlinkedMentionsIncompleteLookup(t *testing.T) {
	// A Start lookup that is refused, missing rows, damaged, without its
	// result array or with a row naming no entity, and an unreadable
	// candidate, each leave every id// Start mention neither linked nor
	// unlinked, and the list says it is incomplete. The retained bare Start
	// (which names nothing) and Other are still judged. An index behind the
	// head leaves every lookup incomplete.
	cases := map[string]func(*fusiontest.MemGraph, *fakeIndex) fusion.RetrievalClient{
		"refused": func(_ *fusiontest.MemGraph, f *fakeIndex) fusion.RetrievalClient {
			f.refused["Start"] = true
			return nil
		},
		"lagging index": func(_ *fusiontest.MemGraph, f *fakeIndex) fusion.RetrievalClient {
			f.indexed = linkHead - 1
			return nil
		},
		"unreadable row": func(_ *fusiontest.MemGraph, f *fakeIndex) fusion.RetrievalClient {
			f.unreadable["Start"] = 1
			return nil
		},
		"damaged entities": func(_ *fusiontest.MemGraph, f *fakeIndex) fusion.RetrievalClient {
			f.raw["Start"] = `{"data":{"matches":[]},"indexed_revision":100,"damaged_entities":1,"producer":"graph-index"}`
			return nil
		},
		"absent array": func(_ *fusiontest.MemGraph, f *fakeIndex) fusion.RetrievalClient {
			f.raw["Start"] = `{"data":{},"indexed_revision":100,"producer":"graph-index"}`
			return nil
		},
		"null array": func(_ *fusiontest.MemGraph, f *fakeIndex) fusion.RetrievalClient {
			f.raw["Start"] = `{"data":{"matches":null},"indexed_revision":100,"producer":"graph-index"}`
			return nil
		},
		"row naming no entity": func(_ *fusiontest.MemGraph, f *fakeIndex) fusion.RetrievalClient {
			f.raw["Start"] = `{"data":{"matches":[{"entity_id":"","matched_name":"Start","exact_case":true}]},"indexed_revision":100,"producer":"graph-index"}`
			return nil
		},
		"unreadable candidate": func(g *fusiontest.MemGraph, _ *fakeIndex) fusion.RetrievalClient {
			return &limitedGraph{MemGraph: g, unreadable: map[string]bool{bOther: true}}
		},
	}
	for name, setup := range cases {
		g, idx := otherWorld()
		var client fusion.RetrievalClient = g
		if c := setup(g, idx); c != nil {
			client = c
		}
		want := []string{"Start", "Other"}
		if name == "lagging index" {
			want = []string{"Start"} // a lagging index lags for Other too
		}
		u, _ := unlinkedOf(t, newLinkComponent(t, "docs", client, idx), linkPassage)
		if u == nil || u.Complete || !slices.Equal(u.Mentions, want) {
			t.Errorf("%s: unlinked = %+v, want %v and incomplete", name, u, want)
		}
	}
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestUnlinkedMentionsAfterTheIndexCatchesUp(t *testing.T) {
	// A second Start in package a was just ingested beside the linked one,
	// and the index lags behind it: the check is incomplete instead of
	// calling a.Start linked. Once the index reaches the head, a.Start is
	// ambiguous and listed.
	g, idx := unlinkedWorld()
	aAgain := depPrefix + linkCodeSys + ".golang.function.a-again-go-Start"
	addCode(g, aAgain, "function", "Start", "a/again.go", "a", 3, "")
	idx.indexed = linkHead - 1
	c := newLinkComponent(t, "docs", g, idx)
	if u, _ := unlinkedOf(t, c, linkPassage); u == nil || u.Complete || !slices.Equal(u.Mentions, []string{"Start"}) {
		t.Fatalf("lagging: unlinked = %+v, want [Start] (the retained mention) and incomplete", u)
	}
	idx.mu.Lock()
	idx.indexed = linkHead
	idx.names["Start"] = []string{aStart, aAgain, bStart, bOther}
	idx.mu.Unlock()
	if u, _ := unlinkedOf(t, c, linkPassage); u == nil || !u.Complete || !slices.Equal(u.Mentions, []string{"a.Start", "b.Start", "Start"}) {
		t.Errorf("caught up: unlinked = %+v, want [a.Start b.Start Start], complete", u)
	}
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestUnlinkedMentionsOnlyInDocAnswersWithRelations(t *testing.T) {
	g, idx := unlinkedWorld()
	if u, _ := unlinkedOf(t, newLinkComponent(t, "code", g, idx), linkPassage); u != nil {
		t.Errorf("code_context carries unlinked mentions: %+v", u)
	}
	raw := mustServe(t, newLinkComponent(t, "docs", g, idx), "file", mustJSON(fusion.Request{Query: linkPassage}))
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
	g, idx := unlinkedWorld()
	u, _ := unlinkedOf(t, newLinkComponent(t, "docs", &passageRereadFault{MemGraph: g}, idx), linkPassage)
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
	addPassage(g, linkPassage, graph.LifecycleReasonPassageRemoved, "id//a.Start")
	addCode(g, aStart, "function", "Start", "a/start.go", "a", 3, "")
	link(g, linkPassage, aStart)
	g.SetResolve(linkPassage, linkPassage)
	u, resp := unlinkedOf(t, newLinkComponent(t, "docs", g, newFakeIndex(map[string][]string{"Start": {aStart}})), linkPassage)
	if got := resp.Nodes[0].Relations["mentions"]; got != nil {
		t.Errorf("mentions = %+v, want none", got)
	}
	if u == nil || !u.Complete || !slices.Equal(u.Mentions, []string{"a.Start"}) {
		t.Errorf("unlinked = %+v, want [a.Start], complete", u)
	}
}

// spec: fusion-gateway / Honest dependency and server classification
func TestUnlinkedMentionsCheckEndsWithTheRequest(t *testing.T) {
	// The fuse finishes, then the check's lookup outlives the request: the
	// expiry is the answer (504 upstream_timeout), never a 200 with a list
	// the check could not finish.
	g, idx := unlinkedWorld()
	idx.block = true
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/doc-context/context", strings.NewReader(`{"query":"`+linkPassage+`"}`)).WithContext(ctx)
	newLinkComponent(t, "docs", g, idx).handleHTTP(rec, req, "context")
	assertHTTPError(t, rec, http.StatusGatewayTimeout, "upstream_timeout", "transient", true)
}

// spec: fusion-gateway / Honest dependency and server classification
func TestUnlinkedMentionsCheckEndsWhenTheCallerLeaves(t *testing.T) {
	// A caller that goes away while the check waits on a lookup ends the
	// answer with its cancellation.
	g, idx := unlinkedWorld()
	idx.block = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-idx.entered
		cancel()
	}()
	_, err := newLinkComponent(t, "docs", g, idx).fuse(ctx, "context",
		request{gatewayRequest: gatewayRequest{Request: fusion.Request{Query: linkPassage}}})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

// blockedDependentReads holds the dependents hydration (one batch naming only
// the caller), which the engine's own reads never ask for, until its context
// ends.
type blockedDependentReads struct {
	*fusiontest.MemGraph
}

func (g blockedDependentReads) Entities(ctx context.Context, ids []string) (fusion.Hydration, error) {
	if slices.Equal(ids, []string{linkCaller}) {
		<-ctx.Done()
		return fusion.Hydration{}, ctx.Err()
	}
	return g.MemGraph.Entities(ctx, ids)
}

// spec: fusion-gateway / Honest dependency and server classification
func TestDependentsReadEndsWithTheRequest(t *testing.T) {
	// The dependents enrichment holds the same line: a request that expires
	// while its dependents are read is a 504, not a page marked incomplete.
	g := blockedDependentReads{MemGraph: linkWorld("", "", true)}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/code-context/impact",
		strings.NewReader(`{"query":"`+linkSubReq+`","want":["body","impact"],"dependents":{}}`)).WithContext(ctx)
	newLinkComponent(t, "code", g, nil).handleHTTP(rec, req, "impact")
	assertHTTPError(t, rec, http.StatusGatewayTimeout, "upstream_timeout", "transient", true)
}

// spec: doc-code-links / Doc and code answers show links both ways
func TestUnlinkedMentionsWithoutTheHead(t *testing.T) {
	// Without the ENTITY_STATES head no lookup can be fenced: every mention
	// that needs one is incomplete; the retained bare Start, which names
	// nothing, is still listed.
	g, idx := unlinkedWorld()
	c := newLinkComponent(t, "docs", g, idx)
	c.entityHead = func(context.Context) (uint64, error) { return 0, errors.New("stream info failed") }
	if u, _ := unlinkedOf(t, c, linkPassage); u == nil || u.Complete || !slices.Equal(u.Mentions, []string{"Start"}) {
		t.Errorf("unlinked = %+v, want [Start] and incomplete", u)
	}
}
