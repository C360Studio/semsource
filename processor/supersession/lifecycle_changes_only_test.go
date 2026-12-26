package supersession

import (
	"slices"
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// withReason sets the staleness marker of each named entity to reason,
// replacing the fixture's passage_removed default.
func withReason(entities []gtypes.EntityState, reason string, ids ...string) []gtypes.EntityState {
	for i := range entities {
		if !slices.Contains(ids, entities[i].ID) {
			continue
		}
		tr := slices.DeleteFunc(entities[i].Triples, func(t message.Triple) bool {
			return t.Predicate == source.EntityLifecycleStale
		})
		entities[i].Triples = append(tr, message.Triple{Subject: entities[i].ID, Predicate: source.EntityLifecycleStale, Object: reason})
	}
	return entities
}

func changesOnly(absent, present []string) graph.LifecycleRunRequest {
	return graph.LifecycleRunRequest{
		Org: "acme", Systems: []string{"web"}, Owner: "owner-a", Reason: graph.LifecycleReasonFileDeleted,
		ChangesOnly: true, Absent: absent, Present: present,
	}
}

// changesOnlyFixture is one graph holding every shape a change-only pass
// meets, keyed by path:
//
//	a  unnamed; document and both passages marked file_deleted (gone earlier)
//	b  unnamed; unmarked document of 2 passages with a third, vanished passage
//	c  named absent; unmarked document and passage
//	d  named present; document and passage marked file_deleted
//	e  unnamed; document marked file_deleted, passage left unmarked by a part-failed pass
//	f  unnamed; unmarked document, passage left marked file_deleted by a part-failed clear
//	g  unnamed; passages only (no document listed), marked file_deleted
//	h  named present; document marked source_removed
func changesOnlyFixture() (map[string]docFixture, []gtypes.EntityState) {
	fx := map[string]docFixture{
		"a": {path: "a.md", count: 2, passages: 2},
		"b": {path: "b.md", count: 2, passages: 3},
		"c": {path: "c.md", count: 1, passages: 1},
		"d": {path: "d.md", count: 1, passages: 1},
		"e": {path: "e.md", count: 1, passages: 1},
		"f": {path: "f.md", count: 1, passages: 1},
		"g": {path: "g.md", passages: 1, omitParent: true},
		"h": {path: "h.md", count: 1, passages: 0},
	}
	var all []gtypes.EntityState
	for _, k := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		all = append(all, fx[k].build()...)
	}
	fd := graph.LifecycleReasonFileDeleted
	all = withReason(all, fd, fx["a"].parentID(), fx["a"].passageID(0), fx["a"].passageID(1),
		fx["d"].parentID(), fx["d"].passageID(0), fx["e"].parentID(), fx["f"].passageID(0), fx["g"].passageID(0))
	all = withReason(all, graph.LifecycleReasonSourceRemoved, fx["h"].parentID())
	return fx, all
}

// spec: openspec/changes/objectstore-change-only/specs/entity-staleness/spec.md#Requirement: A change-only staleness request leaves the paths it does not name alone
func TestChangesOnly_UnnamedPathsFollowTheirDocument(t *testing.T) {
	fx, entities := changesOnlyFixture()
	req := changesOnly([]string{"c.md"}, []string{"d.md", "h.md"})
	stat, err := livenessOracle(req)
	if err != nil {
		t.Fatalf("livenessOracle: %v", err)
	}
	toMark, toClear, _ := decideRequest(entities, req, stat)

	marked := map[string]any{}
	for _, tr := range toMark {
		marked[tr.Subject] = tr.Object
	}
	fd := graph.LifecycleReasonFileDeleted
	wantMarked := map[string]any{
		fx["b"].passageID(2): graph.LifecycleReasonPassageRemoved, // shrink still judged
		fx["c"].parentID():   fd,                                  // named absent
		fx["c"].passageID(0): fd,
		fx["e"].passageID(0): fd, // follows its marked document
	}
	if len(marked) != len(wantMarked) {
		t.Errorf("marked %v, want %v", marked, wantMarked)
	}
	for id, reason := range wantMarked {
		if marked[id] != reason {
			t.Errorf("%s marked %v, want %v", id, marked[id], reason)
		}
	}

	slices.Sort(toClear)
	wantClear := []string{fx["d"].parentID(), fx["d"].passageID(0), fx["f"].passageID(0)}
	slices.Sort(wantClear)
	if !slices.Equal(toClear, wantClear) {
		t.Errorf("cleared %v, want %v (a, g and source_removed h keep their markers)", toClear, wantClear)
	}
}

// The same graph under a full-set request clears what a change-only one
// keeps: the mode, not the fixture, protects a's markers.
// spec: openspec/specs/entity-staleness/spec.md#Requirement: The staleness pass accepts liveness evidence from sources whose artifacts are not files
func TestChangesOnly_FullSetStillTreatsUnnamedAsPresent(t *testing.T) {
	fx, entities := changesOnlyFixture()
	req := changesOnly([]string{"c.md"}, nil)
	req.ChangesOnly = false
	stat, err := livenessOracle(req)
	if err != nil {
		t.Fatalf("livenessOracle: %v", err)
	}
	_, toClear, _ := decideRequest(entities, req, stat)
	for _, id := range []string{fx["a"].parentID(), fx["a"].passageID(0)} {
		if !slices.Contains(toClear, id) {
			t.Errorf("full-set request did not clear unnamed %s; cleared %v", id, toClear)
		}
	}
}

// spec: openspec/changes/objectstore-change-only/specs/entity-staleness/spec.md#Requirement: A change-only staleness request leaves the paths it does not name alone
func TestChangesOnly_MalformedRequestsAreRefused(t *testing.T) {
	c := &Component{authority: entityid.Authority{Org: "acme", Platform: "semsource"}}
	cases := map[string]func(*graph.LifecycleRunRequest){
		"present without changes_only": func(r *graph.LifecycleRunRequest) { r.ChangesOnly = false },
		"path in both sets":            func(r *graph.LifecycleRunRequest) { r.Present = []string{"a.md"} },
		"nil absent":                   func(r *graph.LifecycleRunRequest) { r.Absent = nil },
		"root path":                    func(r *graph.LifecycleRunRequest) { r.RootPath = "/docs" },
		"deleted": func(r *graph.LifecycleRunRequest) {
			r.Deleted = []string{"a.md"}
		},
		"no owner":       func(r *graph.LifecycleRunRequest) { r.Owner = "" },
		"another reason": func(r *graph.LifecycleRunRequest) { r.Reason = graph.LifecycleReasonPathMissing },
		"links-only with changes_only": func(r *graph.LifecycleRunRequest) {
			*r = graph.LifecycleRunRequest{Org: "acme", LinksOnly: true, ChangesOnly: true}
		},
		"links-only with present": func(r *graph.LifecycleRunRequest) {
			*r = graph.LifecycleRunRequest{Org: "acme", LinksOnly: true, Present: []string{}}
		},
	}
	for name, mutate := range cases {
		req := changesOnly([]string{"a.md"}, []string{"b.md"})
		mutate(&req)
		if err := c.validateLifecycleRequest(req); err == nil {
			t.Errorf("%s: accepted, want refused", name)
		}
	}
	if err := c.validateLifecycleRequest(changesOnly([]string{}, nil)); err != nil {
		t.Errorf("an empty change-only request was refused: %v", err)
	}
	full := changesOnly([]string{"a.md"}, nil)
	full.ChangesOnly = false
	if err := c.validateLifecycleRequest(full); err != nil {
		t.Errorf("a full-set request was refused: %v", err)
	}
}
