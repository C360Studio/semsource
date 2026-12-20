package codecontext

import (
	"context"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/source/ast"
)

// The code lens declares the signature and receiver edges for every language,
// but only the Go, Java and Python parsers bind them reliably (#718, #804); no
// audit has covered TypeScript's. One rule keeps an edge of these predicates
// only when its source, the triple's subject, is an entity of those languages.
// It is applied where the engine and the dependents list read edges
// (signatureClient) and to the graph projection, whose outgoing edges come from
// the seed's own triples rather than Neighbors (filterGraph). Code-context is
// the only code-lens consumer; a new one must apply the same rule.

// isSignaturePredicate reports the predicates the source-language rule governs.
func isSignaturePredicate(p string) bool {
	switch p {
	case ast.CodeParameter, ast.CodeReturns, ast.CodeReceiver:
		return true
	}
	return false
}

// bindsSignatures reports whether id is an entity of a language whose parser
// binds signature types reliably: its domain, the fourth of its six segments,
// is golang, java or python. Nothing is read.
func bindsSignatures(id string) bool {
	eid, err := message.ParseEntityID(id)
	if err != nil {
		return false
	}
	switch eid.Domain {
	case "golang", "java", "python":
		return true
	}
	return false
}

// signatureClient applies the source-language rule to Neighbors reads: the source
// is the queried ID on an outgoing read and each edge's target on an incoming
// one. Every other edge, and every other method, passes through unchanged.
type signatureClient struct {
	fusion.RetrievalClient
}

// Neighbors drops the signature and receiver edges of any other source language.
func (c signatureClient) Neighbors(ctx context.Context, id string, predicates []string, dir fusion.Direction) (fusion.Neighbors, error) {
	read, err := c.RetrievalClient.Neighbors(ctx, id, predicates, dir)
	if err != nil {
		return read, err
	}
	kept := read.Edges[:0:0]
	for _, e := range read.Edges {
		source := id
		if dir == fusion.Incoming {
			source = e.Target
		}
		if isSignaturePredicate(e.Predicate) && !bindsSignatures(source) {
			continue
		}
		kept = append(kept, e)
	}
	read.Edges = kept
	return read, nil
}

// filterGraph applies the source-language rule to a graph projection's directed
// edges by each edge's source. Nodes, facts, evidence, the other edges and
// every truncation mark are kept as the engine returned them.
func filterGraph(g *fusion.GraphProjection) {
	if g == nil {
		return
	}
	kept := g.Edges[:0:0]
	for _, e := range g.Edges {
		if isSignaturePredicate(e.Predicate) && !bindsSignatures(e.Source) {
			continue
		}
		kept = append(kept, e)
	}
	g.Edges = kept
}
