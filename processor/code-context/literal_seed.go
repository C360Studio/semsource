package codecontext

import (
	"context"
	"fmt"
	"strings"

	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/graph/indexlookup"
	"github.com/c360studio/semsource/source/ast"
)

// literalLookup lists every entity holding a literal value exactly; nil when
// the composition has no NATS client, which turns the decorator off.
type literalLookup func(ctx context.Context, value string) ([]string, error)

// indexLiteralLookup asks graph-index's predicate value filter on the value's
// partition predicate.
//
// shortcut: graph-index reads every holder of the partition in turn to compare
// values (about 0.6 ms each on the mini, 0.9 s for the busiest partition of
// semsource plus semengine; go-literal-search D1); upgrade to an indexed value
// lookup once SemEngine offers one (C360Studio/semengine#1001).
func indexLiteralLookup(r indexlookup.Requester) literalLookup {
	if r == nil {
		return nil
	}
	return func(ctx context.Context, value string) ([]string, error) {
		return indexlookup.Holding(ctx, r, ast.LiteralPredicate(value), value)
	}
}

// literalSeedClient adds, to code_search's resolve in every mode, each live
// Go symbol holding a string literal or struct tag key byte-equal to the
// trimmed query (go-literal-search D3). Holders the resolve already seeded are
// not repeated, and the added seeds carry no similarity score, after the
// resolve's own. A holder outside the request's repository or scope, or marked
// symbol_removed (#458), is left out. A failed lookup fails the resolve: an
// answer of name hits alone would read as if no literal matched (D5).
type literalSeedClient struct {
	fusion.RetrievalClient
	lookup literalLookup
}

// Resolve runs the normal resolve, then the literal lookup.
func (c literalSeedClient) Resolve(ctx context.Context, q fusion.ResolveQuery) (fusion.Resolution, error) {
	res, err := c.RetrievalClient.Resolve(ctx, q)
	if err != nil || c.lookup == nil {
		return res, err
	}
	value := strings.TrimSpace(q.Query)
	// A value no symbol can hold (D1): stored literals are 1-200 bytes.
	if value == "" || len(value) > ast.MaxLiteralBytes {
		return res, nil
	}
	if q.Limit > 0 && len(res.Seeds) >= q.Limit {
		return res, nil
	}
	holders, err := c.lookup(ctx, value)
	if err != nil {
		return fusion.Resolution{}, fmt.Errorf("code-context: literal lookup %q: %w", value, err)
	}
	seeded := make(map[string]bool, len(res.Seeds))
	for _, s := range res.Seeds {
		seeded[s.ID] = true
	}
	system := repositoryFrom(ctx)
	candidates := make([]string, 0, len(holders))
	for _, id := range holders {
		if seeded[id] || (system != "" && systemOf(id) != system) || !inScope(id, q.Scope) {
			continue
		}
		seeded[id] = true
		candidates = append(candidates, id)
	}
	// Hydrate in batches only as many as the answer still needs, dropping
	// removed symbols; an ID that did not hydrate for a reason other than
	// not_found fails the resolve rather than shorten it.
	for next := 0; next < len(candidates) && (q.Limit <= 0 || len(res.Seeds) < q.Limit); {
		n := hydrateBatchSize
		if q.Limit > 0 {
			n = min(n, q.Limit-len(res.Seeds))
		}
		batch := candidates[next:min(next+n, len(candidates))]
		next += len(batch)
		hydration, err := c.RetrievalClient.Entities(ctx, batch)
		if err != nil {
			return fusion.Resolution{}, err
		}
		for _, u := range hydration.Unhydrated {
			if u.Reason != fusion.UnhydratedNotFound {
				return fusion.Resolution{}, fmt.Errorf("code-context: literal holder %s did not hydrate (%s)", u.Handle, u.Reason)
			}
		}
		live := make(map[string]bool, len(hydration.Entities))
		for _, e := range hydration.Entities {
			if !isSymbolRemoved(e) {
				live[e.ID] = true
			}
		}
		for _, id := range batch {
			if live[id] {
				res.Seeds = append(res.Seeds, fusion.Seed{ID: id})
			}
		}
	}
	return res, nil
}

// inScope reports whether id falls under one of the scope's ID prefixes; an
// empty scope admits every ID.
func inScope(id string, scope []string) bool {
	if len(scope) == 0 {
		return true
	}
	for _, prefix := range scope {
		if id == prefix || strings.HasPrefix(id, prefix+".") {
			return true
		}
	}
	return false
}
