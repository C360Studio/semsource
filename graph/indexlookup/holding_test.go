package indexlookup

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"
)

type fakeRequester struct {
	subject string
	body    []byte
	reply   string
}

func (f *fakeRequester) RequestClassified(_ context.Context, subject string, body []byte, _ time.Duration) ([]byte, error) {
	f.subject, f.body = subject, body
	return []byte(f.reply), nil
}

// TestHolding pins the value lookup's request (the predicate verb with the
// exact, untrimmed value) and its refusal of a reply that left rows out.
// spec: fusion-gateway / Code search finds Go symbols by the string literals and struct tags they hold
func TestHolding(t *testing.T) {
	r := &fakeRequester{reply: `{"data":{"entities":["a.b.c.golang.function.F"],"unreadable_records":0},"producer":"graph-index"}`}
	ids, err := Holding(context.Background(), r, "code.literal.value", `json:"x"`)
	if err != nil || !slices.Equal(ids, []string{"a.b.c.golang.function.F"}) {
		t.Fatalf("Holding = %v, %v", ids, err)
	}
	var req map[string]any
	if err := json.Unmarshal(r.body, &req); err != nil {
		t.Fatal(err)
	}
	if r.subject != "graph.query.predicate" || req["predicate"] != "code.literal.value" || req["value"] != `json:"x"` {
		t.Errorf("request %s %s, want graph.query.predicate with predicate and exact value", r.subject, r.body)
	}

	r.reply = `{"data":{"entities":[],"unreadable_records":2},"producer":"graph-index"}`
	if _, err := Holding(context.Background(), r, "code.literal.value", "v"); err == nil {
		t.Error("a reply with unreadable rows was accepted")
	}
	r.reply = `{"data":{},"producer":"graph-index"}`
	if _, err := Holding(context.Background(), r, "code.literal.value", "v"); err == nil {
		t.Error("a reply without entities was accepted")
	}
}
