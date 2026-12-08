package supersession

import (
	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semsource/graph"
	semsourceast "github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// containment is a symbol's verdict from its declared parents (entity-staleness,
// symbol-removed-staleness D1/D2): the edges the pass reads decide it, with no
// timestamp, so a pass that runs while an edit is partly applied can be wrong
// and the next pass over the applied edit corrects it.
type containment int

const (
	// containmentUnknown: a parent is not in the pass, or the chain loops.
	// Neither marks nor clears.
	containmentUnknown containment = iota
	// containmentLive: every parent up to the file lists the child below it.
	containmentLive
	// containmentRemoved: a parent in the pass omits its declared child, so
	// that child and everything under it are gone.
	containmentRemoved
)

// containmentJudge answers containment for the symbols of one pass, from the
// entities that pass judges.
type containmentJudge struct {
	byID     map[string]*gtypes.EntityState
	verdicts map[string]containment
	visiting map[string]bool
}

func newContainmentJudge(entities []gtypes.EntityState) *containmentJudge {
	byID := make(map[string]*gtypes.EntityState, len(entities))
	for i := range entities {
		byID[entities[i].ID] = &entities[i]
	}
	return &containmentJudge{byID: byID, verdicts: make(map[string]containment), visiting: make(map[string]bool)}
}

// isCodeSymbol reports whether triples describe a code symbol the containment
// rule judges: an AST entity, not a file, folder or repo, with a declared
// parent. Files, folders and repos also declare parents (source/ast
// hierarchy.go) but keep the path rule; a C++ member declares none and so
// gives no evidence (D6).
func isCodeSymbol(triples []message.Triple) bool {
	switch semsourceast.CodeEntityType(tripleString(triples, semsourceast.CodeType)) {
	case "", semsourceast.TypeFile, semsourceast.TypeFolder, semsourceast.TypeRepo:
		return false
	}
	return tripleString(triples, semsourceast.CodePath) != "" && tripleString(triples, semsourceast.CodeBelongsTo) != ""
}

// judge appends a symbol's action to toMark or toClear (D1): a removed symbol
// takes symbol_removed, replacing a filesystem reason it carries; a live symbol
// that is marked is cleared; unknown leaves it as found. A marker is written
// only when it differs. The caller has already kept source_removed.
func (j *containmentJudge) judge(symbol gtypes.EntityState, toMark []message.Triple, toClear []string) ([]message.Triple, []string) {
	switch j.verdict(symbol.ID) {
	case containmentRemoved:
		if staleReason(symbol.Triples) != graph.LifecycleReasonSymbolRemoved {
			toMark = append(toMark, staleTriple(symbol.ID, graph.LifecycleReasonSymbolRemoved))
		}
	case containmentLive:
		if isMarkedStale(symbol.Triples) {
			toClear = append(toClear, symbol.ID)
		}
	}
	return toMark, toClear
}

// staleReason returns the reason an entity's marker carries, or "" when it
// carries none.
func staleReason(triples []message.Triple) string {
	for _, tr := range triples {
		if tr.Predicate == source.EntityLifecycleStale {
			return lifecycleReason(tr.Object)
		}
	}
	return ""
}

// verdict follows id's declared parent toward its file. The link to a parent
// in the pass that does not list id removes id; a link to the file that does
// list it makes id live; a link to another symbol takes that symbol's verdict.
// A parent missing from the pass, a parent that is neither a file nor a
// symbol, or a cycle gives unknown.
func (j *containmentJudge) verdict(id string) containment {
	if v, ok := j.verdicts[id]; ok {
		return v
	}
	if j.visiting[id] {
		return containmentUnknown
	}
	j.visiting[id] = true
	v := j.follow(id)
	delete(j.visiting, id)
	j.verdicts[id] = v
	return v
}

func (j *containmentJudge) follow(id string) containment {
	child := j.byID[id]
	if child == nil {
		return containmentUnknown
	}
	parent := j.byID[tripleString(child.Triples, semsourceast.CodeBelongsTo)]
	if parent == nil {
		return containmentUnknown
	}
	if !lists(parent.Triples, id) {
		return containmentRemoved
	}
	if semsourceast.CodeEntityType(tripleString(parent.Triples, semsourceast.CodeType)) == semsourceast.TypeFile {
		return containmentLive
	}
	if !isCodeSymbol(parent.Triples) {
		return containmentUnknown
	}
	return j.verdict(parent.ID)
}

// lists reports whether a parent's contains edges name child.
func lists(triples []message.Triple, child string) bool {
	for _, tr := range triples {
		if tr.Predicate == semsourceast.CodeContains {
			if id, ok := tr.Object.(string); ok && id == child {
				return true
			}
		}
	}
	return false
}
