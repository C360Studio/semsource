package codecontext

import (
	"context"
	"errors"
	"slices"
	"strings"

	semgraph "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/graph/indexlookup"
	"github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/doclink"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// This file is the read side of doc-code-links: a doc link is hidden while
// either end is stale (D5), and doc_context lists the mentions of each passage
// that did not link (D4).

// linkVisibilityClient hides a doc.link.mentions edge, in both directions,
// while either of its ends carries a stale marker (D5). The lifecycle pass
// removes such links on its next successful run; until then the reader must
// not show a removed function as documented. Every other edge passes through.
type linkVisibilityClient struct {
	fusion.RetrievalClient
}

// unjudgedEnd stands in for the far end of a link whose ends could not be
// read. No entity has the empty ID, so Entity finds nothing for it and the
// engine leaves the ref out and marks the node's relations truncated, as it
// does for any edge whose target it cannot read.
const unjudgedEnd = ""

// Neighbors drops the link edges whose seed or far end is stale and keeps
// every other edge. A link whose ends could not be read cannot be judged: it
// is replaced by one unjudgedEnd edge, so the node says a ref was left out
// while its readable relations stay. An end the read did not find stays for
// the engine, which skips it as it skips any edge to a missing entity. An
// index that is not ready, or the context ending, fails the read, so the
// engine defers or ends the answer as it does for any relations read.
func (c linkVisibilityClient) Neighbors(ctx context.Context, id string, predicates []string, dir fusion.Direction) (fusion.Neighbors, error) {
	read, err := c.RetrievalClient.Neighbors(ctx, id, predicates, dir)
	if err != nil || (len(predicates) > 0 && !slices.Contains(predicates, source.DocLinkMentions)) {
		return read, err
	}
	ends := []string{id}
	for _, e := range read.Edges {
		if e.Predicate == source.DocLinkMentions && !slices.Contains(ends, e.Target) {
			ends = append(ends, e.Target)
		}
	}
	if len(ends) == 1 {
		return read, nil
	}
	stale, unjudged, err := judgeEnds(ctx, c.RetrievalClient, ends)
	if err != nil {
		return fusion.Neighbors{}, err
	}
	kept := read.Edges[:0:0]
	for _, e := range read.Edges {
		switch {
		case e.Predicate != source.DocLinkMentions:
			kept = append(kept, e)
		case unjudged[id] || unjudged[e.Target]:
			kept = append(kept, fusion.Edge{Predicate: e.Predicate, Target: unjudgedEnd})
		case !stale[id] && !stale[e.Target]:
			kept = append(kept, e)
		}
	}
	read.Edges = kept
	return read, nil
}

// Entity finds nothing for unjudgedEnd without asking the graph.
func (c linkVisibilityClient) Entity(ctx context.Context, id string) (*fusion.Entity, error) {
	if id == unjudgedEnd {
		return nil, nil
	}
	return c.RetrievalClient.Entity(ctx, id)
}

// judgeEnds reads ids in batches and reports which carry a stale marker and
// which could not be read. The first id, the seed, is unjudged unless found;
// another id the read did not find is neither. A failed batch leaves its ids
// unjudged, unless the index is not ready or the context ended, which is
// returned.
func judgeEnds(ctx context.Context, g fusion.RetrievalClient, ids []string) (stale, unjudged map[string]bool, err error) {
	stale, unjudged = make(map[string]bool, len(ids)), make(map[string]bool)
	for i := 0; i < len(ids); i += hydrateBatchSize {
		batch := ids[i:min(i+hydrateBatchSize, len(ids))]
		h, err := g.Entities(ctx, batch)
		if err != nil {
			if ctx.Err() != nil || isIndexNotReady(err) {
				return nil, nil, err
			}
			for _, id := range batch {
				unjudged[id] = true
			}
			continue
		}
		for _, u := range h.Unhydrated {
			if u.Reason != fusion.UnhydratedNotFound || u.Handle == ids[0] {
				unjudged[u.Handle] = true
			}
		}
		for _, e := range h.Entities {
			stale[e.ID] = isStale(e.Triples)
		}
	}
	return stale, unjudged, nil
}

func isIndexNotReady(err error) bool {
	var ce *errs.ClassifiedError
	return errors.As(err, &ce) && ce.Code == semgraph.ErrorCodeIndexNotReady
}

func isStale(triples []message.Triple) bool {
	return slices.ContainsFunc(triples, func(t message.Triple) bool { return t.Predicate == source.EntityLifecycleStale })
}

// crossDomainLens formats an entity of the other domain with that domain's own
// lens (D6). The engine formats a relation's far entity with the seed's lens,
// and a doc link crosses domains: a code seed must show a passage's path and
// section, a passage seed a symbol's path and lines. An entity is the other
// domain's when it carries that domain's path and not the seed lens's own.
type crossDomainLens struct {
	fusion.Lens
	other   fusion.Lens
	foreign func(*fusion.Entity) bool
}

// Location implements fusion.Lens.
func (l crossDomainLens) Location(e *fusion.Entity) fusion.Locator {
	if l.foreign(e) {
		return l.other.Location(e)
	}
	return l.Lens.Location(e)
}

// isDocEntity reports a document or passage: a doc path and no code path.
func isDocEntity(e *fusion.Entity) bool {
	return e.First(ast.CodePath) == "" && e.First(source.DocFilePath) != ""
}

// isCodeEntity reports a code entity: a code path and no doc path.
func isCodeEntity(e *fusion.Entity) bool {
	return e.First(source.DocFilePath) == "" && e.First(ast.CodePath) != ""
}

// unlinkedMentions is one passage's mentions that did not link (D4). Complete
// is false when a mention's lookup or a read it needed was incomplete: that
// mention is then neither linked nor listed.
type unlinkedMentions struct {
	Mentions []string `json:"mentions"`
	Complete bool     `json:"complete"`
}

// maxMentionCandidates bounds the entities one lookup key may name before the
// mention is reported incomplete rather than judged.
//
// shortcut: a name with more same-titled entities than this (a common method
// name across a large authority) is reported incomplete, not judged; upgrade if
// doc answers show such mentions as incomplete in practice.
const maxMentionCandidates = 500

// nameIndex is what the unlinked-mentions check asks of graph-index: the
// ENTITY_STATES head, and a complete byName lookup ready at a revision.
type nameIndex struct {
	index indexlookup.Requester
	head  func(context.Context) (uint64, error)
}

// listUnlinkedMentions reports, for each node of resp that records mentions,
// the mentions that did not link (D4). Each mention is judged by the D3
// matcher, as the lifecycle pass judges it: over byName lookups complete and
// ready at the ENTITY_STATES head read after the passages, and exact reads. It
// is linked only when its one target is in the links the passage holds, read
// exactly with the passage, and neither end is stale: the passage's own links
// are the full set, before any relation cap and whatever the edge index holds.
// prefix keeps candidates inside the authority ("" keeps all). A recoverable
// read or lookup failure marks the node's list incomplete; the context ending
// is returned, so the request's own deadline or cancellation ends the answer.
func listUnlinkedMentions(ctx context.Context, g fusion.RetrievalClient, idx nameIndex, prefix string, resp fusion.Response) (map[string]*unlinkedMentions, error) {
	m := &mentionMatcher{g: g, idx: idx, prefix: prefix, known: map[string][]message.Triple{}, missing: map[string]bool{},
		failed: map[string]bool{}, keys: map[string][]string{}, badKeys: map[string]bool{}}
	var handles []string
	for _, n := range resp.Nodes {
		if n.Handle != "" {
			handles = append(handles, n.Handle)
		}
	}
	if len(handles) == 0 {
		return nil, nil
	}
	if err := m.read(ctx, handles); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		for _, h := range handles {
			m.failed[h] = true
		}
	}
	// The head is read after the passages, so it covers each one's revision:
	// a lookup ready at it reflects every entity the passage could name.
	if idx.head != nil && idx.index != nil {
		var err error
		m.head, err = idx.head(ctx)
		m.headOK = err == nil
	}
	out := make(map[string]*unlinkedMentions)
	for _, n := range resp.Nodes {
		if n.Handle == "" {
			continue
		}
		u := m.passage(ctx, n)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if u != nil {
			out[n.Handle] = u
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// mentionMatcher memoizes one reply's lookups and reads, and implements
// doclink.Graph over the entities it has read.
type mentionMatcher struct {
	g      fusion.RetrievalClient
	idx    nameIndex
	prefix string
	// head is the ENTITY_STATES revision every lookup must reflect; headOK
	// says it was read.
	head   uint64
	headOK bool
	// known holds read entities; missing the IDs a read did not find; failed
	// the IDs whose read faulted.
	known   map[string][]message.Triple
	missing map[string]bool
	failed  map[string]bool
	// keys holds each complete lookup's candidates; badKeys the incomplete ones.
	keys    map[string][]string
	badKeys map[string]bool
}

// Entity implements doclink.Graph.
func (m *mentionMatcher) Entity(id string) ([]message.Triple, bool) {
	t, ok := m.known[id]
	return t, ok
}

// Stale implements doclink.Graph.
func (m *mentionMatcher) Stale(_ string, triples []message.Triple) bool { return isStale(triples) }

// passage judges one node's mentions, read beforehand, or returns nil for a
// node recording none. A passage whose re-read failed could not be judged and
// says so; no other kind records mentions.
func (m *mentionMatcher) passage(ctx context.Context, n fusion.Node) *unlinkedMentions {
	id := n.Handle
	if m.failed[id] {
		if n.Kind == "passage" {
			return &unlinkedMentions{Mentions: []string{}, Complete: false}
		}
		return nil
	}
	triples := m.known[id]
	mentions := tripleStrings(triples, source.DocMention)
	if len(mentions) == 0 {
		return nil
	}
	u := &unlinkedMentions{Mentions: []string{}, Complete: true}
	var held []string
	if !isStale(triples) {
		held = tripleStrings(triples, source.DocLinkMentions)
	}
	system := doclink.System(id)
	for _, mention := range mentions {
		ref := doclink.ParseMention(mention)
		target := ""
		if !ref.Empty() {
			var ok bool
			if target, ok = m.resolve(ctx, ref, system); !ok {
				u.Complete = false
				continue
			}
		}
		// A resolved target is live (the matcher never resolves to a stale
		// entity), so a link the passage holds to it is visible.
		if target != "" && slices.Contains(held, target) {
			continue
		}
		// A retained bare mention and its id// spelling read the same.
		if shown := strings.TrimPrefix(mention, doclink.IdentifierPrefix); !slices.Contains(u.Mentions, shown) {
			u.Mentions = append(u.Mentions, shown)
		}
	}
	return u
}

// resolve judges ref (D3), reporting false when a lookup or a read it needed
// was incomplete.
func (m *mentionMatcher) resolve(ctx context.Context, ref doclink.Ref, system string) (string, bool) {
	var ids []string
	for _, k := range ref.LookupKeys() {
		cands, ok := m.lookup(ctx, k)
		if !ok {
			return "", false
		}
		for _, id := range cands {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	// Qualifiers are judged on exact state: a read can reveal another
	// enclosing entity, so read until no read adds one.
	for {
		var need []string
		for _, id := range ids {
			for _, x := range append([]string{id}, doclink.ScopeEntities(m, id)...) {
				if m.failed[x] {
					return "", false
				}
				if _, ok := m.known[x]; !ok && !m.missing[x] && !slices.Contains(need, x) {
					need = append(need, x)
				}
			}
		}
		if len(need) == 0 {
			break
		}
		if err := m.read(ctx, need); err != nil {
			return "", false
		}
	}
	target, _, err := doclink.Resolve(ctx, m, ids, ref, system)
	return target, err == nil
}

// lookup asks graph-index, through indexlookup.ByName, for every entity titled
// key, complete and ready at the head, and keeps those inside the authority.
// A refused, lagging or partial reply, one without its result array, or one
// naming more than maxMentionCandidates is incomplete.
func (m *mentionMatcher) lookup(ctx context.Context, key string) ([]string, bool) {
	if ids, ok := m.keys[key]; ok {
		return ids, true
	}
	if m.badKeys[key] || !m.headOK {
		return nil, false
	}
	found, _, err := indexlookup.ByName(ctx, m.idx.index, key, m.head)
	if err != nil {
		m.badKeys[key] = true
		return nil, false
	}
	ids := []string{}
	for _, id := range found {
		if strings.HasPrefix(id, m.prefix) {
			ids = append(ids, id)
		}
	}
	if len(ids) > maxMentionCandidates {
		m.badKeys[key] = true
		return nil, false
	}
	m.keys[key] = ids
	return ids, true
}

// read reads ids in batches into the matcher.
func (m *mentionMatcher) read(ctx context.Context, ids []string) error {
	for i := 0; i < len(ids); i += hydrateBatchSize {
		h, err := m.g.Entities(ctx, ids[i:min(i+hydrateBatchSize, len(ids))])
		if err != nil {
			return err
		}
		for _, e := range h.Entities {
			m.known[e.ID] = e.Triples
		}
		for _, u := range h.Unhydrated {
			if u.Reason == fusion.UnhydratedNotFound {
				m.missing[u.Handle] = true
			} else {
				m.failed[u.Handle] = true
			}
		}
	}
	return nil
}

// tripleStrings returns every string object of predicate, in order.
func tripleStrings(triples []message.Triple, predicate string) []string {
	var out []string
	for _, t := range triples {
		if t.Predicate == predicate {
			if s, ok := t.Object.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}
