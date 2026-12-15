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

// A directory where a document's file was is not the document: the document
// and its passages are marked, stay marked through later passes, and clear
// when the file returns, for a single-file root and for a file under a root.
//
// spec: entity-staleness / Stale facts are distinguishable from live facts
func TestDirectoryInPlaceOfADocumentCountsAsMissing(t *testing.T) {
	for _, tt := range []struct{ name, root, path string }{
		{"single-file root", "README.md", "."},
		{"child path", "", "guide/a.md"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), tt.root)
			file := filepath.Join(root, tt.path)
			graphState := docFixture{path: tt.path, passages: 2, count: 2}.build()
			pass := func() ([]message.Triple, []string) {
				t.Helper()
				req := graph.LifecycleRunRequest{RootPath: root, Owner: "doc-source/x", Reason: graph.LifecycleReasonPathMissing}
				stat, err := livenessOracle(req)
				if err != nil {
					t.Fatal(err)
				}
				toMark, toClear, _ := decideRequest(graphState, req, stat)
				graphState = applyPass(graphState, toMark, toClear)
				return toMark, toClear
			}
			var ids []string
			for _, e := range graphState {
				ids = append(ids, e.ID)
			}

			if err := os.MkdirAll(file, 0o755); err != nil {
				t.Fatal(err)
			}
			toMark, toClear := pass()
			assertMarkedExactly(t, toMark, graph.LifecycleReasonPathMissing, ids...)
			assertClearedExactly(t, toClear)
			toMark, toClear = pass()
			assertNoActions(t, toMark, toClear, "a later pass over the directory")

			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("# A\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			toMark, toClear = pass()
			assertMarkedExactly(t, toMark, graph.LifecycleReasonPathMissing)
			assertClearedExactly(t, toClear, ids...)
		})
	}
}

// Only documents need a file at their path. A code folder or config path at a
// directory is present as before, a media path keeps the media walk's rule,
// and an absent set or a named delete still matches a document's plain path.
//
// spec: entity-staleness / Stale facts are distinguishable from live facts
func TestDirectoryRuleIsForDocumentsOnly(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "d")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	config := gtypes.EntityState{ID: "config", Triples: []message.Triple{{Subject: "config", Predicate: source.ConfigFilePath, Object: dir}}}
	entities := []gtypes.EntityState{
		docEntity("doc", "d", false), codeEntityAt("folder", "d", false), mediaEntity("media", "d", false), config,
	}
	decide := func(entities []gtypes.EntityState, req graph.LifecycleRunRequest) ([]message.Triple, []string) {
		t.Helper()
		req.Owner = "x"
		stat, err := livenessOracle(req)
		if err != nil {
			t.Fatal(err)
		}
		toMark, toClear, _ := decideRequest(entities, req, stat)
		return toMark, toClear
	}

	toMark, toClear := decide(entities, graph.LifecycleRunRequest{RootPath: root, Reason: graph.LifecycleReasonPathMissing})
	assertMarkedExactly(t, toMark, graph.LifecycleReasonPathMissing, "doc", "media")
	assertClearedExactly(t, toClear)

	toMark, _ = decide(entities[:1], graph.LifecycleRunRequest{RootPath: root, Deleted: []string{"d"}, Reason: graph.LifecycleReasonFileDeleted})
	assertMarkedExactly(t, toMark, graph.LifecycleReasonFileDeleted, "doc")

	docs := []gtypes.EntityState{docEntity("named", "d", false), docEntity("unnamed", "e", true)}
	toMark, toClear = decide(docs, graph.LifecycleRunRequest{Absent: []string{"d"}, Reason: graph.LifecycleReasonFileDeleted})
	assertMarkedExactly(t, toMark, graph.LifecycleReasonFileDeleted, "named")
	assertClearedExactly(t, toClear, "unnamed")
}
