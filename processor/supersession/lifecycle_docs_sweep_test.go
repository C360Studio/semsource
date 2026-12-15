package supersession

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semsource/graph"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// The doc source's recurring sweep repairs what no event reports: the same
// request, sent again, clears a document a pass marked while it was briefly
// absent, and marks a deleted one after two passes failed.
//
// spec: entity-staleness / Documents go stale with their file even when the change was not observed
func TestRepeatedDocSweepRepairsTheMarker(t *testing.T) {
	const id, owner = "acme.semsource.docs.web.doc.x-md", "doc-source:/docs"
	root := t.TempDir()
	file := filepath.Join(root, "x.md")
	m := &conflictMutator{conflicts: map[string]int{}, entities: map[string]gtypes.EntityState{id: {ID: id, Triples: []message.Triple{
		{Subject: id, Predicate: source.DocFilePath, Object: "x.md"},
		{Subject: id, Predicate: source.EntityLifecycleOwner, Object: owner},
	}}}}
	p := &replayRequester{}
	c := replayComponent(p, nil)
	c.mutClient = m
	sweep := func() error {
		p.pages = map[string]gtypes.PrefixQueryResponse{"": {Entities: []gtypes.EntityState{m.entities[id]}}}
		_, err := c.runLifecyclePass(context.Background(), graph.LifecycleRunRequest{
			Org: "acme", Systems: []string{"docs"}, RootPath: root, Reason: graph.LifecycleReasonPathMissing, Owner: owner,
		})
		return err
	}
	stale := func() bool { return countObject(m.entities[id], source.EntityLifecycleStale) > 0 }

	// Absent only while this pass runs.
	if err := sweep(); err != nil || !stale() {
		t.Fatalf("pass over the absent file: err %v, stale %v; want marked", err, stale())
	}
	if err := os.WriteFile(file, []byte("# X\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sweep(); err != nil || stale() {
		t.Fatalf("next sweep over the restored file: err %v, stale %v; want cleared", err, stale())
	}

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	m.fail = errors.New("kv down")
	for range 2 {
		if err := sweep(); err == nil || stale() {
			t.Fatalf("failing pass: err %v, stale %v; want an error and no marker", err, stale())
		}
	}
	m.fail = nil
	if err := sweep(); err != nil || !stale() {
		t.Fatalf("third sweep: err %v, stale %v; want marked", err, stale())
	}
}
