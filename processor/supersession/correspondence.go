package supersession

import (
	"cmp"
	"slices"
	"strings"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semsource/entityid"
	semsourceast "github.com/c360studio/semsource/source/ast"
)

// candidate is the version-independent projection of a versioned code entity
// used for correspondence and ordering. It is derived purely from the entity's
// triples plus its ID (org is the intrinsic leading ID segment). Source and
// version come from the triples, never from the folded `system` segment.
type candidate struct {
	id      string
	org     string // entity ID segment[0] — intrinsic, never folded
	project string // code.artifact.project (version-independent source identity)
	version string // code.artifact.version (registered version/ref qualifier)

	// Version-independent identity facts the correspondence key is built from.
	path  string // code.artifact.path
	name  string // dc.terms.title
	ctype string // code.artifact.type
	pkg   string // code.artifact.package

	// bodyHash is the verbatim-body content hash and bodyHashKind names the
	// predicate it came from ("bodykey" for code.body.key's "code:<sha>", "hash"
	// for code.artifact.hash's bare digest, "" when absent). The kind is tracked
	// so change classification never compares hashes from different predicates —
	// their encodings differ, so a literal compare would fabricate a "changed".
	bodyHash     string
	bodyHashKind string

	// bodyStore / bodyKey address the offloaded verbatim body (code.body.store /
	// code.body.key) for hydration by the version-diff query. Both empty when the
	// entity has no offloaded body (its body is unavailable, not an error).
	bodyStore string
	bodyKey   string

	// indexedAt is the first-index timestamp (dc.terms.created), used as the
	// version-ordering tiebreak for non-semver versions (design D4).
	indexedAt time.Time
}

// corrKey is the correspondence grouping key. It scopes to a single source via
// (org, project) — so identical path/name across different sources never
// correspond (OQ3) — then keys the same logical symbol across versions via the
// version-independent identity facts. symbol tells same-named symbols of one
// file apart: it is the ID of one entity of the symbol (symbolsOf).
type corrKey struct {
	org, project, path, name, ctype, pkg string
	symbol                               string
}

func (c candidate) key() corrKey {
	return corrKey{
		org:     c.org,
		project: c.project,
		path:    c.path,
		name:    c.name,
		ctype:   c.ctype,
		pkg:     c.pkg,
	}
}

// candidateFromEntity projects an enumerated entity into a candidate. It returns
// (_, false) for entities that are not versioned code entities — those carrying
// no code.artifact.version triple cannot participate in cross-version
// correspondence and are skipped.
func candidateFromEntity(e gtypes.EntityState) (candidate, bool) {
	version := tripleString(e.Triples, semsourceast.CodeVersion)
	if version == "" {
		return candidate{}, false
	}
	hash, kind := bodyHashOf(e.Triples)
	c := candidate{
		id:           e.ID,
		org:          entityid.OrgFromID(e.ID),
		project:      tripleString(e.Triples, semsourceast.CodeProject),
		version:      version,
		path:         tripleString(e.Triples, semsourceast.CodePath),
		name:         tripleString(e.Triples, semsourceast.DcTitle),
		ctype:        tripleString(e.Triples, semsourceast.CodeType),
		pkg:          tripleString(e.Triples, semsourceast.CodePackage),
		bodyHash:     hash,
		bodyHashKind: kind,
		bodyStore:    tripleString(e.Triples, semsourceast.CodeBodyStore),
		bodyKey:      tripleString(e.Triples, semsourceast.CodeBodyKey),
		indexedAt:    indexedAtOf(e),
	}
	return c, true
}

// groupByCorrespondence buckets candidates by their correspondence key. Each
// bucket holds the same logical symbol across versions of one source: the
// version-independent facts are equal and so is the entity ID apart from its
// system segment. Grouping is hash-based, not pairwise (design D3).
func groupByCorrespondence(cands []candidate) map[corrKey][]candidate {
	named := make(map[corrKey][]candidate)
	for _, c := range cands {
		k := c.key()
		named[k] = append(named[k], c)
	}
	groups := make(map[corrKey][]candidate)
	for k, same := range named {
		symbols := symbolsOf(same)
		for _, c := range same {
			k.symbol = symbols[c.id]
			groups[k] = append(groups[k], c)
		}
	}
	return groups
}

// symbolsOf maps the ID of each same-named candidate to its symbol. Build cuts a
// long instance at a point that depends on the system's length, so IDs of one
// symbol can differ past the system too. Going from the longest system to the
// shortest, each ID is rebuilt as it would be stored under the systems already
// seen (entityid.UnderSystem) and looked up there.
//
// A symbol has at most one ID per version. All IDs of a version look for their
// whole text first; where two claim one counterpart, neither gets it.
func symbolsOf(same []candidate) map[string]string {
	type side struct{ version, symbol string }
	system := func(c candidate) string { return strings.SplitN(c.id+".....", ".", 6)[2] }
	ordered := slices.Clone(same)
	slices.SortFunc(ordered, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(len(system(b)), len(system(a))), strings.Compare(a.version, b.version), strings.Compare(a.id, b.id))
	})
	ordered = slices.CompactFunc(ordered, func(a, b candidate) bool { return a.id == b.id })

	symbols := make(map[string]string, len(ordered))
	taken := make(map[side]bool)
	var systems []string
	for len(ordered) > 0 {
		version := ordered[0].version
		end := slices.IndexFunc(ordered, func(c candidate) bool { return c.version != version })
		if end < 0 {
			end = len(ordered)
		}
		batch := ordered[:end]
		ordered = ordered[end:]

		for _, wantCut := range []bool{false, true} {
			claims := make(map[string][]string) // symbol -> the batch's IDs that claim it
			for _, c := range batch {
				if symbols[c.id] != "" {
					continue
				}
				for _, sys := range systems {
					id, cut := entityid.UnderSystem(c.id, c.name, sys)
					if wantCut {
						id = cut
					}
					if s := symbols[id]; s != "" && !taken[side{version, s}] {
						claims[s] = append(claims[s], c.id)
						break
					}
				}
			}
			for s, ids := range claims {
				taken[side{version, s}] = true
				if len(ids) == 1 {
					symbols[ids[0]] = s
				}
			}
		}
		for _, c := range batch {
			if symbols[c.id] == "" {
				symbols[c.id] = c.id
			}
			if s := system(c); !slices.Contains(systems, s) {
				systems = append(systems, s)
			}
		}
	}
	return symbols
}

// bodyHashOf returns the verbatim-body content hash and the predicate it came
// from ("bodykey" or "hash"), preferring code.body.key (the offloaded body's
// "code:<sha>") over code.artifact.hash (a bare digest). Returns ("", "") when
// the entity carries neither. The kind lets change classification refuse to
// compare hashes from different predicates, whose encodings are not comparable.
func bodyHashOf(triples []message.Triple) (hash, kind string) {
	if h := tripleString(triples, semsourceast.CodeBodyKey); h != "" {
		return h, "bodykey"
	}
	if h := tripleString(triples, semsourceast.CodeHash); h != "" {
		return h, "hash"
	}
	return "", ""
}

// indexedAtOf reads the first-index timestamp from dc.terms.created, falling
// back to the entity's UpdatedAt when the triple is missing or unparseable.
func indexedAtOf(e gtypes.EntityState) time.Time {
	if s := tripleString(e.Triples, semsourceast.DcCreated); s != "" {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t
		}
	}
	return e.UpdatedAt
}

// tripleString returns the first triple's object as a string for the given
// predicate, or "" when absent or non-string.
func tripleString(triples []message.Triple, predicate string) string {
	for i := range triples {
		if triples[i].Predicate == predicate {
			if s, ok := triples[i].Object.(string); ok {
				return s
			}
			return ""
		}
	}
	return ""
}
