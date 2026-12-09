// Package linkvistest serves graph.query.prefix from what a source actually
// published to a test NATS GRAPH stream, for link-visibility tests
// (one-shot-relationship-links D4). Only tests import it.
package linkvistest

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semsource/graph"
)

// StreamGraph answers graph.query.prefix with what the publisher actually
// wrote to the GRAPH stream, each entity's statements unioned as a seed's
// unreconciled writes are, less the entities the test holds back: graph-ingest
// applying every write but the held ones.
type StreamGraph struct {
	T      testing.TB
	Client *natsclient.Client
	mu     sync.Mutex
	held   func(id string) bool
}

// Hold sets which entity IDs the graph has not applied yet; nil holds none.
func (g *StreamGraph) Hold(fn func(string) bool) {
	g.mu.Lock()
	g.held = fn
	g.mu.Unlock()
}

// RequestClassified answers one graph.query.prefix page.
func (g *StreamGraph) RequestClassified(ctx context.Context, _ string, raw []byte, _ time.Duration) ([]byte, error) {
	var req gtypes.PrefixQueryRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	g.mu.Lock()
	held := g.held
	g.mu.Unlock()
	states := StreamStates(ctx, g.T, g.Client)
	var out []gtypes.EntityState
	for id, s := range states {
		if strings.HasPrefix(id, req.Prefix+".") && (held == nil || !held(id)) {
			out = append(out, s)
		}
	}
	return json.Marshal(gtypes.PrefixQueryResponse{Entities: out})
}

// StreamStates reads every entity payload on the GRAPH stream.
func StreamStates(ctx context.Context, t testing.TB, client *natsclient.Client) map[string]gtypes.EntityState {
	js, err := client.JetStream()
	if err != nil {
		t.Error(err)
		return nil
	}
	cons, err := js.OrderedConsumer(ctx, "GRAPH", jetstream.OrderedConsumerConfig{})
	if err != nil {
		t.Error(err)
		return nil
	}
	info, err := cons.Info(ctx)
	if err != nil {
		t.Error(err)
		return nil
	}
	states := map[string]gtypes.EntityState{}
	for remaining := int(info.NumPending); remaining > 0; {
		batch, err := cons.Fetch(remaining, jetstream.FetchMaxWait(5*time.Second))
		if err != nil {
			t.Error(err)
			return nil
		}
		got := 0
		for msg := range batch.Messages() {
			got++
			var envelope struct {
				Payload graph.EntityPayload `json:"payload"`
				Meta    struct {
					Source    string `json:"source"`
					CreatedAt int64  `json:"created_at"`
				} `json:"meta"`
			}
			if err := json.Unmarshal(msg.Data(), &envelope); err != nil || envelope.Payload.ID == "" {
				continue
			}
			s := states[envelope.Payload.ID]
			s.ID = envelope.Payload.ID
			// Stored as graph-ingest stores them (stampFromEnvelope): an empty
			// source or a zero time is the envelope's.
			for _, tr := range envelope.Payload.TripleData {
				if tr.Source == "" {
					tr.Source = envelope.Meta.Source
				}
				if tr.Timestamp.IsZero() {
					tr.Timestamp = time.UnixMilli(envelope.Meta.CreatedAt)
				}
				s.Triples = append(s.Triples, tr)
			}
			states[s.ID] = s
		}
		if got == 0 {
			break
		}
		remaining -= got
	}
	return states
}
