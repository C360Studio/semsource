package supersession

import (
	"context"
	"fmt"
	"slices"
	"strings"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semsource/entityid"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// maxConfirmReads bounds the exact reads one version diff makes to confirm its
// added and removed entries; entries past it are reported unconfirmed.
const maxConfirmReads = defaultMaxDiffSymbols

// goDomain is the ID domain segment the Go parser writes.
const goDomain = "golang"

// exactReader is the exact-ID read (graph-ingest's entity verb, a direct
// ENTITY_STATES get) the version diff confirms one-sided entries with.
type exactReader interface {
	ReadAuthoritative(context.Context, string) (*gtypes.ExactEntity, error)
}

// diffEntities projects the enumerated entities, confirms the one-sided
// entries by exact read, and diffs the two versions. It returns the response
// without bodies or readiness, and the pairs for body hydration; nil pairs
// mean the response is the missing-version answer.
func diffEntities(ctx context.Context, r exactReader, entities []gtypes.EntityState, req VersionDiffRequest, note string, budget int) (VersionDiffResponse, map[string]sidePair) {
	cands := make([]candidate, 0, len(entities))
	for i := range entities {
		if cand, ok := candidateFromEntity(entities[i]); ok && cand.project == req.Project {
			cands = append(cands, cand)
		}
	}
	resp := VersionDiffResponse{Project: req.Project, From: req.From, To: req.To, Note: note}

	if r != nil {
		var unconfirmed int
		cands, unconfirmed = confirmOneSided(ctx, r, cands, req.Project, req.From, req.To, budget)
		if unconfirmed > 0 {
			resp.Note = appendNote(resp.Note, fmt.Sprintf(
				"%d added/removed entries unconfirmed (entity listing may omit overwritten entities); diff may be incomplete",
				unconfirmed))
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
// read, so it confirms the entry only where the correspondence key fixes that
// ID (absenceProvable). It returns the candidates and how many added/removed
// entries of the final diff remain unconfirmed: underivable, unprovable, failed
// or past the budget, or created by a recovered entity under another key.
//
// shortcut: absence is provable only for non-method Go symbols, and reads are
// sequential and capped at budget. Remove when SemEngine's prefix listing stops
// omitting overwritten keys (C360Studio/semengine#821); extend absenceProvable
// to another language once its parser is shown to build IDs from the key alone.
func confirmOneSided(ctx context.Context, r exactReader, cands []candidate, project, from, to string, budget int) ([]candidate, int) {
	changes, _, pairs := diffCandidates(cands, project, from, to)
	listed := make(map[string]bool, len(cands))
	for i := range cands {
		listed[cands[i].id] = true
	}
	confirmed := make(map[string]bool)
	var recovered []candidate
	reads := 0
	for _, ch := range changes {
		var present *candidate
		var other string
		switch ch.Status {
		case statusAdded:
			present, other = pairs[changeID(ch)].to, from
		case statusRemoved:
			present, other = pairs[changeID(ch)].from, to
		default:
			continue
		}
		id, ok := otherSideID(*present, other)
		if !ok || listed[id] || reads >= budget || ctx.Err() != nil {
			continue
		}
		reads++
		exact, err := r.ReadAuthoritative(ctx, id)
		switch {
		case isEntityNotFound(err):
			if absenceProvable(*present, id, other) {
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

// otherSideID is c's ID with its system segment rebuilt for version other.
// Code-symbol IDs carry ScopedSystemSlug(project, version) there; an ID that
// does not is not derived.
func otherSideID(c candidate, other string) (string, bool) {
	parts := strings.SplitN(c.id, ".", 6)
	if len(parts) != 6 || parts[2] != entityid.ScopedSystemSlug(c.project, c.version) {
		return "", false
	}
	parts[2] = entityid.ScopedSystemSlug(c.project, other)
	return strings.Join(parts, "."), true
}

// absenceProvable reports whether a miss at derived proves c has no
// counterpart at version other. The correspondence key omits scopes
// (receivers, classes, namespaces) and overload suffixes, so it fixes the
// other side's ID only for a Go symbol other than a method, which the Go parser
// builds from path, name and type alone (source/ast/golang/parser.go), and only
// when neither ID was shortened by entityid.Build: both c's ID and derived
// must equal the unshortened ID built from the key.
func absenceProvable(c candidate, derived, other string) bool {
	parts := strings.SplitN(c.id, ".", 6)
	if len(parts) != 6 || c.ctype == string(semsourceast.TypeMethod) {
		return false
	}
	instance := semsourceast.BuildInstanceID(c.path, c.name, semsourceast.CodeEntityType(c.ctype))
	return keyID(parts[0], parts[1], entityid.ScopedSystemSlug(c.project, c.version), c.ctype, instance) == c.id &&
		keyID(parts[0], parts[1], entityid.ScopedSystemSlug(c.project, other), c.ctype, instance) == derived
}

// keyID is the Go-symbol ID entityid.Build gives these parts, or "" when Build
// shortens it: a shortened instance can end below the cap (boundInstance trims
// separators before its hash), so only an exact unshortened match counts.
func keyID(org, platform, system, ctype, instance string) string {
	id := entityid.Build(org, platform, system, goDomain, ctype, instance)
	if id != strings.Join([]string{org, platform, system, goDomain, ctype, instance}, ".") {
		return ""
	}
	return id
}
