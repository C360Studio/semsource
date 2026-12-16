package supersession

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semsource/graph"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// A document shrank from three passages to one while the prefix listing left
// its parent out (semengine#821). That pass has no count to judge by, so it
// marks nothing and reports success; the root's next recurring pass, whose
// listing names the parent, marks exactly the two vanished passages.
//
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestNextSweepMarksPassagesWhoseParentAListingOmitted(t *testing.T) {
	const owner = "doc-source:/docs"
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte("# A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fixture := docFixture{path: "a.md", passages: 3, count: 1, num: asFloat64}
	store := map[string]gtypes.EntityState{}
	for _, e := range fixture.build() {
		e.Triples = append(e.Triples, message.Triple{Subject: e.ID, Predicate: source.EntityLifecycleOwner, Object: owner})
		store[e.ID] = e
	}
	m := &exactReadMutator{replayMutator: &replayMutator{entities: store}}
	p := &replayRequester{}
	c := replayComponent(p, nil)
	c.mutClient = m
	pass := func(reason string, omit ...string) []string {
		t.Helper()
		p.pages = map[string]gtypes.PrefixQueryResponse{"": {Entities: listing(m.entities, omit)}}
		m.written = nil
		if _, err := c.runLifecyclePass(context.Background(), graph.LifecycleRunRequest{
			Org: "acme", Systems: []string{"web"}, RootPath: root, Reason: reason, Owner: owner,
		}); err != nil {
			t.Fatalf("%s pass: %v", reason, err)
		}
		slices.Sort(m.written)
		return m.written
	}

	if got := pass(graph.LifecycleReasonPassageRemoved, fixture.parentID()); len(got) != 0 {
		t.Fatalf("pass without the parent wrote %q, want nothing", got)
	}
	want := []string{fixture.passageID(1), fixture.passageID(2)}
	if got := pass(graph.LifecycleReasonPathMissing); !slices.Equal(got, want) {
		t.Fatalf("next recurring pass wrote %q, want %q", got, want)
	}
	for _, id := range want {
		if got := staleReason(m.entities[id].Triples); got != graph.LifecycleReasonPassageRemoved {
			t.Errorf("%s reason = %q, want %q", id, got, graph.LifecycleReasonPassageRemoved)
		}
	}
}
