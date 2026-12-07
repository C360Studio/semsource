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
	// spawn starts one hydration read; nil runs it on its own goroutine.
	spawn func(func())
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
	// resolve order until the answer is full.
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
	//
	// Only candidates that can still enter the answer are on the critical
	// path: each step waits for a read of at most the remaining slots. The
	// rest of a full batch is read ahead concurrently and used only if it has
	// already succeeded, or wins the race against the needed read it covers,
	// so a slow or failing candidate past a full answer can neither fail it
	// nor spend its deadline (review round 3, finding 1), while a run of
	// lookalikes is still read about a batch at a time.
	exact := make([]fusion.Seed, 0, min(len(res.Seeds), max(limit, 0)+hydrateBatchSize))
	var ahead *seedRead
	defer func() {
		if ahead != nil {
			ahead.cancel()
		}
	}()
	for next := 0; next < len(res.Seeds) && (limit <= 0 || len(exact) < limit); {
		need := hydrateBatchSize
		if limit > 0 {
			need = min(need, limit-len(exact))
		}
		if ahead != nil && ahead.settled() && ahead.err != nil {
			ahead.cancel()
			ahead = nil // a failed read-ahead is never needed; its range is read again
		}
		r, nextAhead, err := c.readStep(ctx, res.Seeds, next, need, limit > 0, ahead)
		ahead = nextAhead
		if err != nil {
			// A backend failure must stay a failure (ready ≠ not-found):
			// silently returning the unfiltered seeds would defeat the filter
			// exactly when the graph is degraded.
			return fusion.Resolution{}, err
		}
		r.cancel()
		keep := make(map[string]bool, r.end-r.start)
		for _, e := range r.ents {
			// A symbol removed from a file that still exists is not live code
			// (#458); a deleted file's symbols stay visible. A full handle
			// still reaches either.
			if e.First(ast.DcTitle) == want && !isSymbolRemoved(e) {
				keep[e.ID] = true
			}
		}
		for _, s := range res.Seeds[next:r.end] {
			if keep[s.ID] && (limit <= 0 || len(exact) < limit) {
				exact = append(exact, s)
			}
		}
		next = r.end
		if ahead != nil && ahead.end <= next {
			ahead.cancel()
			ahead = nil
		}
	}
	res.Seeds = exact
	return res, nil
}

// readStep returns a finished read covering seeds[next:] for one step, and the
// read-ahead to keep. It uses a read-ahead that has already succeeded;
// otherwise it reads at most need candidates, starting a read-ahead of the
// rest of a batch behind them when readAhead is set, and waits only for that
// needed read, or for a covering read-ahead that succeeds first.
//
// shortcut: while a covering read-ahead is pending, each step starts a fresh
// read of only the remaining slots, so when a large reply is much slower than
// a small one (size-bound latency) a run of lookalikes can cost up to about
// one request per two candidates; wall time never exceeds the read-ahead's own.
// Upgrade if exact lookups show up as graph request load.
func (c exactSeedClient) readStep(ctx context.Context, seeds []fusion.Seed, next, need int, readAhead bool, ahead *seedRead) (r, nextAhead *seedRead, err error) {
	if ahead != nil && ahead.start <= next && ahead.ok() {
		return ahead, nil, nil
	}
	r = c.startRead(ctx, seeds, next, min(next+need, len(seeds)))
	covering := ahead != nil && ahead.start <= next
	if ahead == nil && readAhead && r.end < len(seeds) && r.end-r.start < hydrateBatchSize {
		ahead = c.startRead(ctx, seeds, r.end, min(next+hydrateBatchSize, len(seeds)))
	}
	if covering {
		select {
		case <-r.done:
		case <-ahead.done:
		}
		if ahead.ok() && (ahead.end > r.end || !r.settled()) {
			r.cancel()
			return ahead, nil, nil
		}
	}
	<-r.done
	if r.err != nil {
		r.cancel()
		return nil, ahead, r.err
	}
	return r, ahead, nil
}

// seedRead is one background hydration of res.Seeds[start:end].
type seedRead struct {
	start, end int
	done       chan struct{}
	ents       []*fusion.Entity
	err        error
	cancel     context.CancelFunc
}

// startRead hydrates seeds[start:end] in the background; cancel ends it.
func (c exactSeedClient) startRead(ctx context.Context, seeds []fusion.Seed, start, end int) *seedRead {
	rctx, cancel := context.WithCancel(ctx)
	r := &seedRead{start: start, end: end, done: make(chan struct{}), cancel: cancel}
	read := func() {
		defer close(r.done)
		h, err := c.RetrievalClient.Entities(rctx, fusion.SeedIDs(seeds[start:end]))
		r.ents, r.err = h.Entities, err
	}
	if c.spawn != nil {
		c.spawn(read)
	} else {
		go read()
	}
	return r
}

// settled reports whether the read has finished.
func (r *seedRead) settled() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// ok reports whether the read has finished without error.
func (r *seedRead) ok() bool { return r.settled() && r.err == nil }
