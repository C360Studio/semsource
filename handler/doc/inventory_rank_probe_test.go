package doc_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/entitytext"
	"github.com/c360studio/semengine/graph/lexical"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/handler/doc"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// TestInventoryRankProbe is a diagnostic for #672, not a guard: it ingests the
// rel-v1 corpus's documents with this handler, indexes every passage and
// parent the way graph-lexical does (entitytext name/body split, SemSource's
// text suffixes, the 16000-character body cap), and prints where the
// inventory's doc question ranks each passage the answer key names.
//
// Set PROBE672_CORPUS to a directory holding the three pinned trees
// (scripts/scorecard/corpus-rel.sh; a docs-only sparse checkout is enough).
// Config-domain entities are not ingested, so N and the average length differ
// slightly from the live index; the stack remains the referee.
//
// By default the probe drops every entity under a repository's root openspec/
// tree, reproducing beta.17's doc scope, which the #672 ranks were measured
// on. #640 (fa1bbb8) later indexed openspec/specs; set PROBE672_OPENSPEC=1 to
// keep those passages and probe the post-#640 corpus instead.
//
// spec: fusion-gateway / Doc evidence is passage-scoped
func TestInventoryRankProbe(t *testing.T) {
	corpus := os.Getenv("PROBE672_CORPUS")
	if corpus == "" {
		t.Skip("PROBE672_CORPUS not set")
	}
	query := os.Getenv("PROBE672_QUERY")
	if query == "" {
		query = "which ADRs and specs govern the semsource manifest payload and its broadcast"
	}
	ix, titles, bodies, paths := probeIndex(t, corpus)
	q, err := lexical.ParseQuery(query)
	if err != nil {
		t.Fatal(err)
	}
	res, err := ix.Search(q, lexical.Options{Limit: 400})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("query %q: %d entities held, %d matched", query, ix.Len(), res.Matched)
	watch := strings.Split(os.Getenv("PROBE672_WATCH"), ",")
	for i, hit := range res.Hits {
		mark := ""
		for _, w := range watch {
			if w != "" && (strings.Contains(titles[hit.EntityID], w) || strings.Contains(bodies[hit.EntityID], w)) {
				mark = "  <== " + w
			}
		}
		if i < 45 || mark != "" {
			t.Logf("%3d %7.3f %s | %s%s", i+1, hit.Score, paths[hit.EntityID], titles[hit.EntityID], mark)
		}
	}
}

// probeIndex ingests the three pinned trees and indexes every entity's text as
// graph-lexical would, returning each entity's title, body and repo-relative path.
func probeIndex(t *testing.T, corpus string) (ix *lexical.Index, titles, bodies, paths map[string]string) {
	t.Helper()
	auth := entityid.Authority{Org: "c360", Platform: "semsource-probe"}
	store := newMemStore()
	h := doc.NewWithAuthority(auth, doc.WithBodyStore(store, "objectstore"))
	rule := entitytext.New(append(entitytext.DefaultSuffixes(), ".signature", ".comment"), 16000)
	ix = lexical.NewIndex()
	titles, bodies, paths = map[string]string{}, map[string]string{}, map[string]string{}
	historical := os.Getenv("PROBE672_OPENSPEC") == ""
	for _, repo := range []string{"github-com-c360studio-semsource", "github-com-c360studio-semengine", "github-com-c360studio-semteams"} {
		states, err := h.IngestEntityStates(context.Background(), sourceConfig{typ: "docs", path: filepath.Join(corpus, repo)}, auth)
		if err != nil {
			t.Fatalf("ingest %s: %v", repo, err)
		}
		for _, s := range states {
			if historical && underOpenSpec(s) {
				continue
			}
			body := ""
			var key string
			for _, tr := range s.Triples {
				switch tr.Predicate {
				case source.DocBodyKey:
					key, _ = tr.Object.(string)
				case source.DcTitle:
					titles[s.ID], _ = tr.Object.(string)
				case source.DocFilePath:
					p, _ := tr.Object.(string)
					paths[s.ID] = repo + "/" + p
				}
			}
			if key != "" {
				b, err := store.Get(context.Background(), key)
				if err != nil {
					t.Fatalf("body %s: %v", key, err)
				}
				body = string(b)
			}
			bodies[s.ID] = body
			d := rule.Document(toGraphState(s), body)
			if err := ix.Put(s.ID, lexical.Document{Name: d.Name, Body: d.Body}); err != nil {
				t.Fatalf("put %s: %v", s.ID, err)
			}
		}
	}
	return ix, titles, bodies, paths
}

// underOpenSpec reports whether s comes from its repository's root openspec/
// tree, which beta.17 did not index.
func underOpenSpec(s *handler.EntityState) bool {
	for _, tr := range s.Triples {
		if p, ok := tr.Object.(string); ok && tr.Predicate == source.DocFilePath {
			return strings.HasPrefix(p, "openspec/")
		}
	}
	return false
}

func toGraphState(s *handler.EntityState) *graph.EntityState {
	return &graph.EntityState{ID: s.ID, Triples: s.Triples}
}
