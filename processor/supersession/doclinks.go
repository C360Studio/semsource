package supersession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semsource/graph"
	semsourceast "github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// This file is the doc-to-code linker (doc-code-links D1, D3, D5). It runs in
// the lifecycle pass after the pass's markers are applied and is the only
// writer of doc.link.mentions: for each passage it links every mention to the
// one live code entity that mention names, and reconciles the passage's links
// group to that set, fenced at the revision it read the passage at.

const (
	byNameSubject    = "graph.query.byName"
	predicateSubject = "graph.query.predicate"
	lookupTimeout    = 30 * time.Second
)

var identPart = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_]*$`)

// mentionRef is what a mention can name: a symbol by its name and the
// qualifiers written before it, right to left, or a file or folder by path.
type mentionRef struct {
	name  string
	quals []string
	path  string
}

// parseMention reads one recorded mention. `Name`, `Name()`, `a.b.Name`,
// `T.M` and `(*T).M` name a symbol; a mention holding a slash, or one that is
// no identifier form, names a path.
//
// shortcut: a lone file name that is also an identifier form, such as
// `main.go`, is read as a qualified name only, so it never links to its file;
// read it as a path too when a doc asks for a root-level file by bare name.
func parseMention(m string) mentionRef {
	ident := strings.TrimSuffix(m, "()")
	if rest, ok := strings.CutPrefix(ident, "(*"); ok {
		if typ, name, ok := strings.Cut(rest, ")."); ok && identPart.MatchString(typ) && identPart.MatchString(name) {
			return mentionRef{name: name, quals: []string{typ}}
		}
	}
	parts := strings.Split(ident, ".")
	if !strings.Contains(m, "/") && !slices.ContainsFunc(parts, func(p string) bool { return !identPart.MatchString(p) }) {
		quals := slices.Clone(parts[:len(parts)-1])
		slices.Reverse(quals)
		return mentionRef{name: parts[len(parts)-1], quals: quals}
	}
	p := path.Clean(strings.TrimSuffix(m, "/"))
	if p == "." || strings.HasPrefix(p, "../") || strings.HasPrefix(p, "/") {
		return mentionRef{}
	}
	return mentionRef{path: p}
}

type verdict int

const (
	noMatch verdict = iota
	isMatch
	// mayMatch: a written qualifier could not be checked, because the entity
	// naming it is not in the pass. It counts against uniqueness and never links.
	mayMatch
)

// linkGraph is the code the pass knows: the listing, entities read exactly
// since, and the markers the pass applied (stale overrides a listed state).
type linkGraph struct {
	byID   map[string]*gtypes.EntityState
	byName map[string][]string
	byPath map[string][]string
	stale  map[string]bool
}

func newLinkGraph(entities []gtypes.EntityState, applied map[string]bool) *linkGraph {
	g := &linkGraph{byID: map[string]*gtypes.EntityState{}, byName: map[string][]string{}, byPath: map[string][]string{}, stale: applied}
	for i := range entities {
		g.add(&entities[i])
	}
	return g
}

func (g *linkGraph) add(e *gtypes.EntityState) {
	if _, ok := g.byID[e.ID]; ok {
		return
	}
	g.byID[e.ID] = e
	switch semsourceast.CodeEntityType(tripleString(e.Triples, semsourceast.CodeType)) {
	case "":
	case semsourceast.TypeFile, semsourceast.TypeFolder:
		if p := tripleString(e.Triples, semsourceast.CodePath); p != "" {
			g.byPath[p] = append(g.byPath[p], e.ID)
		}
	case semsourceast.TypeRepo:
	default:
		if n := tripleString(e.Triples, semsourceast.DcTitle); n != "" {
			g.byName[n] = append(g.byName[n], e.ID)
		}
	}
}

func (g *linkGraph) isStale(e *gtypes.EntityState) bool {
	if s, ok := g.stale[e.ID]; ok {
		return s
	}
	return isMarkedStale(e.Triples)
}

// match judges one candidate (D3). A path matches the file or folder with that
// path. A name matches an equal title when every written qualifier, right to
// left, equals the candidate's next scope: its enclosing types (a Go method's
// receiver, otherwise a type it belongs to), then its package, then the
// directories of its path from the innermost out, where a directory named as
// the package was already matched by it.
func (g *linkGraph) match(id string, ref mentionRef) verdict {
	e, ok := g.byID[id]
	if !ok || g.isStale(e) {
		return noMatch
	}
	if ref.path != "" {
		return boolVerdict(tripleString(e.Triples, semsourceast.CodePath) == ref.path)
	}
	if tripleString(e.Triples, semsourceast.DcTitle) != ref.name {
		return noMatch
	}
	scopes, unknownAt := g.scopes(e)
	for i, q := range ref.quals {
		if i == unknownAt {
			return mayMatch
		}
		if i >= len(scopes) || scopes[i] != q {
			return noMatch
		}
	}
	return isMatch
}

// scopes returns a symbol's scope names, innermost first. unknownAt is the
// index at which an enclosing entity was not in the pass, or -1.
func (g *linkGraph) scopes(e *gtypes.EntityState) (scopes []string, unknownAt int) {
	seen := map[string]bool{e.ID: true}
	for cur := e; ; {
		parent := tripleString(cur.Triples, semsourceast.CodeReceiver)
		if parent == "" {
			parent = tripleString(cur.Triples, semsourceast.CodeBelongsTo)
		}
		if parent == "" || seen[parent] {
			break
		}
		seen[parent] = true
		p, ok := g.byID[parent]
		if !ok {
			return scopes, len(scopes)
		}
		switch semsourceast.CodeEntityType(tripleString(p.Triples, semsourceast.CodeType)) {
		case "", semsourceast.TypeFile, semsourceast.TypeFolder, semsourceast.TypeRepo, semsourceast.TypePackage:
			parent = ""
		}
		if parent == "" {
			break
		}
		scopes = append(scopes, tripleString(p.Triples, semsourceast.DcTitle))
		cur = p
	}
	// A dotted package (Java's com.acme.foo) is one scope per segment, as a
	// mention writes it.
	var pkg []string
	if p := tripleString(e.Triples, semsourceast.CodePackage); p != "" {
		pkg = strings.Split(p, ".")
		slices.Reverse(pkg)
		scopes = append(scopes, pkg...)
	}
	dirs := strings.Split(path.Dir(tripleString(e.Triples, semsourceast.CodePath)), "/")
	slices.Reverse(dirs)
	skip := 0 // the package's own directories were matched as the package
	for skip < len(dirs) && skip < len(pkg) && dirs[skip] == pkg[skip] {
		skip++
	}
	for _, d := range dirs[skip:] {
		if d != "." && d != "" {
			scopes = append(scopes, d)
		}
	}
	return scopes, -1
}

func boolVerdict(b bool) verdict {
	if b {
		return isMatch
	}
	return noMatch
}

func (g *linkGraph) candidates(ref mentionRef) []string {
	if ref.path != "" {
		return g.byPath[ref.path]
	}
	return g.byName[ref.name]
}

// resolve returns the one entity ref links to (D3): the only match in the
// passage's own entity-ID system, or, with no candidate there, the only match
// in the authority. A mayMatch counts as a candidate but never links. local
// is how many candidates the passage's system holds: two or more decide the
// mention as ambiguous whatever else a lookup finds.
func (g *linkGraph) resolve(ref mentionRef, system string) (target string, local int) {
	var localMatch, allMatch []string
	localMay, allMay := 0, 0
	for _, id := range g.candidates(ref) {
		v := g.match(id, ref)
		if v == noMatch {
			continue
		}
		own := entityIDSystem(id) == system
		if v == mayMatch {
			allMay++
			if own {
				localMay++
			}
			continue
		}
		allMatch = append(allMatch, id)
		if own {
			localMatch = append(localMatch, id)
		}
	}
	local = len(localMatch) + localMay
	switch {
	case local > 0 && len(localMatch) == 1 && localMay == 0:
		return localMatch[0], local
	case local == 0 && len(allMatch) == 1 && allMay == 0:
		return allMatch[0], local
	}
	return "", local
}

// desiredLinks is the set of targets a passage's mentions resolve to; a stale
// passage has none (D5).
func (g *linkGraph) desiredLinks(e *gtypes.EntityState) []string {
	if g.isStale(e) {
		return nil
	}
	system := entityIDSystem(e.ID)
	var out []string
	for _, m := range tripleStrings(e.Triples, source.DocMention) {
		ref := parseMention(m)
		if ref.name == "" && ref.path == "" {
			continue
		}
		if t, _ := g.resolve(ref, system); t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return out
}

func currentLinks(triples []message.Triple) []string {
	out := tripleStrings(triples, source.DocLinkMentions)
	slices.Sort(out)
	return slices.Compact(out)
}

// tripleStrings returns every string object of predicate, in order.
func tripleStrings(triples []message.Triple, predicate string) []string {
	var out []string
	for i := range triples {
		if triples[i].Predicate == predicate {
			if s, ok := triples[i].Object.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// linkLookup confirms a candidate set against the graph index.
type linkLookup interface {
	lookup(ctx context.Context, ref mentionRef, minRevision uint64) ([]string, error)
}

// reconcileDocLinks links the mentions of every passage in the listing (D1).
// The lifecycle pass calls it only once every marker write of the attempt
// succeeded, since links follow the markers the attempt applied (D5): stale
// says which entities it marked (true) or cleared (false). A failed attempt is
// re-run or reported, and the next successful one links.
//
// A passage whose links already equal what the listing resolves is not
// written. Any other passage is read exactly and resolved again from that
// read, and each mention its own system does not already hold two candidates
// for is confirmed by a complete, ready index lookup (D3); an entity the
// lookup names that the listing omitted is read exactly and judged too
// (semengine#821). The links group is then reconciled fenced at the passage's
// read revision. A failed read, lookup or write writes nothing for that
// passage and is returned, joined, as the pass's failure; conflictOnly
// reports that every failure is a revision_mismatch refusal, or an index not
// yet at the passage's revision, which re-runs it: a passage whose marker this
// attempt cleared was written a moment before its lookup asks for it.
func (c *Component) reconcileDocLinks(ctx context.Context, look linkLookup, mut lifecycleMutator, entities []gtypes.EntityState, stale map[string]bool) (conflictOnly bool, err error) {
	g := newLinkGraph(entities, stale)
	written := 0
	defer func() {
		if written > 0 || err != nil {
			c.logger.Info("doc links reconciled", "passages_relinked", written, "error", err)
		}
	}()
	prefix := c.authority.Org + "." + c.authority.Platform + "."
	conflictOnly = true
	for i := range entities {
		e := &entities[i]
		if !hasPredicate(e.Triples, source.DocMention) && !hasPredicate(e.Triples, source.DocLinkMentions) {
			continue
		}
		if slices.Equal(g.desiredLinks(e), currentLinks(e.Triples)) {
			// Nothing to write, so nothing to confirm. A competing candidate
			// the listing omitted (semengine#821) is seen by a later pass.
			continue
		}
		if ctx.Err() != nil {
			return false, errors.Join(err, ctx.Err())
		}
		wrote, perr := c.relinkPassage(ctx, look, mut, g, e.ID, prefix)
		if perr != nil {
			err = errors.Join(err, perr)
			conflictOnly = conflictOnly && (isRevisionMismatch(perr) || isRevisionNotReached(perr))
			continue
		}
		if wrote {
			written++
		}
	}
	return conflictOnly, err
}

func (c *Component) relinkPassage(ctx context.Context, look linkLookup, mut lifecycleMutator, g *linkGraph, id, prefix string) (bool, error) {
	exact, err := mut.ReadAuthoritative(ctx, id)
	if isEntityNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read passage %s for links: %w", id, err)
	}
	passage := exact.Entity
	current := currentLinks(passage.Triples)
	if slices.Equal(g.desiredLinks(passage), current) {
		return false, nil
	}
	if !g.isStale(passage) {
		system := entityIDSystem(id)
		for _, m := range tripleStrings(passage.Triples, source.DocMention) {
			ref := parseMention(m)
			if ref.name == "" && ref.path == "" {
				continue
			}
			if _, local := g.resolve(ref, system); local >= 2 {
				continue // more candidates cannot make it unique
			}
			if err := c.confirmCandidates(ctx, look, mut, g, ref, exact.KVRevision, prefix); err != nil {
				return false, fmt.Errorf("confirm mention %q of %s: %w", m, id, err)
			}
		}
	}
	desired := g.desiredLinks(passage)
	if slices.Equal(desired, current) {
		return false, nil
	}
	now := time.Now()
	triples := make([]message.Triple, 0, len(desired))
	for _, t := range desired {
		triples = append(triples, message.Triple{
			Subject: id, Predicate: source.DocLinkMentions, Object: t,
			Datatype: message.EntityReferenceDatatype,
			Source:   lifecycleEdgeSource, Timestamp: now, Confidence: 1.0,
		})
	}
	_, err = mut.Reconcile(ctx, projection.ReconcileMutation{
		Contract:         graph.SourceEntityContract().Name,
		Group:            graph.GroupLinks,
		EntityID:         id,
		ExpectedRevision: exact.KVRevision,
		Desired:          triples,
		Metadata:         projection.MutationMetadata{Source: lifecycleEdgeSource, Timestamp: now},
	})
	if isEntityNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reconcile links of %s: %w", id, err)
	}
	return true, nil
}

// confirmCandidates adds to g every entity in the authority the index names
// for ref that g does not hold yet, read exactly.
func (c *Component) confirmCandidates(ctx context.Context, look linkLookup, mut lifecycleMutator, g *linkGraph, ref mentionRef, minRevision uint64, prefix string) error {
	ids, err := look.lookup(ctx, ref, minRevision)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, ok := g.byID[id]; ok || !strings.HasPrefix(id, prefix) {
			continue
		}
		exact, err := mut.ReadAuthoritative(ctx, id)
		if isEntityNotFound(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read candidate %s: %w", id, err)
		}
		g.add(exact.Entity)
	}
	return nil
}

func hasPredicate(triples []message.Triple, predicate string) bool {
	return slices.ContainsFunc(triples, func(t message.Triple) bool { return t.Predicate == predicate })
}

// lookup asks the graph index for every entity that could be ref's candidate:
// byName for a name, predicate with the path value for a path. The reply must
// be ready at minRevision and complete: a refusal, an unreadable index row or
// a damaged entity left out is an error, never a shorter list.
func (p prefixQuerier) lookup(ctx context.Context, ref mentionRef, minRevision uint64) ([]string, error) {
	if ref.path != "" {
		v := ref.path
		req := gtypes.PredicateRequest{Predicate: semsourceast.CodePath, Value: &v}
		req.MinRevision = minRevision
		var resp gtypes.QueryResponse[gtypes.PredicateData]
		if err := p.request(ctx, predicateSubject, req, &resp); err != nil {
			return nil, err
		}
		if err := completeReply(resp.IndexedRevision, minRevision, resp.Data.UnreadableRecords, resp.DamagedEntities); err != nil {
			return nil, err
		}
		return resp.Data.Entities, nil
	}
	req := struct {
		Name string `json:"name"`
		gtypes.MinRevisionField
	}{Name: ref.name, MinRevisionField: gtypes.MinRevisionField{MinRevision: minRevision}}
	var resp gtypes.QueryResponse[gtypes.NameData]
	if err := p.request(ctx, byNameSubject, req, &resp); err != nil {
		return nil, err
	}
	if err := completeReply(resp.IndexedRevision, minRevision, resp.Data.UnreadableRecords, resp.DamagedEntities); err != nil {
		return nil, err
	}
	var ids []string
	for _, m := range resp.Data.Matches {
		if m.ExactCase {
			ids = append(ids, m.EntityID)
		}
	}
	return ids, nil
}

func (p prefixQuerier) request(ctx context.Context, subject string, req, resp any) error {
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	raw, err := p.client.RequestClassified(ctx, subject, data, lookupTimeout)
	if err != nil {
		return fmt.Errorf("%s: %w", subject, err)
	}
	if err := json.Unmarshal(raw, resp); err != nil {
		return fmt.Errorf("decode %s reply: %w", subject, err)
	}
	return nil
}

// isRevisionNotReached reports graph-index's refusal of a lookup whose
// min_revision it has not indexed yet. It never waits, so a re-run asks again.
func isRevisionNotReached(err error) bool {
	var ce *errs.ClassifiedError
	return errors.As(err, &ce) && ce.Code == gtypes.ErrorCodeRevisionNotReached
}

func completeReply(indexed, minRevision uint64, unreadable, damaged int) error {
	switch {
	case indexed < minRevision:
		return fmt.Errorf("index lookup at revision %d is behind %d", indexed, minRevision)
	case unreadable > 0:
		return fmt.Errorf("index lookup left out %d unreadable records", unreadable)
	case damaged > 0:
		return fmt.Errorf("index lookup left out %d damaged entities", damaged)
	}
	return nil
}
