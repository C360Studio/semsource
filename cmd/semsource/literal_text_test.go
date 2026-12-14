package main

import (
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
		{Subject: "o.p.s.golang.function.F", Predicate: ast.CodeLiteral, Object: "graph.query.entity"},
	}}
	doc := entitytext.New(graphTextSuffixes(), 0).Document(state, "")
	if doc.Name != "" || doc.Body != "" {
		t.Errorf("literal reached ranking text: name %q body %q", doc.Name, doc.Body)
	}
	if _, ok := vocabulary.DiscoverLabelPredicates()[ast.CodeLiteral]; ok {
		t.Error("literal predicate is a label")
	}
	if _, ok := vocabulary.DiscoverAliasPredicates()[ast.CodeLiteral]; ok {
		t.Error("literal predicate is an alias")
	}
}
