package codecontext

import (
	"context"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/source/ast"
)

// The code lens declares the signature and receiver edges for every language
// (type-param-binding D3, #718), but only the Go parser binds them reliably:
// Java and Python can still bind a signature type to a declaration it does
// not name (#717). One Go-source rule keeps an edge of these predicates only
// when its source, the triple's subject, is a Go entity. It is applied where
// the engine and the dependents list read edges (goSignatureClient) and to
// the graph projection, whose outgoing edges come from the seed's own triples
// rather than Neighbors (filterGraph). Code-context is the only code-lens
// consumer; a new one must apply the same rule.

// isSignaturePredicate reports the predicates the Go-source rule governs.
func isSignaturePredicate(p string) bool {
	switch p {
	case ast.CodeParameter, ast.CodeReturns, ast.CodeReceiver:
		return true
	}
	return false
}

// goSource reports whether id is a Go entity: the domain, the fourth of its
// six segments, is golang. Nothing is read.
func goSource(id string) bool {
	eid, err := message.ParseEntityID(id)
	return err == nil && eid.Domain == "golang"
}

// goSignatureClient applies the Go-source rule to Neighbors reads: the source
// is the queried ID on an outgoing read and each edge's target on an incoming
// one. Every other edge, and every other method, passes through unchanged.
type goSignatureClient struct {
	fusion.RetrievalClient
}

// Neighbors drops the signature and receiver edges whose source is not Go.
func (c goSignatureClient) Neighbors(ctx context.Context, id string, predicates []string, dir fusion.Direction) (fusion.Neighbors, error) {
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
		if isSignaturePredicate(e.Predicate) && !goSource(source) {
			continue
		}
		kept = append(kept, e)
	}
	read.Edges = kept
	return read, nil
}

// filterGraph applies the Go-source rule to a graph projection's directed
// edges by each edge's source. Nodes, facts, evidence, the other edges and
// every truncation mark are kept as the engine returned them.
func filterGraph(g *fusion.GraphProjection) {
	if g == nil {
		return
	}
	kept := g.Edges[:0:0]
	for _, e := range g.Edges {
		if isSignaturePredicate(e.Predicate) && !goSource(e.Source) {
			continue
		}
		kept = append(kept, e)
	}
	g.Edges = kept
}
