package supersession

import (
	"slices"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// passListing is one listing of the deployment, with the ENTITY_STATES head
// read before it (or the error reading it). A successful pass keeps it for the
// requests that were already waiting when it began (#733).
type passListing struct {
	entities []gtypes.EntityState
	head     uint64
	headErr  error
}

// record writes a successful pass's own writes into the listing, so the next
// pass judged from it sees what a listing of its own would show: the markers
// set and cleared, and each passage's replaced links, none included. A link
// left out here would hide from a later pass that marks its target stale: the
// linker reads a passage exactly only when its listed links are not the ones
// it wants.
func (l *passListing) record(toMark []message.Triple, toClear []string, links map[string][]message.Triple) {
	marks := make(map[string][]message.Triple, len(toMark)+len(toClear))
	for _, tr := range toMark {
		marks[tr.Subject] = []message.Triple{tr}
	}
	for _, id := range toClear {
		marks[id] = nil
	}
	if len(marks)+len(links) == 0 {
		return
	}
	for i := range l.entities {
		e := &l.entities[i]
		if marker, ok := marks[e.ID]; ok {
			e.Triples = replacePredicate(e.Triples, source.EntityLifecycleStale, marker)
		}
		if targets, ok := links[e.ID]; ok {
			e.Triples = replacePredicate(e.Triples, source.DocLinkMentions, targets)
		}
	}
}

// replacePredicate returns triples with every fact of predicate replaced by
// with. It copies, since other values may share the slice.
func replacePredicate(triples []message.Triple, predicate string, with []message.Triple) []message.Triple {
	kept := slices.DeleteFunc(slices.Clone(triples), func(t message.Triple) bool { return t.Predicate == predicate })
	return append(kept, with...)
}
