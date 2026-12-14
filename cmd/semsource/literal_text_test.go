package main

import (
	"strings"
	"testing"

	sgraph "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/entitytext"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/vocabulary"

	"github.com/c360studio/semsource/source/ast"
)

// TestLiteralsStayOutOfRankingText pins go-literal-search D4: the word index,
// embeddings and clustering read an entity's text through graphTextSuffixes
// and the vocabulary's labels, and none of them reads a literal value.
// spec: fusion-gateway / Code search finds Go symbols by the string literals and struct tags they hold
func TestLiteralsStayOutOfRankingText(t *testing.T) {
	state := &sgraph.EntityState{ID: "o.p.s.golang.function.F", Triples: []message.Triple{
		{Subject: "o.p.s.golang.function.F", Predicate: ast.LiteralPredicate("graph.query.entity"), Object: "graph.query.entity"},
	}}
	doc := entitytext.New(graphTextSuffixes(), 0).Document(state, "")
	if doc.Name != "" || doc.Body != "" {
		t.Errorf("literal reached ranking text: name %q body %q", doc.Name, doc.Body)
	}
	for _, found := range []map[string]int{vocabulary.DiscoverLabelPredicates(), vocabulary.DiscoverAliasPredicates()} {
		for p := range found {
			if strings.HasPrefix(p, ast.CodeLiteralPrefix) {
				t.Errorf("literal predicate %s is a label or alias", p)
			}
		}
	}
}
