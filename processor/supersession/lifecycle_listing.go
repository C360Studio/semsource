package supersession

import (
	"context"
	"fmt"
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
	// reused is set once a second pass takes it.
	reused bool
}

// takeListing returns the kept listing, which is then no longer kept, or lists
// the deployment. retry reports that the listing failed only transiently.
func (c *Component) takeListing(ctx context.Context, q *prefixQuerier) (l *passListing, retry bool, err error) {
	if l, c.shared = c.shared, nil; l != nil {
		l.reused = true
		return l, false, nil
	}
	c.lifecycle.beginListing()
	// The head bounds the linker's index lookups below the listing (D3).
	head, headErr := c.entityStatesHead(ctx)
	entities, truncated, err := q.queryPrefixAll(ctx, c.authority.Org+"."+c.authority.Platform, c.config.maxEntities())
	if err != nil {
		return nil, transientOnly(err), fmt.Errorf("enumerate entities: %w", err)
	}
	if truncated {
		return nil, false, fmt.Errorf("lifecycle enumeration truncated at max_entities")
	}
	return &passListing{entities: entities, head: head, headErr: headErr}, false, nil
}

// keepListing keeps the listing of a pass that succeeded, with what it wrote,
// while a waiting request can use it. One whose head is unknown is not kept.
func (c *Component) keepListing(l *passListing, toMark []message.Triple, toClear []string, links map[string][]message.Triple) {
	if l.headErr != nil || !c.lifecycle.anyListed() {
		return
	}
	l.record(toMark, toClear, links)
	c.shared = l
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
