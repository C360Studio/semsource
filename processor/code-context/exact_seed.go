package codecontext

import (
	"context"
	"strings"

	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/source/ast"
)

// exactSeedClient tightens symbol-mode seed resolution to byte-exact display
// names (go-callgraph-recall D4). The framework NAME_INDEX is case-folded by
// design — recall is case-insensitive and exact case is a ranking signal — but
// for code answers a case lookalike is a different symbol: the audit found
// unexported `systemSlug` helpers entering the `SystemSlug` impact closure.
// Exactness is product policy, so it lives at the product seam: this decorator
// wraps the RetrievalClient the component already constructs, filters
// ResolveModeSymbol results to entities whose display name (DcTitle — the bare
// identifier for functions, methods, and types alike) equals the trimmed query
// byte-for-byte, and passes NL and prefix modes through untouched. Zero
// survivors feed the engine's normal ready+absent miss path (did_you_mean) —
// the honest answer for a case-sloppy query, never a lookalike closure.
type exactSeedClient struct {
	fusion.RetrievalClient
}

// Resolve filters symbol-mode seed IDs to byte-exact display-name matches,
// preserving the underlying resolve order AND each seed's own relevance score.
//
// Seeds are carried through whole rather than reduced to IDs and rebuilt: since
// beta.157 a Seed carries Similarity/HasSimilarity, and projecting to IDs here
// would discard the resolve mode's own scoring before the engine ever saw it.
func (c exactSeedClient) Resolve(ctx context.Context, q fusion.ResolveQuery) (fusion.Resolution, error) {
	if q.Mode != fusion.ResolveModeSymbol {
		return c.RetrievalClient.Resolve(ctx, q)
	}
	// The filter runs before the caller's limit, not after: the name index
	// orders equal titles by ID, so lookalikes or removed symbols could fill
	// the engine's whole candidate window and hide a live exact match behind
	// them (#458 review round 1, finding 1). Resolve uncut, then hydrate in
	// resolve order only as many candidates as the answer still needs, so a
	// candidate past a full answer is never read: its fault cannot fail the
	// answer, and its slow read cannot hold graph-ingest's one batch
	// subscription, which serves the engine's later hydration too (rounds 2-4,
	// finding 1; no read-ahead, by the judge's ruling on PR #594).
	//
	// shortcut: a few exact matches before a long run of case lookalikes are
	// read one remaining slot at a time (39 exact and 300 lookalikes: 301
	// reads); upgrade if exact lookups show up as graph request load.
	limit := q.Limit
	q.Limit = 0
	res, err := c.RetrievalClient.Resolve(ctx, q)
	if err != nil || len(res.Seeds) == 0 {
		return res, err
	}
	want := strings.TrimSpace(q.Query)
	// A seed that did not hydrate is dropped, because its display name could not
	// be read and this filter's entire claim is byte-exactness — asserting it for
	// an entity we never saw would admit exactly the lookalike this exists to
	// prevent. Since beta.157 that drop is at least KNOWABLE: hydration.Unhydrated
	// names every such ID with a reason (gh#597), where before it was
	// indistinguishable from a shorter slice.
	exact := make([]fusion.Seed, 0, min(len(res.Seeds), max(limit, 0)+hydrateBatchSize))
	for next := 0; next < len(res.Seeds) && (limit <= 0 || len(exact) < limit); {
		n := hydrateBatchSize
		if limit > 0 {
			n = min(n, limit-len(exact))
		}
		batch := res.Seeds[next:min(next+n, len(res.Seeds))]
		next += len(batch)
		hydration, err := c.RetrievalClient.Entities(ctx, fusion.SeedIDs(batch))
		if err != nil {
			// A backend failure must stay a failure (ready ≠ not-found):
			// silently returning the unfiltered seeds would defeat the filter
			// exactly when the graph is degraded.
			return fusion.Resolution{}, err
		}
		keep := make(map[string]bool, len(batch))
		for _, e := range hydration.Entities {
			// A symbol removed from a file that still exists is not live code
			// (#458); a deleted file's symbols stay visible. A full handle
			// still reaches either.
			if e.First(ast.DcTitle) == want && !isSymbolRemoved(e) {
				keep[e.ID] = true
			}
		}
		for _, s := range batch {
			if keep[s.ID] {
				exact = append(exact, s)
			}
		}
	}
	res.Seeds = exact
	return res, nil
}
