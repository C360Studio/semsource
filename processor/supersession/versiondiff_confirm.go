package supersession

import (
	"context"
	"fmt"
	"slices"
	"strings"

	gtypes "github.com/c360studio/semengine/graph"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/c360studio/semsource/entityid"
)

// maxConfirmReads bounds the exact reads one version diff makes to confirm its
// added and removed entries; entries past it are reported unconfirmed.
const maxConfirmReads = defaultMaxDiffSymbols

// listingCaveat is the standing note on every listing-derived diff.
//
// shortcut: stated on every answer, because an entity the listing omits with
// no listed counterpart cannot be detected; remove when SemEngine's prefix
// listing stops omitting overwritten keys (C360Studio/semengine#821).
const listingCaveat = "entity listing may omit entities overwritten while it runs (C360Studio/semengine#821); diff may be incomplete"

// exactReader is the exact-ID read (graph-ingest's entity verb, a direct
// ENTITY_STATES get) the version diff confirms one-sided entries with.
type exactReader interface {
	ReadAuthoritative(context.Context, string) (*gtypes.ExactEntity, error)
}

// diffEntities projects the enumerated entities, confirms the one-sided
// entries by exact read, and diffs the two versions. It returns the response
// without bodies or readiness, and the pairs for body hydration; nil pairs
// mean the response is the missing-version answer.
func diffEntities(ctx context.Context, r exactReader, entities []gtypes.EntityState, req VersionDiffRequest, prefix, note string, budget int) (VersionDiffResponse, map[string]sidePair) {
	cands := make([]candidate, 0, len(entities))
	for i := range entities {
		if cand, ok := candidateFromEntity(entities[i]); ok && cand.project == req.Project {
			cands = append(cands, cand)
		}
	}
	// A symbol whose only entity the listing omitted leaves nothing to read
	// from, so every listing-derived diff carries this caveat (#510 ruling A).
	resp := VersionDiffResponse{Project: req.Project, From: req.From, To: req.To, Note: appendNote(note, listingCaveat)}

	if r != nil {
		var unconfirmed int
		cands, unconfirmed = confirmOneSided(ctx, r, cands, req.Project, req.From, req.To, prefix, budget)
		if unconfirmed > 0 {
			resp.Note = appendNote(resp.Note, fmt.Sprintf("%d added/removed entries unconfirmed by exact read", unconfirmed))
		}
	}

	var fromCount, toCount int
	for i := range cands {
		if cands[i].version == req.From {
			fromCount++
		}
		if cands[i].version == req.To {
			toCount++
		}
	}
	// A wholly-missing version is not a diff — say so, don't emit a giant
	// added/removed list that reads as a real changeset.
	if fromCount == 0 || toCount == 0 {
		resp.Note = appendNote(resp.Note, missingVersionNote(req, fromCount, toCount))
		resp.Changes = []Change{}
		return resp, nil
	}

	changes, counts, pairs := diffCandidates(cands, req.Project, req.From, req.To)
	resp.Counts = counts
	resp.Changes = changes
	return resp, pairs
}

// confirmOneSided reads, by exact ID, the other-side ID of each added or
// removed entry (#494). The prefix listing can leave out an entity overwritten
// while it runs; an exact read cannot. A hit is an entity the listing left out
// and joins the returned candidates. A miss proves absence only at the ID
// read, so it confirms the entry only where that is the ID the symbol would
// have (absenceProvable). It returns the candidates and how many added/removed
// entries of the final diff remain unconfirmed: underivable, unprovable, failed
// or past the budget, or created by a recovered entity under another key.
//
// shortcut: reads are sequential and capped at budget. Remove when SemEngine's
// prefix listing stops omitting overwritten keys (C360Studio/semengine#821).
func confirmOneSided(ctx context.Context, r exactReader, cands []candidate, project, from, to, prefix string, budget int) ([]candidate, int) {
	changes, _, pairs := diffCandidates(cands, project, from, to)
	listed := make(map[string]bool, len(cands))
	for i := range cands {
		listed[cands[i].id] = true
	}
	// The budget is spent in present-ID order: change order ties (a function
	// and a method of one name in one file), and map order must not pick
	// which of them gets the last read.
	type oneSided struct {
		present *candidate
		other   string
	}
	var targets []oneSided
	for _, ch := range changes {
		switch ch.Status {
		case statusAdded:
			targets = append(targets, oneSided{pairs[changeID(ch)].to, from})
		case statusRemoved:
			targets = append(targets, oneSided{pairs[changeID(ch)].from, to})
		}
	}
	slices.SortFunc(targets, func(a, b oneSided) int { return strings.Compare(a.present.id, b.present.id) })

	confirmed := make(map[string]bool)
	var recovered []candidate
	reads := 0
	for _, t := range targets {
		present, other := t.present, t.other
		id, ok := otherSideID(*present, other)
		if ok && !inPrefix(id, prefix) {
			// Outside the configured scope the diff covers nothing, so there is
			// nothing to omit: absent by configuration, never read.
			confirmed[present.id] = true
			continue
		}
		if !ok || listed[id] || reads >= budget || ctx.Err() != nil {
			continue
		}
		reads++
		exact, err := r.ReadAuthoritative(ctx, id)
		switch {
		case isEntityNotFound(err):
			if absenceProvable(*present, id) {
				confirmed[present.id] = true
			}
		case err != nil || exact == nil || exact.Entity == nil:
			// unconfirmed
		default:
			if c, ok := candidateFromEntity(*exact.Entity); ok && c.project == project && c.version == other {
				recovered = append(recovered, c)
				listed[c.id] = true
			}
		}
	}

	all := append(slices.Clone(cands), recovered...)
	final, _, finalPairs := diffCandidates(all, project, from, to)
	unconfirmed := 0
	for _, ch := range final {
		p := finalPairs[changeID(ch)]
		if (ch.Status == statusAdded && !confirmed[p.to.id]) || (ch.Status == statusRemoved && !confirmed[p.from.id]) {
			unconfirmed++
		}
	}
	return all, unconfirmed
}

// inPrefix applies the prefix listing's scope rule (prefixquery.go): an ID is
// in scope when the prefix is empty, equals it, or is a dot-descendant of it.
func inPrefix(id, prefix string) bool {
	boundary := strings.TrimSuffix(prefix, ".")
	return boundary == "" || id == boundary || strings.HasPrefix(id, boundary+".")
}

// otherSideID is c's ID with its system segment rebuilt for version other.
// Code-symbol IDs carry storedSystem(project, version) there; an ID that
// does not is not derived.
func otherSideID(c candidate, other string) (string, bool) {
	parts := strings.SplitN(c.id, ".", 6)
	if len(parts) != 6 || parts[2] != storedSystem(c.project, c.version) {
		return "", false
	}
	parts[2] = storedSystem(c.project, other)
	return strings.Join(parts, "."), true
}

// absenceProvable reports whether a miss at derived proves c has no counterpart:
// whether derived is the ID c's symbol would have there. It is when it fits the
// length limit and c's instance is cut no differently there. A shorter system
// leaves room for more text, which an instance ending in a hash may have lost.
func absenceProvable(c candidate, derived string) bool {
	return len(derived) <= semtypes.MaxEntityIDBytes &&
		(len(derived) >= len(c.id) || !entityid.EndsInHash(strings.SplitN(c.id, ".", 6)[5]))
}
