// Package linkvistest serves graph.query.prefix from what a source actually
// published to a test NATS GRAPH stream, for link-visibility tests
// (one-shot-relationship-links D4). Only tests import it.
package linkvistest

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/message"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/degraded"
	"github.com/c360studio/semsource/internal/linkvis"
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
	// A read error goes back to the caller, as a graph.query.prefix failure
	// would: a component cancels its reads when it stops, and that is not a
	// test failure (#700).
	states, err := readStates(ctx, g.Client)
	if err != nil {
		return nil, err
	}
	var out []gtypes.EntityState
	for id, s := range states {
		if strings.HasPrefix(id, req.Prefix+".") && (held == nil || !held(id)) {
			out = append(out, s)
		}
	}
	return json.Marshal(gtypes.PrefixQueryResponse{Entities: out})
}

// StreamStates reads every entity payload on the GRAPH stream, failing the
// test on a read error.
func StreamStates(ctx context.Context, t testing.TB, client *natsclient.Client) map[string]gtypes.EntityState {
	states, err := readStates(ctx, client)
	if err != nil {
		t.Error(err)
		return nil
	}
	return states
}

// readStates reads every entity payload on the GRAPH stream.
func readStates(ctx context.Context, client *natsclient.Client) (map[string]gtypes.EntityState, error) {
	js, err := client.JetStream()
	if err != nil {
		return nil, err
	}
	cons, err := js.OrderedConsumer(ctx, "GRAPH", jetstream.OrderedConsumerConfig{})
	if err != nil {
		return nil, err
	}
	info, err := cons.Info(ctx)
	if err != nil {
		return nil, err
	}
	states := map[string]gtypes.EntityState{}
	for remaining := int(info.NumPending); remaining > 0; {
		batch, err := cons.Fetch(remaining, jetstream.FetchMaxWait(5*time.Second))
		if err != nil {
			return nil, err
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
	return states, nil
}

// unreachable is a graph whose every listing fails.
type unreachable struct{}

func (unreachable) RequestClassified(context.Context, string, []byte, time.Duration) ([]byte, error) {
	return nil, errors.New("graph unreachable")
}

// RunPastBound runs a waiter over one recorded fact on failing, whose clock
// reads past the bound after its first reading, so the wait ends at the bound
// with nothing sent, as a source's seed that never became visible does.
func RunPastBound(t *testing.T, failing *degraded.Condition, logger *slog.Logger) {
	t.Helper()
	facts := &linkvis.Facts{}
	facts.Record("acme.semsource.svc.golang.function.a-go-F", []message.Triple{
		{Subject: "acme.semsource.svc.golang.function.a-go-F", Predicate: "dc.terms.title", Object: "F"}})
	facts.Seal()
	start, reads := time.Unix(0, 0), 0
	sent := false
	linkvis.Waiter{Facts: facts, Client: unreachable{}, Org: "acme", Logger: logger, Failing: failing,
		Send: func(context.Context, graph.LifecycleRunRequest) error { sent = true; return nil },
		Now: func() time.Time {
			reads++
			if reads == 1 {
				return start
			}
			return start.Add(linkvis.Bound + time.Second)
		},
		After: func(time.Duration) <-chan time.Time { t.Fatal("the wait slept past its bound"); return nil },
	}.Run(context.Background())
	if sent || !failing.Active() {
		t.Fatalf("past the bound: sent %v, failing %v; want nothing sent and failing", sent, failing.Active())
	}
}
