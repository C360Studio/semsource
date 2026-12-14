package supersession

import (
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semsource/graph"
	semsourceast "github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// Containment coverage for decideLifecycleActions (#458). A symbol deleted from
// a file that still exists keeps that file's path, so stat says "present"; the
// file entity's contains edges, reindexed without it, are the evidence. The
// expected marks below are literal IDs and reasons, read off each fixture's
// edges by hand.

const (
	symFile    = "acme.semsource.sys.golang.file.q-go"
	symA       = "acme.semsource.sys.golang.function.q-go-A"
	symB       = "acme.semsource.sys.golang.function.q-go-B"
	symFolder  = "acme.semsource.sys.code.folder.pkg"
	javaFile   = "acme.semsource.sys.java.file.A-java"
	javaClass  = "acme.semsource.sys.java.class.A-java-A"
	javaMethod = "acme.semsource.sys.java.method.A-java-A-m"
	javaOther  = "acme.semsource.sys.java.class.A-java-Other"
)

// codeNode builds an AST entity as the pass reads it: type, path, optional
// declared parent, contains edges, and an optional marker reason.
func codeNode(id string, typ semsourceast.CodeEntityType, path, parent, marker string, contains ...string) gtypes.EntityState {
	tr := []message.Triple{
		{Subject: id, Predicate: semsourceast.CodeType, Object: string(typ)},
		{Subject: id, Predicate: semsourceast.CodePath, Object: path},
	}
	if parent != "" {
		tr = append(tr, message.Triple{Subject: id, Predicate: semsourceast.CodeBelongsTo, Object: parent})
	}
	for _, c := range contains {
		tr = append(tr, message.Triple{Subject: id, Predicate: semsourceast.CodeContains, Object: c})
	}
	if marker != "" {
		tr = append(tr, message.Triple{Subject: id, Predicate: source.EntityLifecycleStale, Object: marker})
	}
	return gtypes.EntityState{ID: id, Triples: tr}
}

// applyPass writes a pass's decisions back onto the entities the way the
// mutation lane leaves them, so a later pass reads the earlier pass's markers.
func applyPass(entities []gtypes.EntityState, toMark []message.Triple, toClear []string) []gtypes.EntityState {
	marks := make(map[string]message.Triple, len(toMark))
	for _, tr := range toMark {
		marks[tr.Subject] = tr
	}
	clears := make(map[string]bool, len(toClear))
	for _, id := range toClear {
		clears[id] = true
	}
	out := make([]gtypes.EntityState, len(entities))
	for i, e := range entities {
		var kept []message.Triple
		for _, tr := range e.Triples {
			if tr.Predicate == source.EntityLifecycleStale && (clears[e.ID] || marks[e.ID].Subject != "") {
				continue
			}
			kept = append(kept, tr)
		}
		if m, ok := marks[e.ID]; ok {
			kept = append(kept, m)
		}
		out[i] = gtypes.EntityState{ID: e.ID, Triples: kept}
	}
	return out
}

// byIDs picks entities out of a graph by ID: what one pass's listing returned.
func byIDs(graphState []gtypes.EntityState, ids ...string) []gtypes.EntityState {
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	var out []gtypes.EntityState
	for _, e := range graphState {
		if want[e.ID] {
			out = append(out, e)
		}
	}
	return out
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestDecideLifecycleActions_SymbolRemoved(t *testing.T) {
	// B was deleted from q.go; the reindexed file lists only A. B's own
	// belongs edge still names q.go.
	entities := []gtypes.EntityState{
		codeNode(symFile, semsourceast.TypeFile, "q.go", symFolder, "", symA),
		codeNode(symA, semsourceast.TypeFunction, "q.go", symFile, ""),
		codeNode(symB, semsourceast.TypeFunction, "q.go", symFile, ""),
	}
	toMark, toClear, _ := decideLifecycleActions(entities, graph.LifecycleReasonPathMissing, statPresent)
	assertMarkedExactly(t, toMark, graph.LifecycleReasonSymbolRemoved, symB)
	if len(toClear) != 0 {
		t.Errorf("cleared %v, want none", toClear)
	}
}

// A Go struct field removed from a live file goes stale through the same
// containment evidence as any symbol (go-field-entities task 1.5).
// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestDecideLifecycleActions_RemovedGoFieldMarked(t *testing.T) {
	const (
		fieldA = "acme.semsource.sys.golang.field.q-go-Config-A"
		fieldB = "acme.semsource.sys.golang.field.q-go-Config-B"
	)
	entities := []gtypes.EntityState{
		codeNode(symFile, semsourceast.TypeFile, "q.go", symFolder, "", fieldA),
		codeNode(fieldA, semsourceast.TypeField, "q.go", symFile, ""),
		codeNode(fieldB, semsourceast.TypeField, "q.go", symFile, ""),
	}
	toMark, toClear, _ := decideLifecycleActions(entities, graph.LifecycleReasonPathMissing, statPresent)
	assertMarkedExactly(t, toMark, graph.LifecycleReasonSymbolRemoved, fieldB)
	if len(toClear) != 0 {
		t.Errorf("cleared %v, want none", toClear)
	}
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestDecideLifecycleActions_SymbolContainment(t *testing.T) {
	marked := graph.LifecycleReasonSymbolRemoved
	cases := []struct {
		name      string
		entities  []gtypes.EntityState
		stat      func(string) bool
		wantMark  map[string]string
		wantClear []string
	}{{
		name: "a class removed with its method marks both",
		entities: []gtypes.EntityState{
			codeNode(javaFile, semsourceast.TypeFile, "A.java", symFolder, "", javaOther),
			codeNode(javaOther, semsourceast.TypeClass, "A.java", javaFile, ""),
			codeNode(javaClass, semsourceast.TypeClass, "A.java", javaFile, "", javaMethod),
			codeNode(javaMethod, semsourceast.TypeMethod, "A.java", javaClass, ""),
		},
		stat:     statPresent,
		wantMark: map[string]string{javaClass: marked, javaMethod: marked},
	}, {
		name: "a method its live class no longer lists is marked, the class is not",
		entities: []gtypes.EntityState{
			codeNode(javaFile, semsourceast.TypeFile, "A.java", symFolder, "", javaClass),
			codeNode(javaClass, semsourceast.TypeClass, "A.java", javaFile, ""),
			codeNode(javaMethod, semsourceast.TypeMethod, "A.java", javaClass, ""),
		},
		stat:     statPresent,
		wantMark: map[string]string{javaMethod: marked},
	}, {
		name: "a restored symbol clears",
		entities: []gtypes.EntityState{
			codeNode(symFile, semsourceast.TypeFile, "q.go", symFolder, "", symA, symB),
			codeNode(symB, semsourceast.TypeFunction, "q.go", symFile, marked),
		},
		stat:      statPresent,
		wantClear: []string{symB},
	}, {
		name: "a method under a live class clears its path_missing marker",
		entities: []gtypes.EntityState{
			codeNode(javaFile, semsourceast.TypeFile, "A.java", symFolder, "", javaClass),
			codeNode(javaClass, semsourceast.TypeClass, "A.java", javaFile, "", javaMethod),
			codeNode(javaMethod, semsourceast.TypeMethod, "A.java", javaClass, graph.LifecycleReasonPathMissing),
		},
		stat:      statPresent,
		wantClear: []string{javaMethod},
	}, {
		name: "a file missing from the pass leaves marked and unmarked symbols as they are",
		entities: []gtypes.EntityState{
			codeNode(symA, semsourceast.TypeFunction, "q.go", symFile, marked),
			codeNode(symB, semsourceast.TypeFunction, "q.go", symFile, ""),
		},
		stat: statPresent,
	}, {
		name: "a class missing from the pass leaves its method as it is",
		entities: []gtypes.EntityState{
			codeNode(javaFile, semsourceast.TypeFile, "A.java", symFolder, ""),
			codeNode(javaMethod, semsourceast.TypeMethod, "A.java", javaClass, marked),
		},
		stat: statPresent,
	}, {
		name: "a cycle gives no verdict",
		entities: []gtypes.EntityState{
			codeNode(javaClass, semsourceast.TypeClass, "A.java", javaMethod, "", javaMethod),
			codeNode(javaMethod, semsourceast.TypeMethod, "A.java", javaClass, marked, javaClass),
		},
		stat: statPresent,
	}, {
		name: "a symbol of a deleted file takes the path reason",
		entities: []gtypes.EntityState{
			codeNode(symFile, semsourceast.TypeFile, "q.go", symFolder, "", symA),
			codeNode(symA, semsourceast.TypeFunction, "q.go", symFile, ""),
			codeNode(symB, semsourceast.TypeFunction, "q.go", symFile, ""),
		},
		stat: statMissing,
		wantMark: map[string]string{
			symFile: graph.LifecycleReasonPathMissing,
			symA:    graph.LifecycleReasonPathMissing,
			symB:    graph.LifecycleReasonPathMissing,
		},
	}, {
		name: "source_removed is kept on a removed and on a live symbol",
		entities: []gtypes.EntityState{
			codeNode(symFile, semsourceast.TypeFile, "q.go", symFolder, "", symA),
			codeNode(symA, semsourceast.TypeFunction, "q.go", symFile, graph.LifecycleReasonSourceRemoved),
			codeNode(symB, semsourceast.TypeFunction, "q.go", symFile, graph.LifecycleReasonSourceRemoved),
		},
		stat: statPresent,
	}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			toMark, toClear, _ := decideLifecycleActions(tc.entities, graph.LifecycleReasonPathMissing, tc.stat)
			assertMarks(t, toMark, tc.wantMark)
			if len(tc.wantClear) == 0 && len(toClear) != 0 {
				t.Errorf("cleared %v, want none", sortedCopy(toClear))
			} else if len(tc.wantClear) != 0 {
				assertClearedExactly(t, toClear, tc.wantClear...)
			}
		})
	}
}

// assertMarks checks that exactly want's IDs were marked, each with its reason.
func assertMarks(t *testing.T, toMark []message.Triple, want map[string]string) {
	t.Helper()
	got := markedByID(t, toMark)
	for id, reason := range want {
		if got[id] != reason {
			t.Errorf("%s marked %q, want %q", id, got[id], reason)
		}
	}
	for id := range got {
		if _, ok := want[id]; !ok {
			t.Errorf("%s marked %q, want it left alone", id, got[id])
		}
	}
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestDecideLifecycleActions_RemovedClassMethodMarkedOnALaterPass(t *testing.T) {
	// The judge's history on PR #594: class A (with method m) is deleted from a
	// Java file that stays. Pass 1's listing has the file and A but not m, and
	// marks A. That marker write must not stop pass 2 from marking m: A's
	// retained contains still lists m, but the file still omits A.
	g := []gtypes.EntityState{
		codeNode(javaFile, semsourceast.TypeFile, "A.java", symFolder, "", javaOther),
		codeNode(javaOther, semsourceast.TypeClass, "A.java", javaFile, ""),
		codeNode(javaClass, semsourceast.TypeClass, "A.java", javaFile, "", javaMethod),
		codeNode(javaMethod, semsourceast.TypeMethod, "A.java", javaClass, ""),
	}

	toMark, toClear, _ := decideLifecycleActions(byIDs(g, javaFile, javaOther, javaClass), graph.LifecycleReasonPathMissing, statPresent)
	assertMarkedExactly(t, toMark, graph.LifecycleReasonSymbolRemoved, javaClass)
	g = applyPass(g, toMark, toClear)

	toMark, toClear, _ = decideLifecycleActions(g, graph.LifecycleReasonPathMissing, statPresent)
	assertMarkedExactly(t, toMark, graph.LifecycleReasonSymbolRemoved, javaMethod)
	if len(toClear) != 0 {
		t.Errorf("pass 2 cleared %v, want none", toClear)
	}
	g = applyPass(g, toMark, toClear)

	toMark, toClear, _ = decideLifecycleActions(g, graph.LifecycleReasonPathMissing, statPresent)
	assertNoActions(t, toMark, toClear, "pass 3 over the settled graph")
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestDecideLifecycleActions_PartlyAppliedEditConverges(t *testing.T) {
	// A new function N is applied before its file's new contains set. A pass
	// between the two writes marks N; the next pass, after the file's write,
	// clears it.
	g := []gtypes.EntityState{
		codeNode(symFile, semsourceast.TypeFile, "q.go", symFolder, "", symA),
		codeNode(symA, semsourceast.TypeFunction, "q.go", symFile, ""),
		codeNode(symB, semsourceast.TypeFunction, "q.go", symFile, ""),
	}
	toMark, toClear, _ := decideLifecycleActions(g, graph.LifecycleReasonPathMissing, statPresent)
	assertMarkedExactly(t, toMark, graph.LifecycleReasonSymbolRemoved, symB)
	g = applyPass(g, toMark, toClear)

	g[0] = codeNode(symFile, semsourceast.TypeFile, "q.go", symFolder, "", symA, symB)
	toMark, toClear, _ = decideLifecycleActions(g, graph.LifecycleReasonPathMissing, statPresent)
	if len(toMark) != 0 {
		t.Errorf("pass 2 marked %v, want none", sortedKeys(markedByID(t, toMark)))
	}
	assertClearedExactly(t, toClear, symB)
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestDecideLifecycleActions_FilesKeepPathRule(t *testing.T) {
	// A file and a folder declare parents too (hierarchy.go), and a C++ member
	// declares none. With a present path each keeps today's rule: a marked one
	// clears and an unmarked one stays, whatever its parent lists.
	cppMember := "acme.semsource.sys.cpp.method.a-cpp-n-A-m"
	marked := []gtypes.EntityState{
		codeNode(symFile, semsourceast.TypeFile, "q.go", symFolder, graph.LifecycleReasonPathMissing),
		codeNode(symFolder, semsourceast.TypeFolder, "pkg", "acme.semsource.sys.code.repo.sys", graph.LifecycleReasonPathMissing),
		codeNode(cppMember, semsourceast.TypeMethod, "a.cpp", "", graph.LifecycleReasonPathMissing),
	}
	toMark, toClear, _ := decideLifecycleActions(marked, graph.LifecycleReasonPathMissing, statPresent)
	if len(toMark) != 0 {
		t.Errorf("marked %v, want none", sortedKeys(markedByID(t, toMark)))
	}
	assertClearedExactly(t, toClear, symFile, symFolder, cppMember)

	unmarked := []gtypes.EntityState{
		codeNode(symFolder, semsourceast.TypeFolder, "pkg", "acme.semsource.sys.code.repo.sys", ""),
		codeNode(symFile, semsourceast.TypeFile, "q.go", symFolder, ""),
		codeNode(cppMember, semsourceast.TypeMethod, "a.cpp", "", ""),
	}
	toMark, toClear, _ = decideLifecycleActions(unmarked, graph.LifecycleReasonPathMissing, statPresent)
	assertNoActions(t, toMark, toClear, "unmarked file, folder and C++ member")
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestDecideLifecycleActions_ReasonFollowsTheFile(t *testing.T) {
	// The judge's case on PR #594 (D1): q.go holds Run and Other. Deleting it
	// marks Run path_missing; recreating it with only Other must turn Run's
	// reason to symbol_removed (readers key visibility on the reason); a
	// second deletion must turn it back. Each marker is written only when it
	// differs, so a repeat pass over a settled graph writes nothing.
	symRun := "acme.semsource.sys.golang.function.q-go-Run"
	symOther := "acme.semsource.sys.golang.function.q-go-Other"
	g := []gtypes.EntityState{
		codeNode(symFile, semsourceast.TypeFile, "q.go", symFolder, "", symRun, symOther),
		codeNode(symRun, semsourceast.TypeFunction, "q.go", symFile, ""),
		codeNode(symOther, semsourceast.TypeFunction, "q.go", symFile, ""),
	}
	pass := func(stat func(string) bool) ([]message.Triple, []string) {
		toMark, toClear, _ := decideLifecycleActions(g, graph.LifecycleReasonPathMissing, stat)
		g = applyPass(g, toMark, toClear)
		return toMark, toClear
	}

	// 1. q.go deleted.
	toMark, toClear := pass(statMissing)
	assertMarkedExactly(t, toMark, graph.LifecycleReasonPathMissing, symFile, symRun, symOther)
	if len(toClear) != 0 {
		t.Errorf("deletion cleared %v", toClear)
	}

	// 2. q.go recreated with only Other: the file is republished without Run
	// in contains; its lifecycle group (path_missing) is not part of the
	// republish, so the pass clears it.
	g[0] = codeNode(symFile, semsourceast.TypeFile, "q.go", symFolder, graph.LifecycleReasonPathMissing, symOther)
	toMark, toClear = pass(statPresent)
	assertMarkedExactly(t, toMark, graph.LifecycleReasonSymbolRemoved, symRun)
	assertClearedExactly(t, toClear, symFile, symOther)
	toMark, toClear = pass(statPresent)
	assertNoActions(t, toMark, toClear, "repeat pass after recreation")

	// 3. q.go deleted again.
	toMark, toClear = pass(statMissing)
	assertMarkedExactly(t, toMark, graph.LifecycleReasonPathMissing, symFile, symRun, symOther)
	if len(toClear) != 0 {
		t.Errorf("second deletion cleared %v", toClear)
	}
	toMark, toClear = pass(statMissing)
	assertNoActions(t, toMark, toClear, "repeat pass after the second deletion")
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestDecideRequest_ObservedDeleteNamesTheReasonInEitherOrder(t *testing.T) {
	// Review rounds 2 and 3, finding 3 / 2: q.go is deleted while a sibling's
	// edit pass (path_missing, no observed path) runs too. Whichever pass runs
	// first, and however the delete spells q.go, q.go's entities end with
	// file_deleted; missing files the delete did not name end with
	// path_missing from any prior state (old.go marked path_missing, other.go
	// unmarked with a symbol_removed function); the live sibling is left
	// alone; a directory delete covers only its own subtree.
	const (
		qFile, qRun   = "acme.semsource.sys.golang.file.q-go", "acme.semsource.sys.golang.function.q-go-Run"
		sFile, sSib   = "acme.semsource.sys.golang.file.s-go", "acme.semsource.sys.golang.function.s-go-Sib"
		oldFile, oldF = "acme.semsource.sys.golang.file.old-go", "acme.semsource.sys.golang.function.old-go-Old"
		dirX, abX     = "acme.semsource.sys.golang.function.d-x-go-X", "acme.semsource.sys.golang.function.dx-go-X"
		otherFile     = "acme.semsource.sys.golang.file.other-go"
		otherF        = "acme.semsource.sys.golang.function.other-go-Gone"
	)
	initial := func() []gtypes.EntityState {
		return []gtypes.EntityState{
			codeNode(qFile, semsourceast.TypeFile, "q.go", symFolder, "", qRun),
			codeNode(qRun, semsourceast.TypeFunction, "q.go", qFile, ""),
			codeNode(sFile, semsourceast.TypeFile, "s.go", symFolder, "", sSib),
			codeNode(sSib, semsourceast.TypeFunction, "s.go", sFile, ""),
			codeNode(oldFile, semsourceast.TypeFile, "old.go", symFolder, graph.LifecycleReasonPathMissing, oldF),
			codeNode(oldF, semsourceast.TypeFunction, "old.go", oldFile, graph.LifecycleReasonPathMissing),
			codeNode(otherFile, semsourceast.TypeFile, "other.go", symFolder, ""),
			codeNode(otherF, semsourceast.TypeFunction, "other.go", otherFile, graph.LifecycleReasonSymbolRemoved),
		}
	}
	missing := map[string]bool{"q.go": true, "old.go": true, "other.go": true}
	stat := func(p string) bool { return !missing[p] }
	editPass := graph.LifecycleRunRequest{Reason: graph.LifecycleReasonPathMissing}
	deletePass := graph.LifecycleRunRequest{Reason: graph.LifecycleReasonFileDeleted, Deleted: []string{"q.go"}}
	dotDelete := graph.LifecycleRunRequest{Reason: graph.LifecycleReasonFileDeleted, Deleted: []string{"./q.go"}}

	for name, order := range map[string][]graph.LifecycleRunRequest{
		"edit pass first":           {editPass, deletePass},
		"delete pass first":         {deletePass, editPass},
		"edit pass first, ./q.go":   {editPass, dotDelete},
		"delete pass first, ./q.go": {dotDelete, editPass},
		"delete pass alone":         {deletePass},
	} {
		t.Run(name, func(t *testing.T) {
			g := initial()
			for _, req := range order {
				toMark, toClear, _ := decideRequest(g, req, stat)
				g = applyPass(g, toMark, toClear)
			}
			for id, want := range map[string]string{
				qFile: graph.LifecycleReasonFileDeleted, qRun: graph.LifecycleReasonFileDeleted,
				oldFile: graph.LifecycleReasonPathMissing, oldF: graph.LifecycleReasonPathMissing,
				otherFile: graph.LifecycleReasonPathMissing, otherF: graph.LifecycleReasonPathMissing,
				sFile: "", sSib: "",
			} {
				if got := staleReason(byIDs(g, id)[0].Triples); got != want {
					t.Errorf("%s = %q, want %q", id, got, want)
				}
			}
			toMark, toClear, _ := decideRequest(g, deletePass, stat)
			assertNoActions(t, toMark, toClear, "a repeat delete pass")
		})
	}

	t.Run("merged paths", func(t *testing.T) {
		// A merged request names two deleted paths: both are relabelled,
		// old.go, missing but not named, is not.
		g := initial()
		g = applyPass(g, func() []message.Triple { m, _, _ := decideRequest(g, editPass, stat); return m }(), nil)
		missing["s.go"] = true
		defer delete(missing, "s.go")
		g = applyPass(g, func() []message.Triple { m, _, _ := decideRequest(g, editPass, stat); return m }(), nil)
		merged := graph.LifecycleRunRequest{Reason: graph.LifecycleReasonFileDeleted, Deleted: []string{"q.go", "s.go"}}
		toMark, _, _ := decideRequest(g, merged, stat)
		assertMarks(t, toMark, map[string]string{
			qFile: graph.LifecycleReasonFileDeleted, qRun: graph.LifecycleReasonFileDeleted,
			sFile: graph.LifecycleReasonFileDeleted, sSib: graph.LifecycleReasonFileDeleted,
		})
	})

	t.Run("directory", func(t *testing.T) {
		g := []gtypes.EntityState{
			codeNode(dirX, semsourceast.TypeFunction, "d/x.go", "", graph.LifecycleReasonPathMissing),
			codeNode(abX, semsourceast.TypeFunction, "dx.go", "", graph.LifecycleReasonPathMissing),
		}
		gone := func(string) bool { return false }
		toMark, _, _ := decideRequest(g, graph.LifecycleRunRequest{Reason: graph.LifecycleReasonFileDeleted, Deleted: []string{"d"}}, gone)
		assertMarks(t, toMark, map[string]string{dirX: graph.LifecycleReasonFileDeleted})
	})
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestDecideRequest_OneObservationPerPath(t *testing.T) {
	// Review round 3, finding 3: a file replaced or removed while a pass runs
	// must not be seen present for one decision and missing for another. The
	// oracle flips on every call; each path is asked once, and no entity is
	// both marked and cleared.
	g := []gtypes.EntityState{
		codeNode(symFile, semsourceast.TypeFile, "q.go", symFolder, graph.LifecycleReasonPathMissing, symA),
		codeNode(symA, semsourceast.TypeFunction, "q.go", symFile, graph.LifecycleReasonPathMissing),
		codeNode(symB, semsourceast.TypeFunction, "b.go", "", graph.LifecycleReasonPathMissing),
	}
	for _, first := range []bool{true, false} {
		calls := map[string]int{}
		next := first
		flip := func(p string) bool {
			calls[p]++
			v := next
			next = !next
			return v
		}
		req := graph.LifecycleRunRequest{Reason: graph.LifecycleReasonFileDeleted, Deleted: []string{"q.go", "b.go"}}
		toMark, toClear, _ := decideRequest(g, req, flip)
		for p, n := range calls {
			if n != 1 {
				t.Errorf("first=%v: %s stat-ed %d times, want 1", first, p, n)
			}
		}
		cleared := map[string]bool{}
		for _, id := range toClear {
			cleared[id] = true
		}
		for _, tr := range toMark {
			if cleared[tr.Subject] {
				t.Errorf("first=%v: %s both marked %v and cleared", first, tr.Subject, tr.Object)
			}
		}
	}
}

// spec: entity-staleness / A symbol removed from a file that still exists goes stale
func TestDecideRequest_ObservedDeleteMatchesMediaAndConfigPaths(t *testing.T) {
	// Graph-event specialist on 7122a24: a media presence key carries its
	// mark and a config path is absolute, so a named delete must compare them
	// root-relative, unmarked or already path_missing. A config file outside
	// the root never matches.
	const (
		media, cfg, doc, outside = "acme.semsource.sys.media.image.a", "acme.semsource.sys.config.file.gomod",
			"acme.semsource.sys.web.doc.readme", "acme.semsource.sys.config.file.other"
	)
	node := func(id, pred, path, marker string) gtypes.EntityState {
		tr := []message.Triple{{Subject: id, Predicate: pred, Object: path}}
		if marker != "" {
			tr = append(tr, message.Triple{Subject: id, Predicate: source.EntityLifecycleStale, Object: marker})
		}
		return gtypes.EntityState{ID: id, Triples: tr}
	}
	gone := func(string) bool { return false }
	req := graph.LifecycleRunRequest{Reason: graph.LifecycleReasonFileDeleted, RootPath: "/repo",
		Deleted: []string{"img/a.png", "go.mod", "README.md", "elsewhere/go.mod"}}
	for _, prior := range []string{"", graph.LifecycleReasonPathMissing} {
		g := []gtypes.EntityState{
			node(media, source.MediaFilePath, "img/a.png", prior),
			node(cfg, source.ConfigFilePath, "/repo/go.mod", prior),
			node(doc, source.DocFilePath, "README.md", prior),
			node(outside, source.ConfigFilePath, "/elsewhere/go.mod", ""),
		}
		toMark, _, _ := decideRequest(g, req, gone)
		assertMarks(t, toMark, map[string]string{
			media: graph.LifecycleReasonFileDeleted, cfg: graph.LifecycleReasonFileDeleted,
			doc: graph.LifecycleReasonFileDeleted, outside: graph.LifecycleReasonPathMissing,
		})
	}
}
