//go:build integration

package codecontext

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	semgraph "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/fusion/fusionnats"

	"github.com/c360studio/semsource/internal/natstest"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/fusion/lens/code"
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
