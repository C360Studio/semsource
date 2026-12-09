package codecontext

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/fusion"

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

// Neighbors drops the link edges whose seed or far end is stale. An end whose
// read fails cannot be judged, so the read fails and the engine reports the
// direction as left out; an end the read did not find stays for the engine,
// which skips it as it skips any edge to a missing entity.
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
	stale, err := staleEnds(ctx, c.RetrievalClient, ends)
	if err != nil {
		return fusion.Neighbors{}, fmt.Errorf("judge doc links of %s: %w", id, err)
	}
	kept := read.Edges[:0:0]
	for _, e := range read.Edges {
		if e.Predicate == source.DocLinkMentions && (stale[id] || stale[e.Target]) {
			continue
		}
		kept = append(kept, e)
	}
	read.Edges = kept
	return read, nil
}

// staleEnds reads ids in batches and reports which carry a stale marker. The
// first id must be found; any other id the read did not find is not stale.
func staleEnds(ctx context.Context, g fusion.RetrievalClient, ids []string) (map[string]bool, error) {
	stale := make(map[string]bool, len(ids))
	for i := 0; i < len(ids); i += hydrateBatchSize {
		h, err := g.Entities(ctx, ids[i:min(i+hydrateBatchSize, len(ids))])
		if err != nil {
			return nil, err
		}
		for _, u := range h.Unhydrated {
			if u.Reason != fusion.UnhydratedNotFound || u.Handle == ids[0] {
				return nil, fmt.Errorf("read %s: %s", u.Handle, u.Reason)
			}
		}
		for _, e := range h.Entities {
			stale[e.ID] = isStale(e.Triples)
		}
	}
	return stale, nil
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
// is false when a mention's lookup, a read it needed, or the passage's link
// read was incomplete: that mention is then neither linked nor listed.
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

// listUnlinkedMentions reports, for each node of resp that records mentions,
// the mentions that did not link (D4). Each mention is judged by the D3
// matcher, as the lifecycle pass judges it, over complete byName lookups and
// exact reads; it is linked only when its one target has a visible link from
// the passage in the passage's full link set, read before any relation cap.
// prefix keeps candidates inside the authority ("" keeps all). A read failure
// marks the node's list incomplete and is never an error: the answer stands.
func listUnlinkedMentions(ctx context.Context, g fusion.RetrievalClient, prefix string, resp fusion.Response) map[string]*unlinkedMentions {
	m := &mentionMatcher{g: g, prefix: prefix, known: map[string][]message.Triple{}, missing: map[string]bool{},
		failed: map[string]bool{}, keys: map[string][]string{}, badKeys: map[string]bool{}}
	var handles []string
	for _, n := range resp.Nodes {
		if n.Handle != "" {
			handles = append(handles, n.Handle)
		}
	}
	if err := m.read(ctx, handles); err != nil {
		for _, h := range handles {
			m.failed[h] = true
		}
	}
	out := make(map[string]*unlinkedMentions)
	for _, n := range resp.Nodes {
		if n.Handle == "" {
			continue
		}
		if u := m.passage(ctx, n); u != nil {
			out[n.Handle] = u
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// mentionMatcher memoizes one reply's lookups and reads, and implements
// doclink.Graph over the entities it has read.
type mentionMatcher struct {
	g      fusion.RetrievalClient
	prefix string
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
	mentions := tripleStrings(m.known[id], source.DocMention)
	if len(mentions) == 0 {
		return nil
	}
	u := &unlinkedMentions{Mentions: []string{}, Complete: true}
	visible, edgesComplete := m.links(ctx, id)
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
		switch {
		case target != "" && visible[target]:
		case target != "" && !edgesComplete:
			u.Complete = false
		default:
			// A retained bare mention and its id// spelling read the same.
			if shown := strings.TrimPrefix(mention, doclink.IdentifierPrefix); !slices.Contains(u.Mentions, shown) {
				u.Mentions = append(u.Mentions, shown)
			}
		}
	}
	return u
}

// links reads a passage's visible link targets, uncapped, and whether the read
// was complete.
func (m *mentionMatcher) links(ctx context.Context, id string) (map[string]bool, bool) {
	read, err := m.g.Neighbors(ctx, id, []string{source.DocLinkMentions}, fusion.Outgoing)
	if err != nil {
		return nil, false
	}
	visible := make(map[string]bool, len(read.Edges))
	for _, e := range read.Edges {
		if e.Predicate == source.DocLinkMentions {
			visible[e.Target] = true
		}
	}
	return visible, read.DamagedEntities == 0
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

// lookup asks the name index for every entity titled key, without a limit,
// and keeps those inside the authority. A refused reply, one reporting damaged
// entities, or one naming more than maxMentionCandidates is incomplete.
//
// shortcut: the fusion client drops byName's and relationships' unreadable
// index-row counts, so a reply that skipped a corrupt row reads as complete
// here while the lifecycle pass refuses it; upgrade when fusion carries the
// count or if a corrupt name index is ever seen.
func (m *mentionMatcher) lookup(ctx context.Context, key string) ([]string, bool) {
	if ids, ok := m.keys[key]; ok {
		return ids, true
	}
	if m.badKeys[key] {
		return nil, false
	}
	res, err := m.g.Resolve(ctx, fusion.ResolveQuery{Query: key, Mode: fusion.ResolveModeSymbol})
	if err != nil || res.DamagedEntities > 0 {
		m.badKeys[key] = true
		return nil, false
	}
	ids := []string{}
	for _, s := range res.Seeds {
		if strings.HasPrefix(s.ID, m.prefix) {
			ids = append(ids, s.ID)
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
