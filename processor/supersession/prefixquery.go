package supersession

import (
	"context"
	"strings"

	semtypes "github.com/c360studio/semengine/pkg/types"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semsource/graph/prefixlist"
)

// prefixQuerySubject is the canonical graph.query prefix operation this
// adapter speaks (prefixlist.Subject).
const prefixQuerySubject = prefixlist.Subject

// prefixQuerier is supersession's local, operation-specific adapter over
// graph.query.prefix — the replacement for the deleted aggregate
// graph/query.Client, per the beta.160 query-contract closure. It follows the
// opaque-cursor contract verbatim: the cursor is never parsed or constructed,
// only passed back unchanged.
type prefixQuerier struct {
	client prefixlist.Client
}

// isResponseTooLarge reports whether err carries the responder's
// response_too_large classification: a result-size failure — the encoded
// result cannot fit the connected server's max payload — never an
// availability timeout, and never retryable as one.
func isResponseTooLarge(err error) bool { return prefixlist.IsResponseTooLarge(err) }

// queryPrefixAll pages graph.query.prefix to completion, up to maxEntities.
// The bool result reports truncation by maxEntities, mirroring the deleted
// client's contract. Steady-state query: one transport attempt per page via
// RequestClassified, no retry loop.
func (p prefixQuerier) queryPrefixAll(ctx context.Context, prefix string, maxEntities int) ([]gtypes.EntityState, bool, error) {
	req := gtypes.PrefixQueryRequest{Prefix: strings.TrimSuffix(prefix, ".")}
	return p.listAll(ctx, req, prefix, func(id string) (bool, error) { return inPrefix(id, prefix), nil }, maxEntities)
}

// queryPatternAll pages graph.query.prefix for an exact six-position pattern
// (`*` positions are open), with queryPrefixAll's paging, scope and
// truncation contract.
func (p prefixQuerier) queryPatternAll(ctx context.Context, pattern string, maxEntities int) ([]gtypes.EntityState, bool, error) {
	req := gtypes.PrefixQueryRequest{Pattern: pattern}
	return p.listAll(ctx, req, pattern, func(id string) (bool, error) { return semtypes.MatchEntityIDPattern(pattern, id) }, maxEntities)
}

// listAll pages one prefix or pattern listing to completion; see prefixlist.All.
func (p prefixQuerier) listAll(ctx context.Context, first gtypes.PrefixQueryRequest, scope string, inScope func(string) (bool, error), maxEntities int) ([]gtypes.EntityState, bool, error) {
	return prefixlist.All(ctx, p.client, first, scope, inScope, maxEntities)
}
