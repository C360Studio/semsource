package mcpgateway

import (
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	gtypes "github.com/c360studio/semengine/graph"
)

// rankedIDs builds entity IDs of one type, numbered by their 1-based place in
// the substrate list, so an expected result is written as places.
func rankedID(kind string, place int) string {
	return "acme.semsource.osh-core.x." + kind + ".p" + strconv.Itoa(place)
}

// wordList is a substrate word list whose n-th match (1-based) has kinds[n-1]
// as its type.
func wordList(kinds []string) []gtypes.TextSearchMatch {
	out := make([]gtypes.TextSearchMatch, len(kinds))
	for i, k := range kinds {
		out[i] = gtypes.TextSearchMatch{ID: rankedID(k, i+1), Score: float64(len(kinds) - i)}
	}
	return out
}

func repeat(kind string, n int) []string { return slices.Repeat([]string{kind}, n) }

func places(ms []graphMatch) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.ID
	}
	return out
}

// want lists expected matches as (type, place) pairs.
func want(pairs ...any) []string {
	var out []string
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, rankedID(pairs[i].(string), pairs[i+1].(int)))
	}
	return out
}

func span(kind string, from, to int) []any {
	var out []any
	for p := from; p <= to; p++ {
		out = append(out, kind, p)
	}
	return out
}

// TestGraphSearchSelectsUpToTwelvePerTypeFirst: "Select up to 25 matches in
// rank order, initially taking up to 12 per type. Fill remaining slots with the
// highest-ranked skipped matches regardless of type. Show the selected matches
// in original rank order." (#809: 25 commits hid a dependency the question named.)
// spec: openspec/specs/graphrag-access/spec.md#Requirement: One entity type does not fill the whole match list
func TestGraphSearchSelectsUpToTwelvePerTypeFirst(t *testing.T) {
	cases := []struct {
		name    string
		kinds   []string
		matched int
		want    []string
		trunc   bool
	}{
		{
			name:  "a dependency at place 31 behind 30 commits",
			kinds: append(repeat("commit", 30), "dependency"), matched: 31,
			want: want(append(span("commit", 1, 24), "dependency", 31)...), trunc: true,
		},
		{
			name:  "only commits match: the first 25",
			kinds: repeat("commit", 40), matched: 40,
			want: want(span("commit", 1, 25)...), trunc: true,
		},
		{
			name:  "a short list is shown whole",
			kinds: append(repeat("commit", 18), "dependency", "dependency"), matched: 20,
			want: want(append(span("commit", 1, 18), "dependency", 19, "dependency", 20)...), trunc: false,
		},
		{
			// 12 each in the first pass; row 25 goes to the higher-ranked
			// skipped hit, commit 13, giving commits 13 rows while functions
			// 43-50 are still skipped.
			name:  "two types, 30 commits then 20 functions",
			kinds: append(repeat("commit", 30), repeat("function", 20)...), matched: 50,
			want: want(append(span("commit", 1, 13), span("function", 31, 42)...)...), trunc: true,
		},
		{
			name:  "two types alternating: the first 25 by rank",
			kinds: alternate("commit", "function", 50), matched: 50,
			want: firstOf(alternate("commit", "function", 50), 25), trunc: true,
		},
		{
			name:  "three types past 12",
			kinds: append(append(repeat("commit", 20), repeat("function", 20)...), repeat("doc", 5)...), matched: 45,
			want: want(append(append(span("commit", 1, 12), span("function", 21, 32)...), "doc", 41)...), trunc: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			matches, total, truncated := deriveMatches(&gtypes.TextSearchData{Matched: tc.matched, Matches: wordList(tc.kinds)})
			if got := places(matches); !slices.Equal(got, tc.want) {
				t.Errorf("matches =\n%v\nwant\n%v", got, tc.want)
			}
			if total != tc.matched || truncated != tc.trunc {
				t.Errorf("total=%d truncated=%v, want %d/%v", total, truncated, tc.matched, tc.trunc)
			}
		})
	}
}

func alternate(a, b string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = a
		if i%2 == 1 {
			out[i] = b
		}
	}
	return out
}

func firstOf(kinds []string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = rankedID(kinds[i], i+1)
	}
	return out
}

// TestEmbeddingOnlyReplySelectsByTypeToo: the embedding-only reply follows the
// same selection, and each row keeps its place in the vector list.
// spec: openspec/specs/graphrag-access/spec.md#Requirement: One entity type does not fill the whole match list
func TestEmbeddingOnlyReplySelectsByTypeToo(t *testing.T) {
	kinds := append(repeat("commit", 30), "dependency")
	hits := make([]gtypes.SimilarityHit, len(kinds))
	for i, k := range kinds {
		hits[i] = gtypes.SimilarityHit{EntityID: rankedID(k, i+1), Similarity: 0.9}
	}
	semantic, err := json.Marshal(gtypes.SemanticData{Results: hits})
	if err != nil {
		t.Fatal(err)
	}
	merge := &gtypes.GlobalSearchHint{Hint: "semantic", Detail: mergeDetailIndexNotReady, Honoured: true}
	got := buildGraphSearchResult(&gtypes.GlobalSearchData{Semantic: semantic, Merge: merge})
	if ids := places(got.Matches); !slices.Equal(ids, want(append(span("commit", 1, 24), "dependency", 31)...)) {
		t.Fatalf("matches = %v", ids)
	}
	if last := got.Matches[len(got.Matches)-1]; last.VectorRank != 31 {
		t.Errorf("dependency vector_rank = %d, want its place 31", last.VectorRank)
	}
	if got.TotalMatches != 31 || !got.Truncated {
		t.Errorf("total=%d truncated=%v, want 31/true", got.TotalMatches, got.Truncated)
	}
}
