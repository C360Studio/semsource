//go:build integration

package codecontext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	semgraph "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/fusion"
	"github.com/c360studio/semengine/pkg/fusion/fusionnats"

	"github.com/c360studio/semsource/internal/natstest"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/lens/code"
	srcvocab "github.com/c360studio/semsource/source/vocabulary"
)

// TestIntegration_ImpactDependentsOverTheWire reads a seed's dependents through
// the real fusionnats client over real NATS: the incoming relationships read and
// one batch hydration, with graph-query's replies stubbed. A production caller
// whose edge is read after 2,001 test callers is first on the first page, and a
// relationships reply that reports damaged entities makes the page incomplete.
// spec: fusion-gateway / Dependents are listed production first, in pages, with no cutoff
// spec: fusion-gateway / An impact request can page its seeds' direct dependents
// spec: fusion-gateway / A dependents read that leaves a dependent out says so
func TestIntegration_ImpactDependentsOverTheWire(t *testing.T) {
	coverGoFunctions(t) // healthy against damaged needs a seed that could be complete
	ctx := context.Background()
	tc := natstest.New(t)
	now := time.Now().UTC()

	entities := map[string]semgraph.EntityState{}
	var edges []semgraph.RelationshipEdge
	add := func(name, path string, test bool) {
		id := depPrefix + "github-com-acme-engine.golang.function." + name
		triples := []message.Triple{
			{Subject: id, Predicate: ast.DcTitle, Object: name, Source: "go-parser", Timestamp: now},
			{Subject: id, Predicate: ast.CodeType, Object: "function", Source: "go-parser", Timestamp: now},
			{Subject: id, Predicate: ast.CodePath, Object: path, Source: "go-parser", Timestamp: now},
			{Subject: id, Predicate: ast.CodeStartLine, Object: 1, Source: "go-parser", Timestamp: now},
		}
		if test {
			triples = append(triples, message.Triple{Subject: id, Predicate: ast.CodeTest, Object: "true", Source: "go-parser", Timestamp: now})
		}
		entities[id] = semgraph.EntityState{ID: id, Triples: triples}
		edges = append(edges, semgraph.RelationshipEdge{Predicate: ast.CodeCalls, FromEntityID: id, ToEntityID: depSeed})
	}
	for i := range 2001 {
		add(fmt.Sprintf("T%04d", i), fmt.Sprintf("a/t%04d_test.go", i), true)
	}
	add("Ingest", "z/ingest.go", false) // read last

	damaged := 0
	relSub, err := tc.Client.SubscribeForRequests(ctx, "graph.query.relationships",
		func(_ context.Context, body []byte) ([]byte, error) {
			var req struct {
				EntityID  string `json:"entity_id"`
				Direction string `json:"direction"`
			}
			if err := json.Unmarshal(body, &req); err != nil {
				return nil, err
			}
			data := []semgraph.RelationshipEdge{}
			if req.EntityID == depSeed && req.Direction == "incoming" {
				data = edges
			}
			return json.Marshal(semgraph.QueryResponse[[]semgraph.RelationshipEdge]{
				Data: data, Producer: "graph-query", DamagedEntities: damaged})
		})
	if err != nil {
		t.Fatalf("subscribe relationships: %v", err)
	}
	t.Cleanup(func() { _ = relSub.Unsubscribe() })
	batchSub, err := tc.Client.SubscribeForRequests(ctx, "graph.query.batch",
		func(_ context.Context, body []byte) ([]byte, error) {
			var req semgraph.EntityBatchRequest
			if err := json.Unmarshal(body, &req); err != nil {
				return nil, err
			}
			resp := semgraph.EntityBatchResponse{}
			for _, id := range req.IDs {
				resp.Entities = append(resp.Entities, entities[id])
			}
			return json.Marshal(resp)
		})
	if err != nil {
		t.Fatalf("subscribe batch: %v", err)
	}
	t.Cleanup(func() { _ = batchSub.Unsubscribe() })

	g, err := fusionnats.New(tc.Client, 10*time.Second)
	if err != nil {
		t.Fatalf("fusionnats.New: %v", err)
	}

	d := listDependents(ctx, g, code.New(), seedResponse(), dependentsPage{Limit: 25})[depSeed]
	if !d.Complete || d.Total != 2002 || d.Entries[0].Name != "Ingest" || d.Entries[0].Test ||
		d.Entries[0].Repository != "github-com-acme-engine" {
		t.Fatalf("complete %v, total %d, first %+v; want complete, 2002, production Ingest first",
			d.Complete, d.Total, d.Entries[0])
	}

	damaged = 1
	d = listDependents(ctx, g, code.New(), seedResponse(), dependentsPage{Limit: 25})[depSeed]
	if d.Complete || d.Total != 2002 {
		t.Fatalf("damaged read: complete %v, total %d; want incomplete with every read dependent listed", d.Complete, d.Total)
	}
}

// TestIntegration_DocsImpactListsNoDependents: the docs lens's only edge
// (passage containment) takes no part in impact, so a paged docs impact lists
// no dependents and makes no dependents read. Over the real fusionnats client an
// empty predicate list is an unfiltered relationships read, which listed the
// passage as a dependent with role "".
// spec: fusion-gateway / An impact request can page its seeds' direct dependents
func TestIntegration_DocsImpactListsNoDependents(t *testing.T) {
	ctx := context.Background()
	tc := natstest.New(t)
	now := time.Now().UTC()
	const (
		parent  = "acme.test-a1b2c3.fixture.web.doc.readme"
		passage = "acme.test-a1b2c3.fixture.web.passage.readme-1"
	)
	triple := func(s, p string, o any) message.Triple {
		return message.Triple{Subject: s, Predicate: p, Object: o, Source: "doc-parser", Timestamp: now}
	}
	entities := map[string]semgraph.EntityState{
		parent: {ID: parent, Triples: []message.Triple{
			triple(parent, srcvocab.DcTitle, "README"), triple(parent, srcvocab.DocType, "document"),
			triple(parent, srcvocab.DocFilePath, "README.md"),
		}},
		passage: {ID: passage, Triples: []message.Triple{
			triple(passage, srcvocab.DcTitle, "Install"), triple(passage, srcvocab.DocType, "passage"),
			triple(passage, srcvocab.DocFilePath, "README.md"), triple(passage, srcvocab.CodeBelongs, parent),
		}},
	}
	stub := func(subject string, answer func([]byte) (any, error)) {
		sub, err := tc.Client.SubscribeForRequests(ctx, subject, func(_ context.Context, body []byte) ([]byte, error) {
			v, err := answer(body)
			if err != nil {
				return nil, err
			}
			return json.Marshal(v)
		})
		if err != nil {
			t.Fatalf("subscribe %s: %v", subject, err)
		}
		t.Cleanup(func() { _ = sub.Unsubscribe() })
	}
	stub("graph.query.mergedSearch", func([]byte) (any, error) {
		return map[string]any{"producer": "graph-query", "data": map[string]any{
			"results": []map[string]any{{"entity_id": parent, "score": 1.0}}, "bodies_not_indexed": 0}}, nil
	})
	stub("graph.query.batch", func(body []byte) (any, error) {
		var req semgraph.EntityBatchRequest
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, err
		}
		resp := semgraph.EntityBatchResponse{}
		for _, id := range req.IDs {
			if e, ok := entities[id]; ok {
				resp.Entities = append(resp.Entities, e)
			}
		}
		return resp, nil
	})
	stub("graph.query.relationships", func(body []byte) (any, error) {
		var req struct {
			EntityID  string `json:"entity_id"`
			Direction string `json:"direction"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, err
		}
		// Like graph-query, the verb answers every edge in the direction; the
		// client filters by predicate.
		data := []semgraph.RelationshipEdge{}
		if req.EntityID == parent && req.Direction == "incoming" {
			data = append(data, semgraph.RelationshipEdge{Predicate: srcvocab.CodeBelongs, FromEntityID: passage, ToEntityID: parent})
		}
		return semgraph.QueryResponse[[]semgraph.RelationshipEdge]{Data: data, Producer: "graph-query"}, nil
	})

	g, err := fusionnats.New(tc.Client, 5*time.Second)
	if err != nil {
		t.Fatalf("fusionnats.New: %v", err)
	}
	eng, err := fusion.NewEngine(g, fusion.NewBodyResolver(fusion.MapStoreResolver{}), slog.Default())
	if err != nil {
		t.Fatalf("fusion.NewEngine: %v", err)
	}
	c := &Component{
		name: "doc-context", lensKind: "docs", subjectRoot: "docs.v1.",
		org: "acme", platform: "test-a1b2c3", sourceSystems: []string{"fixture"},
		graph: g, engine: eng, logger: slog.Default(), running: true, startTime: time.Now(),
	}

	for handler, raw := range bothHandlers(t, c, "impact", `{"query":"how to install","dependents":{}}`) {
		var got struct {
			Nodes      []fusion.Node              `json:"nodes"`
			Dependents map[string]json.RawMessage `json:"dependents"`
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Nodes) != 1 || got.Nodes[0].Handle != parent {
			t.Fatalf("%s: nodes = %+v, want the README parent: %s", handler, got.Nodes, raw)
		}
		if d := string(got.Dependents[parent]); d != `{"entries":[],"total":0,"offset":0,"complete":false}` {
			t.Fatalf("%s: dependents[parent] = %s, want an empty page (no passage), incomplete with no coverage row", handler, d)
		}
	}
}

// TestIntegration_BadDependentsPageIsInvalidRequestOverNATS: a real NATS
// caller gets class invalid and code invalid_request for every bad page field,
// on both lenses, before any graph read; HTTP gives the same code.
// spec: fusion-gateway / Dependents are listed production first, in pages, with no cutoff
func TestIntegration_BadDependentsPageIsInvalidRequestOverNATS(t *testing.T) {
	ctx := context.Background()
	tc := natstest.New(t)
	var reads atomic.Int32
	for _, subject := range []string{"graph.query.byName", "graph.query.mergedSearch", "graph.query.relationships", "graph.query.batch"} {
		sub, err := tc.Client.SubscribeForRequests(ctx, subject, func(context.Context, []byte) ([]byte, error) {
			reads.Add(1)
			return nil, fmt.Errorf("no graph read expected")
		})
		if err != nil {
			t.Fatalf("subscribe %s: %v", subject, err)
		}
		t.Cleanup(func() { _ = sub.Unsubscribe() })
	}
	g, err := fusionnats.New(tc.Client, 5*time.Second)
	if err != nil {
		t.Fatalf("fusionnats.New: %v", err)
	}
	eng, err := fusion.NewEngine(g, fusion.NewBodyResolver(fusion.MapStoreResolver{}), slog.Default())
	if err != nil {
		t.Fatalf("fusion.NewEngine: %v", err)
	}
	for _, lens := range []string{"code", "docs"} {
		c := &Component{
			name: lens + "-context", lensKind: lens, subjectRoot: lens + ".v1.", client: tc.Client,
			graph: g, engine: eng, exactEngine: eng, logger: slog.Default(), running: true, startTime: time.Now(),
		}
		if err := c.subscribeVerb(ctx, "impact"); err != nil {
			t.Fatalf("subscribe %s impact: %v", lens, err)
		}
		t.Cleanup(func() { _ = c.Stop(context.Background()) })
		for _, page := range []string{
			`{"limit":101}`, `{"limit":0}`, `{"limit":null}`, `{"limit":9223372036854775808}`,
			`{"limit":100.00000000000000001}`, `{"limit":1.5}`, `{"limit":"5"}`,
			`{"offset":-1e-324}`, `{"offset":-9223372036854775809}`, `"all"`, `null`,
		} {
			body := `{"query":"A","dependents":` + page + `}`
			_, err := tc.Client.RequestClassified(ctx, lens+".v1.impact", []byte(body), 5*time.Second)
			var ce *errs.ClassifiedError
			if !errors.As(err, &ce) || ce.Class != errs.ErrorInvalid || ce.Code != codeInvalidRequest {
				t.Fatalf("%s NATS %s: err %v, want class invalid, code invalid_request", lens, page, err)
			}
			rec := httptest.NewRecorder()
			c.handleHTTP(rec, httptest.NewRequest(http.MethodPost, "/"+c.name+"/impact", strings.NewReader(body)), "impact")
			assertHTTPError(t, rec, http.StatusBadRequest, codeInvalidRequest, "invalid", false)
		}
	}
	if n := reads.Load(); n != 0 {
		t.Fatalf("%d graph reads before a refusal", n)
	}
}
