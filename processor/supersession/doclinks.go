package supersession

import (
	"bytes"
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
// recv is set for `(*T).M`, whose qualifier must be a Go receiver.
type mentionRef struct {
	name  string
	quals []string
	recv  bool
	path  string
}

func (r mentionRef) empty() bool { return r.name == "" && r.path == "" }

// lookupKeys are the names byName is asked for to confirm r: the identifier,
// or the basename of the path (D3 as amended on PR #631).
func (r mentionRef) lookupKeys() []string {
	switch {
	case r.name != "":
		return []string{r.name}
	case r.path != "":
		return []string{path.Base(r.path)}
	}
	return nil
}

// parseMention reads one recorded mention (D2, D3 as amended on PR #631). A
// mention spelled identifierPrefix and an identifier form names a symbol:
// `Name`, `Name()`, `a.b.Name`, `T.M` or `(*T).M`. Any other mention of no
// identifier form (./Start, pkg/x.go, a file named `Start`) is an explicit
// path. A bare identifier form was recorded before that spelling, from a code
// span or a link alike: its origin is unknown, so it names nothing until the
// passage is republished.
func parseMention(m string) mentionRef {
	if inner, ok := strings.CutPrefix(m, identifierPrefix); ok {
		ref, _ := parseIdentifier(inner)
		return ref
	}
	if _, ok := parseIdentifier(m); ok {
		return mentionRef{}
	}
	return parsePath(m)
}

// identifierPrefix starts a recorded identifier mention; the doc source
// writes the same spelling.
const identifierPrefix = "id//"

// parseIdentifier reads an identifier form, or reports that m is none.
func parseIdentifier(m string) (mentionRef, bool) {
	ident, _ := strings.CutSuffix(m, "()")
	if rest, ok := strings.CutPrefix(ident, "(*"); ok {
		if typ, name, ok := strings.Cut(rest, ")."); ok && identPart.MatchString(typ) && identPart.MatchString(name) {
			return mentionRef{name: name, quals: []string{typ}, recv: true}, true
		}
	}
	parts := strings.Split(ident, ".")
	if strings.Contains(m, "/") || slices.ContainsFunc(parts, func(p string) bool { return !identPart.MatchString(p) }) {
		return mentionRef{}, false
	}
	quals := slices.Clone(parts[:len(parts)-1])
	slices.Reverse(quals)
	return mentionRef{name: parts[len(parts)-1], quals: quals}, true
}

// parsePath reads a mention naming a file or folder under the root.
func parsePath(m string) mentionRef {
	p := path.Clean(strings.TrimSuffix(m, "/"))
	if p == "." || p == ".." || strings.HasPrefix(p, "../") || strings.HasPrefix(p, "/") {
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
	// indexed keys each (path or name, ID) pair already indexed.
	indexed map[string]bool
	stale   map[string]bool
	// exact holds the revision of every entity read exactly this attempt; gone
	// the IDs such a read found deleted.
	exact map[string]uint64
	gone  map[string]bool
	// listed is the attempt's own enumeration, against which recovered
	// entities are counted; budget is how many more it may hold.
	listed map[string]bool
	budget int
	// replies holds each confirmed lookup key's reply; changes counts the
	// additions and exact reads that can change a resolution.
	replies map[string]*lookupReply
	changes int
	// staleCode is set once the attempt observes a stale code entity, in the
	// listing or in an exact read; it triggers the holder lookup (D5).
	staleCode bool
}

// checkEvery returns ctx's error on every 1024th step of a scan, from the
// first, so Stop interrupts a scan over a large authority.
func checkEvery(ctx context.Context, i int) error {
	if i&1023 == 0 {
		return ctx.Err()
	}
	return nil
}

func newLinkGraph(ctx context.Context, entities []gtypes.EntityState, applied map[string]bool, budget int) (*linkGraph, error) {
	g := &linkGraph{
		byID: map[string]*gtypes.EntityState{}, byName: map[string][]string{}, byPath: map[string][]string{}, indexed: map[string]bool{},
		stale: applied, exact: map[string]uint64{}, gone: map[string]bool{}, listed: map[string]bool{},
		budget: budget, replies: map[string]*lookupReply{},
	}
	for i := range entities {
		if err := checkEvery(ctx, i); err != nil {
			return nil, err
		}
		g.listed[entities[i].ID] = true
		g.put(&entities[i])
	}
	return g, nil
}

// put adds or replaces an entity's state and indexes it by its title or path.
// An old index entry left by a replaced state is harmless: match re-reads the
// title and path from the current state.
func (g *linkGraph) put(e *gtypes.EntityState) {
	g.byID[e.ID] = e
	kind := tripleString(e.Triples, semsourceast.CodeType)
	if kind != "" && g.isStale(e) {
		g.staleCode = true
	}
	switch semsourceast.CodeEntityType(kind) {
	case "", semsourceast.TypeRepo:
	case semsourceast.TypeFile, semsourceast.TypeFolder:
		if p := tripleString(e.Triples, semsourceast.CodePath); p != "" && !g.indexed[p+"\x00"+e.ID] {
			g.indexed[p+"\x00"+e.ID] = true
			g.byPath[p] = append(g.byPath[p], e.ID)
		}
	default:
		if n := tripleString(e.Triples, semsourceast.DcTitle); n != "" && !g.indexed["\x00"+n+"\x00"+e.ID] {
			g.indexed["\x00"+n+"\x00"+e.ID] = true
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

// readExact reads id once per attempt and replaces its state in g. An entity
// the attempt did not list counts against the enumeration budget once the
// read finds it; an ID it does not find is remembered and costs nothing (D3).
func (g *linkGraph) readExact(ctx context.Context, mut lifecycleMutator, id string) error {
	if _, ok := g.exact[id]; ok || g.gone[id] {
		return nil
	}
	exact, err := mut.ReadAuthoritative(ctx, id)
	if isEntityNotFound(err) {
		g.gone[id] = true
		g.changes++
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", id, err)
	}
	if !g.listed[id] {
		if g.budget <= 0 {
			return errLinkBudget
		}
		g.budget--
		g.listed[id] = true
	}
	g.exact[id] = exact.KVRevision
	g.put(exact.Entity)
	g.changes++
	return nil
}

// match judges one candidate (D3). A file or folder matches a path equal to
// its own. Any other code entity matches a name equal to its title when every
// written qualifier, right to left, equals the candidate's next scope (see
// scopes); `(*T).M`, Go syntax, needs a Go method whose first scope is its
// receiver.
func (g *linkGraph) match(id string, ref mentionRef) verdict {
	e, ok := g.byID[id]
	if !ok || g.gone[id] || g.isStale(e) {
		return noMatch
	}
	switch semsourceast.CodeEntityType(tripleString(e.Triples, semsourceast.CodeType)) {
	case "", semsourceast.TypeRepo:
		return noMatch
	case semsourceast.TypeFile, semsourceast.TypeFolder:
		return boolVerdict(ref.path != "" && tripleString(e.Triples, semsourceast.CodePath) == ref.path)
	}
	if ref.name == "" || tripleString(e.Triples, semsourceast.DcTitle) != ref.name ||
		(ref.recv && tripleString(e.Triples, semsourceast.CodeLanguage) != goLanguage) {
		return noMatch
	}
	scopes, unknownAt, viaReceiver, _ := g.scopes(e)
	for i, q := range ref.quals {
		if i == unknownAt {
			return mayMatch
		}
		if i >= len(scopes) || scopes[i] != q || (i == 0 && ref.recv && !viaReceiver) {
			return noMatch
		}
	}
	return isMatch
}

// scopes returns a symbol's scope names, innermost first: its enclosing types
// (a Go method's receiver, otherwise a type it belongs to), then its package,
// one scope per dotted segment, read from the symbol or else from the file it
// belongs to, then the directories of its path from the innermost out, less
// those the package already named. unknownAt is the index at which an
// enclosing entity was not in the pass, or -1; viaReceiver reports that the
// first scope is a receiver; walked are the entities the scopes were read from.
func (g *linkGraph) scopes(e *gtypes.EntityState) (scopes []string, unknownAt int, viaReceiver bool, walked []string) {
	seen := map[string]bool{e.ID: true}
	var file *gtypes.EntityState
	for cur := e; ; {
		parent := tripleString(cur.Triples, semsourceast.CodeReceiver)
		fromReceiver := parent != "" && cur == e
		if parent == "" {
			parent = tripleString(cur.Triples, semsourceast.CodeBelongsTo)
		}
		if parent == "" || seen[parent] {
			break
		}
		seen[parent] = true
		walked = append(walked, parent)
		p, ok := g.byID[parent]
		if !ok || g.gone[parent] {
			return scopes, len(scopes), viaReceiver, walked
		}
		kind := semsourceast.CodeEntityType(tripleString(p.Triples, semsourceast.CodeType))
		if kind == semsourceast.TypeFile {
			file = p
		}
		if kind == "" || kind == semsourceast.TypeFile || kind == semsourceast.TypeFolder ||
			kind == semsourceast.TypeRepo || kind == semsourceast.TypePackage {
			break
		}
		if len(scopes) == 0 {
			viaReceiver = fromReceiver
		}
		scopes = append(scopes, tripleString(p.Triples, semsourceast.DcTitle))
		cur = p
	}
	pkgName := tripleString(e.Triples, semsourceast.CodePackage)
	if pkgName == "" && file != nil {
		pkgName = tripleString(file.Triples, semsourceast.CodePackage)
	}
	var pkg []string
	if pkgName != "" {
		pkg = strings.Split(pkgName, ".")
		slices.Reverse(pkg)
		scopes = append(scopes, pkg...)
	}
	filePath := tripleString(e.Triples, semsourceast.CodePath)
	dirs := strings.Split(path.Dir(filePath), "/")
	slices.Reverse(dirs)
	// A Python module path names the file itself first (pkg.sub.mod for
	// pkg/sub/mod.py); the directories line up with the segments after it.
	off := 0
	if stem := strings.TrimSuffix(path.Base(filePath), path.Ext(filePath)); len(pkg) > 1 && pkg[0] == stem && len(dirs) > 0 && dirs[0] == pkg[1] {
		off = 1
	}
	skip := 0 // the package's own directories were matched as the package
	for skip < len(dirs) && skip+off < len(pkg) && dirs[skip] == pkg[skip+off] {
		skip++
	}
	for _, d := range dirs[skip:] {
		if d != "." && d != "" {
			scopes = append(scopes, d)
		}
	}
	return scopes, -1, viaReceiver, walked
}

// goLanguage is code.artifact.language for Go code.
const goLanguage = "golang"

// scopeEntities are the entities a candidate's qualifiers are judged on: the
// candidate's file, receiver and enclosing types.
func (g *linkGraph) scopeEntities(id string) []string {
	e := g.byID[id]
	if e == nil || g.gone[id] {
		return nil
	}
	_, _, _, walked := g.scopes(e)
	return walked
}

// errLinkBudget refuses an attempt whose exact reads would hold more entities
// than max_entities, as a longer listing is refused (review round 1, finding 6).
var errLinkBudget = errors.New("lifecycle enumeration truncated at max_entities")

func boolVerdict(b bool) verdict {
	if b {
		return isMatch
	}
	return noMatch
}

// candidates are the entities g holds under ref's name, its path, and every
// confirmed lookup of ref's keys. A long collection stops on cancellation.
func (g *linkGraph) candidates(ctx context.Context, ref mentionRef) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	step := 0
	add := func(ids []string) error {
		for _, id := range ids {
			if err := checkEvery(ctx, step); err != nil {
				return err
			}
			step++
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		return nil
	}
	lists := [][]string{g.byName[ref.name], g.byPath[ref.path]}
	for _, k := range ref.lookupKeys() {
		if r := g.replies[k]; r != nil {
			lists = append(lists, r.ids)
		}
	}
	for _, ids := range lists {
		if err := add(ids); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// resolve returns the one entity ref links to (D3): the only match in the
// passage's own entity-ID system, or, with no candidate there, the only match
// in the authority. A mayMatch counts as a candidate but never links. local
// is how many candidates the passage's system holds: two or more decide the
// mention as ambiguous whatever else a lookup finds.
func (g *linkGraph) resolve(ctx context.Context, ref mentionRef, system string) (target string, local int, err error) {
	var localMatch, allMatch []string
	localMay, allMay := 0, 0
	ids, err := g.candidates(ctx, ref)
	if err != nil {
		return "", 0, err
	}
	for i, id := range ids {
		if err := checkEvery(ctx, i); err != nil {
			return "", 0, err
		}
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
		return localMatch[0], local, nil
	case local == 0 && len(allMatch) == 1 && allMay == 0:
		return allMatch[0], local, nil
	}
	return "", local, nil
}

// confirmed reports whether ref's resolution rests on exact reads and complete
// lookups: every key looked up, every candidate read exactly, and the index
// showing every candidate that matches (D3; review round 1, finding 1).
func (g *linkGraph) confirmed(ctx context.Context, ref mentionRef) (bool, error) {
	for _, k := range ref.lookupKeys() {
		if g.replies[k] == nil {
			return false, nil
		}
	}
	ids, err := g.candidates(ctx, ref)
	if err != nil {
		return false, err
	}
	for i, id := range ids {
		if err := checkEvery(ctx, i); err != nil {
			return false, err
		}
		for _, x := range append([]string{id}, g.scopeEntities(id)...) {
			if _, ok := g.exact[x]; !ok && !g.gone[x] {
				return false, nil
			}
		}
	}
	return true, nil
}

// desiredLinks is the set of targets a passage's mentions resolve to; a stale
// passage has none (D5). With confirmedOnly, a mention links only when its
// resolution is confirmed.
func (g *linkGraph) desiredLinks(ctx context.Context, e *gtypes.EntityState, confirmedOnly bool) ([]string, error) {
	if g.isStale(e) {
		return nil, nil
	}
	system := entityIDSystem(e.ID)
	var out []string
	for _, m := range tripleStrings(e.Triples, source.DocMention) {
		ref := parseMention(m)
		if ref.empty() {
			continue
		}
		if confirmedOnly {
			ok, err := g.confirmed(ctx, ref)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		t, _, err := g.resolve(ctx, ref, system)
		if err != nil {
			return nil, err
		}
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	slices.Sort(out)
	return out, nil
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

// lookupReply is one complete, ready byName reply: the IDs it names, exactly
// as cased, and the revision it reflects.
type lookupReply struct {
	ids     []string
	indexed uint64
}

// linkLookup reads the graph index for the linker.
type linkLookup interface {
	lookup(ctx context.Context, name string, minRevision uint64) (*lookupReply, error)
	linked(ctx context.Context, minRevision uint64) ([]string, error)
}

// linkInput is what one attempt hands the linker: every entity it judged, the
// markers it applied (true marked, false cleared), the ENTITY_STATES head read
// before its listing (or the error reading it), and how many more entities the
// enumeration budget allows.
type linkInput struct {
	entities []gtypes.EntityState
	applied  map[string]bool
	head     uint64
	headErr  error
	budget   int
}

// linkAfterMarkers runs the linker only when every marker write of the
// attempt succeeded (failures is nil): links follow the markers the attempt
// applied (D5), and a failed attempt is re-run or reported, so the next
// successful one links. Otherwise it returns the attempt's outcome unchanged.
func (c *Component) linkAfterMarkers(ctx context.Context, look linkLookup, mut lifecycleMutator, in linkInput, conflictOnly bool, failures error) (bool, error) {
	if failures != nil {
		return conflictOnly, failures
	}
	// The attempt's own marker writes are newer than the head it read before
	// listing, and a passage they touched would restart the attempt. A head
	// read now is no lower, so it still covers every entity the listing could
	// omit (D3).
	if len(in.applied) > 0 && in.headErr == nil {
		in.head, in.headErr = c.entityStatesHead(ctx)
	}
	return c.reconcileDocLinks(ctx, look, mut, in)
}

// reconcileDocLinks links the mentions of every passage the attempt holds
// (D1). The lifecycle pass calls it only once every marker write of the attempt
// succeeded, since links follow the markers the attempt applied (D5).
//
// It decides before it writes. A passage whose links differ from what the
// pass's entities resolve to is read exactly, and each of its mentions that
// its own system does not already hold two candidates for is confirmed: byName
// is asked, at no lower revision than the head read before the listing, for
// each key, and every candidate the listing or the reply names is read
// exactly. Confirmation can find a competitor that changes another passage's
// resolution, so the passages are judged again until no confirmation changes
// anything; then each changed passage's links group is reconciled to its
// confirmed links, fenced at its read revision. When the attempt marked a code
// entity stale, every passage holding a link is found through the index, so a
// link to a newly stale target is removed even when the listing omitted its
// passage.
//
// A failed read or lookup writes nothing for the passages that needed it and
// is returned, joined, as the pass's failure; conflictOnly reports that every
// failure is a revision_mismatch refusal, or an index not yet at the asked
// revision, which re-runs the pass.
func (c *Component) reconcileDocLinks(ctx context.Context, look linkLookup, mut lifecycleMutator, in linkInput) (conflictOnly bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	g, err := newLinkGraph(ctx, in.entities, in.applied, in.budget)
	if err != nil {
		return false, err
	}
	written := 0
	defer func() {
		if written > 0 || err != nil {
			c.logger.Info("doc links reconciled", "passages_relinked", written, "error", err)
		}
	}()
	l := &linker{c: c, look: look, mut: mut, g: g, in: in,
		prefix: c.authority.Org + "." + c.authority.Platform + ".", failed: map[string]error{}}
	passages, err := l.passages(ctx)
	if err != nil {
		return false, err
	}
	changed, err := l.decide(ctx, passages)
	if err != nil {
		// A holder listing behind the head re-runs the pass, as a lookup
		// does, and so does a passage newer than the attempt's head.
		return isIndexBehind(err) || errors.Is(err, errFloorRaised), err
	}
	for _, id := range changed {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if l.failed[id] != nil {
			continue
		}
		if err := l.write(ctx, id); err != nil {
			l.failed[id] = err
			continue
		}
		written++
	}
	return l.result()
}

// linker holds one attempt's linking state.
type linker struct {
	c      *Component
	look   linkLookup
	mut    lifecycleMutator
	g      *linkGraph
	in     linkInput
	prefix string
	// failed records, per passage, why it is not written; passage the exact
	// state and revision each changed passage was read at.
	failed  map[string]error
	passage map[string]*gtypes.ExactEntity
	// holdersListed records that the attempt's one holder lookup ran.
	holdersListed bool
}

// passages returns the IDs of the entities the attempt holds that hold
// mentions or links.
func (l *linker) passages(ctx context.Context) ([]string, error) {
	var ids []string
	for i := range l.in.entities {
		if err := checkEvery(ctx, i); err != nil {
			return nil, err
		}
		e := &l.in.entities[i]
		if hasPredicate(e.Triples, source.DocMention) || hasPredicate(e.Triples, source.DocLinkMentions) {
			ids = append(ids, e.ID)
		}
	}
	return ids, nil
}

// holders lists, once per attempt and only once it has observed stale code
// (in the listing, a marker it applied, or an exact read), every holder of a
// link the index names, and returns those the attempt did not hold, read
// exactly (D5). A link to stale code goes even from a holder the listing
// omitted, and because the trigger is the stale code the attempt observes, a
// cleanup a failed attempt or request left is redone. An empty holder array
// finishes the cleanup.
func (l *linker) holders(ctx context.Context, scheduled []string) ([]string, error) {
	if !l.g.staleCode || l.holdersListed {
		return nil, nil
	}
	l.holdersListed = true
	if l.in.headErr != nil {
		return nil, fmt.Errorf("read the entity-state head: %w", l.in.headErr)
	}
	holders, err := l.look.linked(ctx, l.in.head)
	if err != nil {
		return nil, fmt.Errorf("list linked passages: %w", err)
	}
	// A holder already scheduled is decided anyway; any other is scheduled,
	// reusing an exact read the attempt made of it, as a candidate perhaps.
	isScheduled := make(map[string]bool, len(scheduled))
	for _, id := range scheduled {
		isScheduled[id] = true
	}
	var ids []string
	for _, id := range holders {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if isScheduled[id] || !strings.HasPrefix(id, l.prefix) {
			continue
		}
		if err := l.g.readExact(ctx, l.mut, id); err != nil {
			return nil, err
		}
		if !l.g.gone[id] {
			ids = append(ids, id)
		}
	}
	l.g.changes++
	return ids, nil
}

// decide confirms every passage whose links would change until a round of
// confirmation changes nothing, and returns those passages, sorted. A budget
// overrun, a passage newer than the attempt's head, a failed holder lookup or
// cancellation is returned; any other failure is recorded against its passage.
// The holder lookup runs at the start of the round after the attempt first
// observes stale code, and the passages it recovers are decided with the rest.
func (l *linker) decide(ctx context.Context, passages []string) ([]string, error) {
	l.passage = map[string]*gtypes.ExactEntity{}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		recovered, err := l.holders(ctx, passages)
		if err != nil {
			return nil, err
		}
		passages = append(passages, recovered...)
		before := l.g.changes
		var changed []string
		for _, id := range passages {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			e := l.state(id)
			if e == nil {
				continue
			}
			desired, err := l.g.desiredLinks(ctx, e, false)
			if err != nil {
				return nil, err // cancellation, through the unchanged exit too
			}
			if slices.Equal(desired, currentLinks(e.Triples)) {
				continue
			}
			changed = append(changed, id)
			if l.failed[id] != nil {
				continue
			}
			// Lookups and reads are memoized, so confirming a passage again
			// costs only what a competitor found since has added.
			if err := l.confirmPassage(ctx, id); err != nil {
				if errors.Is(err, errLinkBudget) || errors.Is(err, errFloorRaised) || ctx.Err() != nil {
					return nil, err
				}
				l.failed[id] = err
			}
		}
		if l.g.changes == before {
			slices.Sort(changed)
			return changed, nil
		}
	}
}

// state is a passage's latest known state: its exact read, else its listing.
func (l *linker) state(id string) *gtypes.EntityState {
	if x := l.passage[id]; x != nil {
		return x.Entity
	}
	return l.g.byID[id]
}

// confirmPassage reads a passage exactly, once, and confirms each of its
// mentions.
func (l *linker) confirmPassage(ctx context.Context, id string) error {
	exact := l.passage[id]
	if exact == nil {
		var err error
		exact, err = l.mut.ReadAuthoritative(ctx, id)
		if isEntityNotFound(err) {
			l.failed[id] = errPassageGone
			return nil
		}
		if err != nil {
			return fmt.Errorf("read passage %s for links: %w", id, err)
		}
		// A passage written after the attempt's head needs lookups and reads
		// that cover it; the attempt's are older, so the pass starts again
		// from a head that does (D3).
		if l.in.headErr != nil {
			return fmt.Errorf("read the entity-state head: %w", l.in.headErr)
		}
		if exact.KVRevision > l.in.head {
			return fmt.Errorf("passage %s at revision %d, attempt head %d: %w", id, exact.KVRevision, l.in.head, errFloorRaised)
		}
		l.passage[id] = exact
		l.g.changes++
	}
	if l.g.isStale(exact.Entity) {
		return nil
	}
	// Every mention is confirmed, the ambiguous ones too: a removal rests on
	// the complete lookup and exact scopes as an addition does.
	for _, m := range tripleStrings(exact.Entity.Triples, source.DocMention) {
		ref := parseMention(m)
		if ref.empty() {
			continue
		}
		if err := l.confirm(ctx, ref); err != nil {
			return fmt.Errorf("confirm mention %q of %s: %w", m, id, err)
		}
	}
	return nil
}

var errPassageGone = errors.New("passage deleted")

// errFloorRaised ends an attempt that read a passage newer than its head; the
// pass re-runs from a fresh head, dropping every reply, read and decision.
var errFloorRaised = errors.New("passage newer than the attempt's head")

// confirm looks up each of ref's keys and reads every candidate exactly. The
// index must show each candidate that matches: one it leaves out was written
// after the revision it reflects, or the index disagrees with the entity, and
// either way uniqueness is not established.
func (l *linker) confirm(ctx context.Context, ref mentionRef) error {
	if l.in.headErr != nil {
		return fmt.Errorf("read the entity-state head: %w", l.in.headErr)
	}
	for _, k := range ref.lookupKeys() {
		// Every passage the attempt decides is at or below its head, the floor
		// every lookup is asked at, so a reply serves them all (D3).
		if l.g.replies[k] != nil {
			continue
		}
		reply, err := l.look.lookup(ctx, k, l.in.head)
		if err != nil {
			return err
		}
		var ids []string
		for _, id := range reply.ids {
			if strings.HasPrefix(id, l.prefix) {
				ids = append(ids, id)
			}
		}
		reply.ids = ids
		l.g.replies[k] = reply
		l.g.changes++
	}
	// Qualifiers are judged on exact state: a read can reveal another
	// enclosing entity, so read until no read adds one (D3).
	for before := -1; before != l.g.changes; {
		before = l.g.changes
		ids, err := l.g.candidates(ctx, ref)
		if err != nil {
			return err
		}
		for i, id := range ids {
			if err := checkEvery(ctx, i); err != nil {
				return err
			}
			for _, x := range append([]string{id}, l.g.scopeEntities(id)...) {
				if err := l.g.readExact(ctx, l.mut, x); err != nil {
					return err
				}
			}
		}
	}
	ids, err := l.g.candidates(ctx, ref)
	if err != nil {
		return err
	}
	for i, id := range ids {
		if err := checkEvery(ctx, i); err != nil {
			return err
		}
		if l.g.match(id, ref) == noMatch || l.inReplies(id, ref) {
			continue
		}
		if l.g.exact[id] > l.minIndexed(ref) {
			return errs.ClassifiedCode(errs.ErrorTransient, gtypes.ErrorCodeRevisionNotReached,
				fmt.Errorf("candidate %s at revision %d is newer than the index", id, l.g.exact[id]))
		}
		return fmt.Errorf("index lookup does not show candidate %s", id)
	}
	return nil
}

func (l *linker) inReplies(id string, ref mentionRef) bool {
	for _, k := range ref.lookupKeys() {
		if slices.Contains(l.g.replies[k].ids, id) {
			return true
		}
	}
	return false
}

func (l *linker) minIndexed(ref mentionRef) uint64 {
	var low uint64
	for i, k := range ref.lookupKeys() {
		if r := l.g.replies[k].indexed; i == 0 || r < low {
			low = r
		}
	}
	return low
}

// write reconciles one changed passage's links group to its confirmed links,
// fenced at the revision decide read it at.
func (l *linker) write(ctx context.Context, id string) error {
	exact := l.passage[id]
	if exact == nil {
		return fmt.Errorf("passage %s was not read", id)
	}
	// A changed passage is written only on complete evidence: a mention left
	// unconfirmed would read as no link and erase one (D3).
	if !l.g.isStale(exact.Entity) {
		for _, m := range tripleStrings(exact.Entity.Triples, source.DocMention) {
			ref := parseMention(m)
			if ref.empty() {
				continue
			}
			ok, err := l.g.confirmed(ctx, ref)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("links of %s: mention %q is not confirmed", id, m)
			}
		}
	}
	desired, err := l.g.desiredLinks(ctx, exact.Entity, true)
	if err != nil {
		return err
	}
	if slices.Equal(desired, currentLinks(exact.Entity.Triples)) {
		return nil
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
	_, err = l.mut.Reconcile(ctx, projection.ReconcileMutation{
		Contract:         graph.SourceEntityContract().Name,
		Group:            graph.GroupLinks,
		EntityID:         id,
		ExpectedRevision: exact.KVRevision,
		Desired:          triples,
		Metadata:         projection.MutationMetadata{Source: lifecycleEdgeSource, Timestamp: now},
	})
	if isEntityNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reconcile links of %s: %w", id, err)
	}
	return nil
}

// result joins the recorded failures, sorted by passage.
func (l *linker) result() (conflictOnly bool, err error) {
	conflictOnly = true
	ids := make([]string, 0, len(l.failed))
	for id, e := range l.failed {
		if !errors.Is(e, errPassageGone) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		err = errors.Join(err, l.failed[id])
		conflictOnly = conflictOnly && (isRevisionMismatch(l.failed[id]) || isIndexBehind(l.failed[id]))
	}
	return conflictOnly, err
}

func hasPredicate(triples []message.Triple, predicate string) bool {
	return slices.ContainsFunc(triples, func(t message.Triple) bool { return t.Predicate == predicate })
}

// lookup asks the graph index, with byName and no result limit, for every
// entity titled name, exactly as cased: a symbol by its identifier, a file or
// folder by its basename (D3 as amended on PR #631). The reply must be ready
// at minRevision and complete: a refusal, a malformed reply, an unreadable
// index row or a damaged entity left out is an error, never a shorter list.
func (p prefixQuerier) lookup(ctx context.Context, name string, minRevision uint64) (*lookupReply, error) {
	req := struct {
		Name string `json:"name"`
		gtypes.MinRevisionField
	}{Name: name, MinRevisionField: gtypes.MinRevisionField{MinRevision: minRevision}}
	var resp gtypes.QueryResponse[gtypes.NameData]
	if err := p.request(ctx, byNameSubject, req, &resp, "matches"); err != nil {
		return nil, err
	}
	if err := completeReply(resp.IndexedRevision, minRevision, resp.Data.UnreadableRecords, resp.DamagedEntities); err != nil {
		return nil, err
	}
	reply := &lookupReply{indexed: resp.IndexedRevision}
	for _, m := range resp.Data.Matches {
		if m.EntityID == "" || m.MatchedName == "" {
			return nil, fmt.Errorf("byName reply for %q holds a row naming no entity", name)
		}
		if m.ExactCase {
			reply.ids = append(reply.ids, m.EntityID)
		}
	}
	return reply, nil
}

// linked lists, complete and ready at minRevision, every entity holding a
// doc.link.mentions edge. The index lists a predicate's holders from its keys,
// without reading entities.
func (p prefixQuerier) linked(ctx context.Context, minRevision uint64) ([]string, error) {
	req := gtypes.PredicateRequest{Predicate: source.DocLinkMentions}
	req.MinRevision = minRevision
	var resp gtypes.QueryResponse[gtypes.PredicateData]
	if err := p.request(ctx, predicateSubject, req, &resp, "entities"); err != nil {
		return nil, err
	}
	if err := completeReply(resp.IndexedRevision, minRevision, resp.Data.UnreadableRecords, resp.DamagedEntities); err != nil {
		return nil, err
	}
	if slices.Contains(resp.Data.Entities, "") {
		return nil, errors.New("predicate reply holds an empty entity ID")
	}
	return resp.Data.Entities, nil
}

// request sends one enveloped query and decodes its reply, refusing a reply
// that names no producer or whose data lacks the result array the verb always
// sends (a null is no answer).
func (p prefixQuerier) request(ctx context.Context, subject string, req, resp any, field string) error {
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	raw, err := p.client.RequestClassified(ctx, subject, data, lookupTimeout)
	if err != nil {
		return fmt.Errorf("%s: %w", subject, err)
	}
	var envelope struct {
		Data     map[string]json.RawMessage `json:"data"`
		Producer string                     `json:"producer"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return fmt.Errorf("decode %s reply: %w", subject, err)
	}
	if v := bytes.TrimSpace(envelope.Data[field]); !bytes.HasPrefix(v, []byte("[")) || envelope.Producer == "" {
		return fmt.Errorf("%s reply is not a complete answer: %s", subject, truncate(raw, 200))
	}
	if err := json.Unmarshal(raw, resp); err != nil {
		return fmt.Errorf("decode %s reply: %w", subject, err)
	}
	return nil
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n]) + "..."
	}
	return string(b)
}

// isIndexBehind reports graph-index's refusal of a lookup whose min_revision
// it has not indexed yet, or before its initial build completes
// (index_not_ready), or a candidate newer than a reply. The index never
// waits, so a re-run asks again.
func isIndexBehind(err error) bool {
	var ce *errs.ClassifiedError
	return errors.As(err, &ce) && (ce.Code == gtypes.ErrorCodeRevisionNotReached || ce.Code == gtypes.ErrorCodeIndexNotReady)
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

// entityStatesHead returns the latest revision committed to ENTITY_STATES, so
// an index lookup can be asked to reflect everything that existed when the
// pass began listing. graph.query.prefix reports no revision of its own.
func (c *Component) entityStatesHead(ctx context.Context) (uint64, error) {
	if c.entityHead != nil {
		return c.entityHead(ctx)
	}
	if c.client == nil {
		return 0, errors.New("no NATS client")
	}
	js, err := c.client.JetStream()
	if err != nil {
		return 0, err
	}
	stream, err := js.Stream(ctx, "KV_"+gtypes.BucketEntityStates)
	if err != nil {
		return 0, err
	}
	info, err := stream.Info(ctx)
	if err != nil {
		return 0, err
	}
	return info.State.LastSeq, nil
}
