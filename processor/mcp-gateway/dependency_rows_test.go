package mcpgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"

	source "github.com/c360studio/semsource/source/vocabulary"
)

const (
	searchSubject = "graph.query.searchGraph"
	prefixSubject = "graph.query.prefix"
	r05           = "which version of the sem framework module does each repository's go.mod require"
)

// declaredDependency is a dependency entity as the config handler records it.
func declaredDependency(repo, instance, name, version string) gtypes.EntityState {
	id := "acme.semsource." + repo + ".config.dependency." + instance
	return gtypes.EntityState{ID: id, Triples: []message.Triple{
		{Subject: id, Predicate: source.DcTitle, Object: name},
		{Subject: id, Predicate: source.ConfigDepName, Object: name},
		{Subject: id, Predicate: source.ConfigDepVersion, Object: version},
	}}
}

func markedStale(e gtypes.EntityState) gtypes.EntityState {
	e.Triples = append(e.Triples, message.Triple{Subject: e.ID, Predicate: source.EntityLifecycleStale, Object: "declaration_removed"})
	return e
}

// rowNames renders rows as repository:name@version, the facts a question asks for.
func rowNames(rows []graphMatch) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%s:%s@%s", r.Repository, r.Properties[source.ConfigDepName], r.Properties[source.ConfigDepVersion]))
	}
	return out
}

func prefixReply(t *testing.T, cursor string, deps ...gtypes.EntityState) []byte {
	t.Helper()
	raw, err := json.Marshal(gtypes.PrefixQueryResponse{Entities: deps, NextCursor: cursor})
	if err != nil {
		t.Fatalf("marshal listing: %v", err)
	}
	return raw
}

// askGraphSearch calls graph_search over stubbed replies and returns the raw
// result, its decoding, and the subjects requested in order.
func askGraphSearch(t *testing.T, c *Component, query string, reply func(ctx context.Context, subject string) ([]byte, error)) (*mcp.CallToolResult, graphSearchResult, []string) {
	t.Helper()
	var subjects []string
	c.requestFn = func(ctx context.Context, subject string, _ []byte) ([]byte, error) {
		subjects = append(subjects, subject)
		return reply(ctx, subject)
	}
	res := callTool(t, connect(t, c), "graph_search", map[string]any{"query": query})
	var out graphSearchResult
	if !res.IsError {
		if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &out); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
	}
	return res, out, subjects
}

const oneRankedMatch = `{"data":{"text":{"level":0,"groups":[],"matches":[{"id":"acme.semsource.alpha.web.doc.readme","score":3.5}],"matched":40,"truncated":true}}}`

// The scorecard's R05 wording over two repositories on different frameworks:
// both dependencies follow the ranked match with their versions, unscored, and
// the ranked list's own counts do not move.
// spec: graphrag-access / A dependency question lists the dependencies it names
// spec: graphrag-access / The graph-query surface stays substrate-owned
func TestGraphSearchListsTheDependenciesAQuestionNames(t *testing.T) {
	_, out, subjects := askGraphSearch(t, newTestComponent(nil), r05, func(_ context.Context, subject string) ([]byte, error) {
		if subject == searchSubject {
			return []byte(oneRankedMatch), nil
		}
		return prefixReply(t, "",
			declaredDependency("beta", "b1", "github.com/c360studio/semstreams", "v1.0.0-beta.162"),
			declaredDependency("beta", "b2", "github.com/google/uuid", "v1.6.0"),
			declaredDependency("alpha", "a1", "github.com/c360studio/semengine", "v0.1.0-beta.1"),
			declaredDependency("alpha", "a2", "github.com/nats-io/nats.go", "v1.55.0")), nil
	})
	if want := []string{searchSubject, prefixSubject}; !slices.Equal(subjects, want) {
		t.Fatalf("requests = %v, want %v", subjects, want)
	}
	if len(out.Matches) != 3 || out.Matches[0].ID != "acme.semsource.alpha.web.doc.readme" || out.Matches[0].Relevance != 3.5 {
		t.Fatalf("matches = %+v, want the ranked match, then two dependencies", out.Matches)
	}
	added := out.Matches[1:]
	want := []string{"alpha:github.com/c360studio/semengine@v0.1.0-beta.1", "beta:github.com/c360studio/semstreams@v1.0.0-beta.162"}
	if got := rowNames(added); !slices.Equal(got, want) {
		t.Errorf("added rows = %v, want %v", got, want)
	}
	for _, m := range added {
		if m.Relevance != 0 || m.WordRank != 0 || m.VectorRank != 0 || m.Type != "dependency" || m.Label == "" {
			t.Errorf("added row %+v, want an unscored, labelled dependency", m)
		}
	}
	if out.TotalMatches != 40 || !out.Truncated {
		t.Errorf("total=%d truncated=%v, want the ranked list's own 40, true", out.TotalMatches, out.Truncated)
	}
	d := out.DependencyMatches
	if d == nil || !slices.Equal(d.Words, []string{"sem"}) || d.Matched != 2 || d.Shown != 2 || d.Error != "" {
		t.Errorf("dependency_matches = %+v, want sem, 2 matched, 2 shown", d)
	}
}

// spec: graphrag-access / A dependency question lists the dependencies it names
func TestGraphSearchLeavesOtherQuestionsAlone(t *testing.T) {
	for _, query := range []string{
		"how does readiness gating work", // neither versions nor dependencies
		"which package owns graph ingest",
		"which versions does each repository's go.mod require", // no word to look for
	} {
		t.Run(query, func(t *testing.T) {
			res, _, subjects := askGraphSearch(t, newTestComponent(nil), query, func(context.Context, string) ([]byte, error) {
				return []byte(oneRankedMatch), nil
			})
			if !slices.Equal(subjects, []string{searchSubject}) {
				t.Errorf("requests = %v, want the search alone", subjects)
			}
			text := res.Content[0].(*mcp.TextContent).Text
			if strings.Contains(text, "dependency_matches") || !strings.Contains(text, `"total_matches":40,"truncated":true}`) {
				t.Errorf("result changed: %s", text)
			}
		})
	}
}

// Expected rows are written by hand from the rule: every matching dependency
// still declared, those spelled out first, each group in ID order, at most 12.
// spec: graphrag-access / A dependency question lists the dependencies it names
func TestSelectDependencies(t *testing.T) {
	ui := func(repo string) []gtypes.EntityState {
		return []gtypes.EntityState{
			declaredDependency(repo, "a", "@sveltejs/adapter-node", "1"),
			declaredDependency(repo, "b", "@sveltejs/kit", "1"),
			declaredDependency(repo, "c", "@sveltejs/vite-plugin-svelte", "1"),
			declaredDependency(repo, "d", "eslint-plugin-svelte", "1"),
			declaredDependency(repo, "e", "prettier-plugin-svelte", "1"),
			declaredDependency(repo, "f", "svelte-check", "1"),
			declaredDependency(repo, "g", "svelte-hero-icons", "1"),
			declaredDependency(repo, "z", "svelte", "5"),
		}
	}
	var golang []gtypes.EntityState
	for _, m := range strings.Fields("crypto exp image mod net oauth2 sys telemetry text time tools vuln xerrors") {
		golang = append(golang, declaredDependency("alpha", "a-"+m, "golang.org/x/"+m, "1"))
	}
	golang = append(golang, declaredDependency("alpha", "z", "golang.org/x/sync", "25"), declaredDependency("beta", "z", "golang.org/x/sync", "20"))
	nats := []gtypes.EntityState{
		declaredDependency("alpha", "a", "github.com/nats-io/nkeys", "1"),
		declaredDependency("alpha", "b", "github.com/nats-io/nats-server/v2", "2"),
		declaredDependency("alpha", "c", "github.com/nats-io/nats.go", "3"),
		declaredDependency("alpha", "d", "github.com/google/uuid", "4"),
	}
	cases := []struct {
		name, question string
		deps           []gtypes.EntityState
		ranked         []string
		want           []string // the leading rows
		shown, matched int
	}{
		{
			name: "two packages asked together, one's name starting the other's", question: "Which versions of react and react-dom do we require?",
			deps: []gtypes.EntityState{
				declaredDependency("ui", "2", "react-dom", "19.1"), declaredDependency("ui", "1", "react", "19.0"), declaredDependency("ui", "3", "vite", "7"),
			},
			want: []string{"ui:react@19.0", "ui:react-dom@19.1"}, shown: 2, matched: 2,
		},
		{
			name: "a family prefix", question: r05,
			deps: []gtypes.EntityState{
				declaredDependency("alpha", "1", "github.com/c360studio/semengine", "1"), declaredDependency("beta", "1", "github.com/c360studio/semstreams", "2"),
				declaredDependency("beta", "2", "github.com/docker/go-units", "3"),
			},
			want: []string{"alpha:github.com/c360studio/semengine@1", "beta:github.com/c360studio/semstreams@2"}, shown: 2, matched: 2,
		},
		{
			name: "the limit does not hide the package spelled out", question: "what version of svelte does the ui use",
			deps: append(append(ui("alpha"), ui("beta")...),
				declaredDependency("beta", "h", "@sveltejs/adapter-auto", "1"), declaredDependency("beta", "i", "@sveltejs/adapter-static", "1"),
				declaredDependency("beta", "j", "@testing-library/user-svelte", "1")),
			want: []string{"alpha:svelte@5", "beta:svelte@5", "alpha:@sveltejs/adapter-node@1"}, shown: 12, matched: 19,
		},
		{
			name: "nor one spelled by its full path", question: "what version of golang.org/x/sync does each repository require",
			deps: golang,
			want: []string{"alpha:golang.org/x/sync@25", "beta:golang.org/x/sync@20", "alpha:golang.org/x/crypto@1"}, shown: 12, matched: 15,
		},
		{
			name: "punctuation in the name", question: "what version of nats.go does semteams depend on", deps: nats,
			want: []string{"alpha:github.com/nats-io/nats.go@3", "alpha:github.com/nats-io/nkeys@1", "alpha:github.com/nats-io/nats-server/v2@2"}, shown: 3, matched: 3,
		},
		{
			name: "a major-version suffix is not the name", question: "which nats-server version is required", deps: nats,
			want: []string{"alpha:github.com/nats-io/nats-server/v2@2", "alpha:github.com/nats-io/nkeys@1"}, shown: 3, matched: 3,
		},
		{
			name: "a Maven artifact", question: "which repositories depend on guava",
			deps: []gtypes.EntityState{declaredDependency("java", "1", "com.google.guava:failureaccess", "1"), declaredDependency("java", "2", "com.google.guava:guava", "33")},
			want: []string{"java:com.google.guava:guava@33", "java:com.google.guava:failureaccess@1"}, shown: 2, matched: 2,
		},
		{
			name: "a ranked row is counted, not repeated", question: "who depends on testify",
			deps:   []gtypes.EntityState{declaredDependency("alpha", "1", "github.com/stretchr/testify", "1.12"), declaredDependency("beta", "1", "github.com/stretchr/testify", "1.11")},
			ranked: []string{"acme.semsource.alpha.config.dependency.1"},
			want:   []string{"beta:github.com/stretchr/testify@1.11"}, shown: 1, matched: 2,
		},
		{
			name: "a removed dependency is neither listed nor counted", question: "which repos still depend on semstreams",
			deps: []gtypes.EntityState{markedStale(declaredDependency("alpha", "1", "github.com/c360studio/semstreams", "1")), declaredDependency("beta", "1", "github.com/c360studio/semstreams", "2")},
			want: []string{"beta:github.com/c360studio/semstreams@2"}, shown: 1, matched: 1,
		},
		{
			name: "no dependency has the name", question: "which version of semengine is used", deps: nats, want: []string{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var ranked []graphMatch
			for _, id := range tc.ranked {
				ranked = append(ranked, graphMatch{ID: id})
			}
			rows, matched := selectDependencies(tc.question, dependencyNameWords(tc.question), tc.deps, ranked)
			got := rowNames(rows)
			if len(got) != tc.shown || matched != tc.matched || !slices.Equal(got[:min(len(got), len(tc.want))], tc.want) {
				t.Errorf("rows = %v (%d of %d matched)\nwant them to start %v (%d of %d)", got, len(got), matched, tc.want, tc.shown, tc.matched)
			}
		})
	}
}

// Whatever happens to the listing, the ranked rows come back and the result
// says the dependency list is missing or partial.
// spec: graphrag-access / A dependency question lists the dependencies it names
func TestGraphSearchKeepsTheRankedRowsWhenTheDependencyListFails(t *testing.T) {
	first := declaredDependency("alpha", "1", "github.com/c360studio/semengine", "1")
	full := make([]gtypes.EntityState, maxDependenciesRead)
	for i := range full {
		full[i] = declaredDependency("alpha", fmt.Sprintf("d%05d", i), "example.com/other", "1")
	}
	full[0] = first
	cases := []struct {
		name    string
		listing func(ctx context.Context, page int) ([]byte, error)
		added   int
		wantErr string
	}{
		{"refused", func(context.Context, int) ([]byte, error) { return nil, errors.New("listing refused") }, 0, "listing refused"},
		{"out of time", func(ctx context.Context, _ int) ([]byte, error) { <-ctx.Done(); return nil, ctx.Err() }, 0, "deadline exceeded"},
		{"second page refused", func(_ context.Context, page int) ([]byte, error) {
			if page == 1 {
				return prefixReply(t, "next", first), nil
			}
			return nil, errors.New("listing refused")
		}, 1, "listing refused"},
		{"cut at the read limit", func(context.Context, int) ([]byte, error) { return prefixReply(t, "next", full...), nil }, 1, "only the first 5000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestComponent(nil)
			c.config.RequestTimeoutMs = 200
			page := 0
			res, out, _ := askGraphSearch(t, c, r05, func(ctx context.Context, subject string) ([]byte, error) {
				if subject == searchSubject {
					return []byte(oneRankedMatch), nil
				}
				page++
				return tc.listing(ctx, page)
			})
			if res.IsError || len(out.Matches) != 1+tc.added || out.Matches[0].ID != "acme.semsource.alpha.web.doc.readme" {
				t.Fatalf("result = %v %+v, want the ranked row and %d added", res.IsError, out.Matches, tc.added)
			}
			d := out.DependencyMatches
			if d == nil || !strings.Contains(d.Error, tc.wantErr) || !strings.Contains(d.Error, "partial") || d.Shown != tc.added {
				t.Errorf("dependency_matches = %+v, want %d shown and the error %q", d, tc.added, tc.wantErr)
			}
		})
	}
}

// The listing gets what the search left of one request timeout, not a second one.
// spec: graphrag-access / A dependency question lists the dependencies it names
func TestGraphSearchSharesOneTimeoutWithTheDependencyList(t *testing.T) {
	c := newTestComponent(nil)
	var searched, limit time.Time
	askGraphSearch(t, c, r05, func(ctx context.Context, subject string) ([]byte, error) {
		if subject == searchSubject {
			searched = time.Now()
			<-time.After(20 * time.Millisecond) // the part of the budget the search uses
			return []byte(oneRankedMatch), nil
		}
		limit, _ = ctx.Deadline()
		return prefixReply(t, ""), nil
	})
	if limit.IsZero() || limit.After(searched.Add(c.timeout())) {
		t.Errorf("the listing may run until %v, want no later than one timeout after the search began (%v)", limit, searched.Add(c.timeout()))
	}
}

// While the tier 1 word index is not ready the ranked rows are IDs alone; one
// the question names still answers with its version, in its own place.
// spec: graphrag-access / A dependency question lists the dependencies it names
func TestGraphSearchFillsARankedDependencySentWithoutItsValues(t *testing.T) {
	react := declaredDependency("ui", "1", "react", "19.0")
	_, out, _ := askGraphSearch(t, newTestComponent(nil), "what version of react is required", func(_ context.Context, subject string) ([]byte, error) {
		if subject == searchSubject {
			return []byte(`{"data":{"merge":{"hint":"merge","honoured":true,"detail":"index_not_ready"},"semantic":{"results":[{"entity_id":"` + react.ID + `","similarity":0.9}]}}}`), nil
		}
		return prefixReply(t, "", react), nil
	})
	if got := rowNames(out.Matches); !slices.Equal(got, []string{"ui:react@19.0"}) || out.Matches[0].VectorRank != 1 || out.Matches[0].Label != "react" {
		t.Errorf("matches = %+v, want react once, at its vector rank, with its version", out.Matches)
	}
	if d := out.DependencyMatches; d == nil || d.Matched != 1 || d.Shown != 0 {
		t.Errorf("dependency_matches = %+v, want 1 matched, none added", d)
	}
}

// spec: graphrag-access / A dependency question lists the dependencies it names
func TestGraphSearchReadsNoDependencyListAfterAFailedSearch(t *testing.T) {
	res, _, subjects := askGraphSearch(t, newTestComponent(nil), r05, func(context.Context, string) ([]byte, error) {
		return nil, errors.New("index not ready")
	})
	if !res.IsError || !slices.Equal(subjects, []string{searchSubject}) {
		t.Errorf("error=%v requests=%v, want a failed call and the search alone", res.IsError, subjects)
	}
}
