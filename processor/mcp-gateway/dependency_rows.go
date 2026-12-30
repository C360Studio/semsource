package mcpgateway

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	semtypes "github.com/c360studio/semengine/pkg/types"

	"github.com/c360studio/semsource/graph/prefixlist"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// A dependency's only searchable text is its module path, and the substrate's
// word search matches whole words, so a question asking for "the sem framework
// module" or "svelte" ranks no dependency (#638). For a question about versions
// or dependencies the gateway therefore lists the dependencies the question
// names after the ranked matches. It ranks nothing: the rows carry no relevance.
const (
	dependencyPattern = "*.*.*.config.dependency.*"
	// maxDependencyRows bounds the rows added after the ranked matches.
	maxDependencyRows = 12
	// shortcut: at most 5,000 dependency entities are read per question, and the
	// result says when that cut the list; upgrade when a deployment holds more.
	maxDependenciesRead = 5000
)

// dependencyTriggers are the words that make a question one about versions or
// dependencies.
var dependencyTriggers = wordSet("version versions dependency dependencies depend depends require requires required")

// notDependencyNames are the words such a question holds that name no
// dependency: question words, and words for packaging in general.
var notDependencyNames = wordSet(`
	which what where when does each every the and for are how same use uses used using still with that this from into its all
	who any our has have was were can should declare declares declared
	repo repos repository repositories file files module modules package packages library libraries framework frameworks
	mod pom xml gradle json npm maven github com org`)

func wordSet(s string) map[string]bool {
	set := make(map[string]bool)
	for _, w := range strings.Fields(s) {
		set[w] = true
	}
	return set
}

// dependencyMatches says what the added dependency rows are: the question's
// words looked for, how many dependencies matched, and how many rows were
// added. Error is set when the list could not be read or is partial, so an
// absent row is never read as an absent dependency.
type dependencyMatches struct {
	Words   []string `json:"words"`
	Matched int      `json:"matched"`
	Shown   int      `json:"shown"`
	Error   string   `json:"error,omitempty"`
}

// lowerWords splits s at everything but letters and digits.
func lowerWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// dependencyNameWords returns the words of question to look for in dependency
// names, or nil when it asks about neither versions nor dependencies or holds
// no such word.
func dependencyNameWords(question string) []string {
	asks := false
	var names []string
	for _, w := range lowerWords(question) {
		switch {
		case dependencyTriggers[w]:
			asks = true
		case len(w) >= 3 && !notDependencyNames[w] && !slices.Contains(names, w):
			names = append(names, w)
		}
	}
	if !asks {
		return nil
	}
	return names
}

// spelledOut says whether the last segment of a dependency's name (after the
// last "/" or ":", ignoring a major-version suffix such as /v2) stands in the
// question, word for word.
func spelledOut(question []string, name string) bool {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == ':' })
	if n := len(parts); n > 1 && isMajorVersion(parts[n-1]) {
		parts = parts[:n-1]
	}
	if len(parts) == 0 {
		return false
	}
	last := lowerWords(parts[len(parts)-1])
	return len(last) > 0 && strings.Contains(" "+strings.Join(question, " ")+" ", " "+strings.Join(last, " ")+" ")
}

func isMajorVersion(s string) bool {
	digits, ok := strings.CutPrefix(s, "v")
	return ok && digits != "" && strings.Trim(digits, "0123456789") == ""
}

// selectDependencies picks the rows to add: every dependency still declared
// whose name has a word starting with one of names, less those in ranked, those
// the question spells out first so the row limit cannot hide them, each group in
// ID order. matched counts the matching dependencies before ranked and the limit.
// A matching row of ranked that came without its entity (the embedding-only
// answer sends IDs alone) gets its label and values.
func selectDependencies(question string, names []string, deps []gtypes.EntityState, ranked []graphMatch) (rows []graphMatch, matched int) {
	shown := make(map[string]*graphMatch, len(ranked))
	for i := range ranked {
		shown[ranked[i].ID] = &ranked[i]
	}
	words := lowerWords(question)
	var spelled, others []graphMatch
	for _, d := range deps {
		name := dependencyName(d)
		if isStale(d) || !startsWithAny(lowerWords(name), names) {
			continue
		}
		matched++
		if m := shown[d.ID]; m != nil {
			if m.Properties == nil {
				m.Label, m.Properties = entityTitle(d), entityProperties(d)
			}
			continue
		}
		row := graphMatch{
			ID: d.ID, Type: entityTypeSegment(d.ID), Repository: repositoryOf(d.ID), Label: entityTitle(d), Properties: entityProperties(d),
		}
		if spelledOut(words, name) {
			spelled = append(spelled, row)
		} else {
			others = append(others, row)
		}
	}
	byID := func(a, b graphMatch) int { return strings.Compare(a.ID, b.ID) }
	slices.SortFunc(spelled, byID)
	slices.SortFunc(others, byID)
	rows = append(spelled, others...)
	return rows[:min(len(rows), maxDependencyRows)], matched
}

func dependencyName(e gtypes.EntityState) string {
	for _, t := range e.Triples {
		if t.Predicate == source.ConfigDepName {
			if name := objectScalar(t.Object); name != "" {
				return name
			}
		}
	}
	return ""
}

// isStale says a dependency was removed from its manifest; its facts remain.
func isStale(e gtypes.EntityState) bool {
	return slices.ContainsFunc(e.Triples, func(t message.Triple) bool { return t.Predicate == source.EntityLifecycleStale })
}

func startsWithAny(words, prefixes []string) bool {
	return slices.ContainsFunc(words, func(w string) bool {
		return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(w, p) })
	})
}

// addDependencyRows appends the dependencies question names to result, reading
// the list until deadline. It never fails the call: what could not be read is
// said in result.DependencyMatches, and the ranked rows stand.
func (c *Component) addDependencyRows(ctx context.Context, deadline time.Time, question string, result *graphSearchResult) {
	names := dependencyNameWords(question)
	if len(names) == 0 {
		return
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	deps, cut, err := prefixlist.All(ctx, gatewayRequester{c}, gtypes.PrefixQueryRequest{Pattern: dependencyPattern}, dependencyPattern,
		func(id string) (bool, error) { return semtypes.MatchEntityIDPattern(dependencyPattern, id) }, maxDependenciesRead)
	rows, matched := selectDependencies(question, names, deps, result.Matches)
	result.Matches = append(result.Matches, rows...)
	result.DependencyMatches = &dependencyMatches{Words: names, Matched: matched, Shown: len(rows)}
	switch {
	case err != nil:
		result.DependencyMatches.Error = fmt.Sprintf("the dependency list is missing or partial: %v", err)
	case cut:
		result.DependencyMatches.Error = fmt.Sprintf("the dependency list is partial: only the first %d dependencies were read", maxDependenciesRead)
	}
}

// gatewayRequester sends a listing's pages through the gateway's own request
// path, whose timeout replaces the page timeout.
type gatewayRequester struct{ c *Component }

func (g gatewayRequester) RequestClassified(ctx context.Context, subject string, data []byte, _ time.Duration) ([]byte, error) {
	return g.c.request(ctx, subject, data)
}
