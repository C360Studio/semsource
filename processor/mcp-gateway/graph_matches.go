package mcpgateway

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	gtypes "github.com/c360studio/semengine/graph"

	semsourceast "github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// maxGraphMatches bounds the match list an agent receives. A search verb's job
// is to rank, not to transfer the corpus: the agent picks from the top and
// follows up with a deterministic tool on the IDs it wants.
const maxGraphMatches = 25

// firstPassPerType is how many rows one entity type may take before every
// other type has had its chance (#809: on a repository with its history, 25
// commits hid a dependency the question named).
const firstPassPerType = 12

// fillByType picks the rows to show from matches, which arrive best first:
// select up to rows matches in rank order, initially taking up to perType of
// each type. Fill remaining slots with the highest-ranked skipped matches
// regardless of type. Show the selected matches in original rank order. A
// type is the ID's type segment; an empty segment is a type of its own.
func fillByType(matches []graphMatch, rows, perType int) []graphMatch {
	if len(matches) <= rows {
		return matches
	}
	picked := make([]bool, len(matches))
	taken := make(map[string]int)
	n := 0
	for i, m := range matches {
		if n == rows {
			break
		}
		if taken[m.Type] < perType {
			picked[i] = true
			taken[m.Type]++
			n++
		}
	}
	for i := range matches {
		if n == rows {
			break
		}
		if !picked[i] {
			picked[i] = true
			n++
		}
	}
	out := make([]graphMatch, 0, rows)
	for i, m := range matches {
		if picked[i] {
			out = append(out, m)
		}
	}
	return out
}

// titlePredicate carries an entity's human-readable name.
const titlePredicate = "dc.terms.title"

// Property rendering caps. A match may carry the entity's own VALUE facts
// (versions, kinds, scopes) so a value question is answerable in one call —
// but bounded hard, because rendering triples wholesale was measured at 197 KB
// for a 38-hit query (11x code_search). Ranking, not corpus transfer.
const (
	maxMatchProperties   = 8
	maxPropertyValueSize = 160
)

// valuePredicates is the explicit allowlist of value-bearing predicates a
// match may render, in declaration order (rendering follows THIS order, never
// map iteration — a wrong-ordered output is the determinism-gate class).
// Relationship edges, bodies, signatures, and wall-clock stamps are excluded
// by not being listed: the failure mode of omission is the status quo
// (absence), never bloat.
var valuePredicates = []string{
	source.ConfigDepName,
	source.ConfigDepVersion,
	source.ConfigDepKind,
	source.ConfigDepScope,
	source.ConfigDepConfiguration,
	source.ConfigDepIndirect,
	source.ConfigModulePath,
	source.ConfigModuleGoVer,
	source.ConfigPkgName,
	source.ConfigPkgVersion,
	source.ConfigProjectGroup,
	source.ConfigProjectArtifact,
	source.ConfigProjectVersion,
	source.ConfigProjectPackaging,
	source.ConfigProjectBuild,
	source.ConfigImageName,
	source.ConfigFilePath,
	semsourceast.CodeVersion,
}

// graphMatch is one ranked hit: enough to judge relevance and to follow up with
// a deterministic tool, and nothing else — plus the entity's own allowlisted
// value facts when the substrate response already carried its triples.
//
// At tier 1 Relevance is the substrate's merged score when the merge was
// honoured (the sum of 1/(60+place) over the word and embedding lists, at most
// 2/61), not a word-index score, and WordRank / VectorRank are the match's
// 1-based places in each list, absent when it is not in that list.
type graphMatch struct {
	ID         string            `json:"id"`
	Type       string            `json:"type,omitempty"`
	Repository string            `json:"repository,omitempty"`
	Label      string            `json:"label,omitempty"`
	Relevance  float64           `json:"relevance,omitempty"`
	WordRank   int               `json:"word_rank,omitempty"`
	VectorRank int               `json:"vector_rank,omitempty"`
	Tags       []string          `json:"tags,omitempty"`
	Properties map[string]string `json:"properties,omitempty"`
}

// substrateEntity is the substrate's own EntityState wire type. Decoding into
// the upstream type (Object is `any`) absorbs every scalar shape the wire can
// carry: a hand-mirrored struct with a string-typed Object failed the WHOLE
// response unmarshal on real entities (numeric code.metric.start-line,
// source.doc.chunk-index — measured live), silently collapsing every match
// into the disclosure-only fallback.
type substrateEntity = gtypes.EntityState

// objectScalar renders a triple object for match rendering: strings pass
// through, numbers and booleans render compactly, and nil and composites
// (maps, slices) are not value-shaped so they render as absent — a null must
// never become the literal string "null" in an agent-facing property.
func objectScalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return ""
	}
}

// graphSearchReply is searchGraph's enveloped reply at the pinned substrate:
// the word search's matches, the community groups holding them, a plain-text
// answer built from those fields, and the hints the question carried beyond
// its words.
type graphSearchReply = gtypes.QueryResponse[gtypes.GlobalSearchData]

// deriveMatches turns the substrate's word-search matches into a bounded
// ranked list, in the substrate's own order (best first), the rows chosen by
// fillByType. Nothing is invented:
// the ID, label, and score are the substrate's; the type is the ID's own type
// segment; properties are the matched entity's own triple objects. The label
// falls back to the entity's dc.terms.title only when the substrate sent none.
//
// total is the substrate's count of matches before its limit, so truncated
// says so whenever fewer matches render than exist — an agent must never read
// a partial list as the complete hit set.
func deriveMatches(text *gtypes.TextSearchData) (matches []graphMatch, total int, truncated bool) {
	if text == nil {
		return nil, 0, false
	}
	for _, m := range text.Matches {
		gm := graphMatch{
			ID: m.ID, Type: entityTypeSegment(m.ID), Repository: repositoryOf(m.ID), Label: m.Label, Relevance: m.Score,
			WordRank: m.WordRank, VectorRank: m.VectorRank,
		}
		var e substrateEntity
		if len(m.Entity) > 0 && json.Unmarshal(m.Entity, &e) == nil {
			if gm.Label == "" {
				gm.Label = entityTitle(e)
			}
			gm.Properties = entityProperties(e)
		}
		matches = append(matches, gm)
	}
	total = max(text.Matched, len(matches))
	matches = fillByType(matches, maxGraphMatches, firstPassPerType)
	truncated = text.Truncated || len(matches) < total
	return matches, total, truncated
}

// mergeDetailIndexNotReady is the merge detail of a tier 1 searchGraph answered
// from the embedding search alone while the word index is not ready.
const mergeDetailIndexNotReady = "index_not_ready"

// buildGraphSearchResult renders a decoded searchGraph reply. A reply with a
// word list renders it; a tier 1 reply answered from the embedding search
// alone (text null, merge honoured with detail index_not_ready) renders the
// embedding hits; anything else is the unknown rung. The merge step and the
// hints ride in every case, so neither the reason nor an honoured hint's
// answer is lost with the word list.
func buildGraphSearchResult(data *gtypes.GlobalSearchData) graphSearchResult {
	entity, path, hints := deriveHintAnswers(data)
	result := graphSearchResult{Retrieval: unknownDisclosure()}
	switch {
	case data.Text != nil:
		matches, total, truncated := deriveMatches(data.Text)
		communities := deriveCommunities(data.Text)
		result = graphSearchResult{
			Retrieval: deriveDisclosure(data, communities), Answer: data.Text.Answer,
			Matches: matches, TotalMatches: total, Truncated: truncated, CommunitySummaries: communities,
		}
	case embeddingAlone(data):
		if matches, total, truncated, ok := deriveVectorMatches(data.Semantic); ok {
			result = graphSearchResult{
				Retrieval: deriveDisclosure(data, nil), Matches: matches, TotalMatches: total, Truncated: truncated,
			}
		}
	}
	result.Entity, result.Path, result.Hints, result.Merge = entity, path, hints, data.Merge
	return result
}

// embeddingAlone says the reply is searchGraph's embedding-only answer.
func embeddingAlone(data *gtypes.GlobalSearchData) bool {
	m := data.Merge
	return data.Text == nil && m != nil && m.Honoured && m.Detail == mergeDetailIndexNotReady
}

// deriveVectorMatches renders the embedding search's hits, in its order, as
// bounded matches carrying their vector_rank, the rows chosen by fillByType. The hit's similarity is left
// out: it is a cosine, on neither the word nor the merged scale, and
// relevance must not carry a third. The hits are IDs only, so no label or
// property renders. searchGraph asks the embedding search for at most
// MaxSimilarityLimit hits, so a full list may have left more out.
func deriveVectorMatches(raw json.RawMessage) (matches []graphMatch, total int, truncated, ok bool) {
	var semantic gtypes.SemanticData
	if len(raw) == 0 || json.Unmarshal(raw, &semantic) != nil {
		return nil, 0, false, false
	}
	matches = []graphMatch{}
	for n, hit := range semantic.Results {
		matches = append(matches, graphMatch{ID: hit.EntityID, Type: entityTypeSegment(hit.EntityID), Repository: repositoryOf(hit.EntityID), VectorRank: n + 1})
	}
	total = len(semantic.Results)
	matches = fillByType(matches, maxGraphMatches, firstPassPerType)
	truncated = total > len(matches) || total >= gtypes.MaxSimilarityLimit
	return matches, total, truncated, true
}

// communitySummary is one community group holding matches whose record the
// substrate read: its identifier and level (an identifier resolves only within
// its level), and the record's own values.
type communitySummary struct {
	CommunityID string   `json:"community_id"`
	Level       int      `json:"level"`
	MemberCount int      `json:"member_count"`
	Matches     int      `json:"matches"`
	Summary     string   `json:"summary,omitempty"`
	Keywords    []string `json:"keywords,omitempty"`
}

// deriveCommunities lists the groups whose COMMUNITY_INDEX record was read. A
// group answered not_ready (no clustering) or unreadable carries no record and
// is not community evidence, so it is left out.
func deriveCommunities(text *gtypes.TextSearchData) []communitySummary {
	if text == nil {
		return nil
	}
	var out []communitySummary
	for _, g := range text.Groups {
		if g.RecordState != gtypes.RecordRead || g.Record == nil {
			continue
		}
		out = append(out, communitySummary{
			CommunityID: g.CommunityID, Level: text.Level, MemberCount: g.Record.MemberCount,
			Matches: g.Matches, Summary: g.Record.CommunitySummary, Keywords: g.Record.Keywords,
		})
	}
	return out
}

// entityTypeSegment returns the type segment of a 6-part entity ID. The ID is
// the substrate's; this only reads it.
func entityTypeSegment(id string) string {
	parts := strings.Split(id, ".")
	if len(parts) >= 5 {
		return parts[4]
	}
	return ""
}

// entityTitle reads the entity's human-readable name from its own triples.
// A title is single-valued, so the first RENDERABLE one wins: a null residue
// triple must not mask a later real title.
func entityTitle(e substrateEntity) string {
	for _, t := range e.Triples {
		if t.Predicate != titlePredicate {
			continue
		}
		if v := objectScalar(t.Object); v != "" {
			return v
		}
	}
	return ""
}

// entityProperties renders the entity's allowlisted value facts, bounded by
// maxMatchProperties and maxPropertyValueSize. Values are the substrate's own
// triple objects — nothing derived, nothing invented. Iteration follows the
// allowlist's declaration order so output is deterministic. A predicate with
// several values (a dependency under two scopes, or pinned at two versions)
// renders every distinct renderable value, sorted and joined by " | ", as one
// value under the byte cap (#385). Unrenderable objects (null/composite/empty)
// are skipped, so a null residue triple never masks a real value. Returns nil
// (omitted from JSON) when the entity carries no allowlisted facts, so code
// and doc matches keep today's exact shape.
func entityProperties(e substrateEntity) map[string]string {
	var props map[string]string
	for _, pred := range valuePredicates {
		if len(props) >= maxMatchProperties {
			break
		}
		value := joinedValues(e, pred)
		if value == "" {
			continue
		}
		if props == nil {
			props = make(map[string]string, maxMatchProperties)
		}
		props[pred] = value
	}
	return props
}

// joinedValues renders e's distinct values of pred as entityProperties says, or
// "" when it has none.
func joinedValues(e substrateEntity, pred string) string {
	var vals []string
	for _, t := range e.Triples {
		if t.Predicate != pred {
			continue
		}
		if v := objectScalar(t.Object); v != "" {
			vals = append(vals, v)
		}
	}
	slices.Sort(vals)
	return truncateValue(strings.Join(slices.Compact(vals), " | "))
}

// truncateValue enforces the per-value byte cap without ever splitting a
// UTF-8 rune, and marks the cut visibly: a truncated value must never be
// mistakable for the substrate's real triple object — an agent quoting a
// clean-looking prefix as the actual value is the silent-wrong-value class.
func truncateValue(v string) string {
	if len(v) <= maxPropertyValueSize {
		return v
	}
	const marker = "…" // 3 bytes
	cut := maxPropertyValueSize - len(marker)
	for cut > 0 && !utf8.RuneStart(v[cut]) {
		cut--
	}
	return v[:cut] + marker
}

// graphSearchResult is what graph_search returns: the substrate's own values —
// its answer, its community records, its entity IDs, its hints — plus the
// derived disclosure, and nothing invented. The match list is bounded;
// TotalMatches and Truncated keep that honest rather than presenting a cap as
// the whole result. Hints say what the question asked for beyond its words
// (a time range, an area, a count) and whether it was applied. Merge is the
// substrate's tier 1 merge step, verbatim: honoured false means the matches
// are the word list alone, and it is never dropped. Tier 0 sends none.
// DependencyMatches is set when the question was one addDependencyRows answers;
// its rows end the match list, and TotalMatches and Truncated do not count them.
type graphSearchResult struct {
	Retrieval          retrievalDisclosure       `json:"retrieval"`
	Merge              *gtypes.GlobalSearchHint  `json:"merge,omitempty"`
	Answer             string                    `json:"answer,omitempty"`
	Matches            []graphMatch              `json:"matches"`
	TotalMatches       int                       `json:"total_matches"`
	Truncated          bool                      `json:"truncated"`
	DependencyMatches  *dependencyMatches        `json:"dependency_matches,omitempty"`
	CommunitySummaries []communitySummary        `json:"community_summaries,omitempty"`
	Entity             *graphMatch               `json:"entity,omitempty"`
	Path               *gtypes.PathSearchData    `json:"path,omitempty"`
	Hints              []gtypes.GlobalSearchHint `json:"hints,omitempty"`
}

// Hint kinds whose answer the substrate carries beside the word matches.
const (
	hintEntity = "entity"
	hintPath   = "path"
)

// gatewayUnreadableCode marks a hint the gateway downgraded because it could
// not deliver the substrate's answer for it. The code is the gateway's own, so
// a consumer can tell it from a substrate refusal.
const gatewayUnreadableCode = "mcp_gateway_answer_unreadable"

// deriveHintAnswers carries the answers behind honoured entity and path hints.
// The substrate marks a hint honoured only when its reply holds the answer —
// for a one-word reference or a path question that answer may be the whole
// reply, with no word matches at all — so dropping it would leave an honoured
// claim with nothing behind it. The entity arrives as the entity verb's reply,
// a graph.ExactEntity, not the bare state a match carries (#974), and renders
// as a bounded match (no triples); the path is the substrate's own walk, already bounded by its
// depth and node limits and carrying IDs and edges only.
//
// Invariant: no hint leaves here honoured without its answer. A hint whose
// answer is absent or unreadable is reported not honoured, with the gateway's
// own code and reason so it is never mistaken for a substrate refusal.
func deriveHintAnswers(data *gtypes.GlobalSearchData) (*graphMatch, *gtypes.PathSearchData, []gtypes.GlobalSearchHint) {
	var entity *graphMatch
	var exact gtypes.ExactEntity
	if len(data.Entity) > 0 && json.Unmarshal(data.Entity, &exact) == nil && exact.Entity != nil && exact.Entity.ID != "" {
		e := *exact.Entity
		entity = &graphMatch{
			ID: e.ID, Type: entityTypeSegment(e.ID), Repository: repositoryOf(e.ID), Label: entityTitle(e), Properties: entityProperties(e),
		}
	}
	hints := make([]gtypes.GlobalSearchHint, len(data.Hints))
	copy(hints, data.Hints)
	for i := range hints {
		h := &hints[i]
		if !h.Honoured {
			continue
		}
		missing := (h.Hint == hintEntity && entity == nil) || (h.Hint == hintPath && data.Path == nil)
		if missing {
			h.Honoured = false
			h.Code = gatewayUnreadableCode
			h.Reason = "the substrate honoured this hint, but the gateway could not read its answer"
		}
	}
	return entity, data.Path, hints
}
