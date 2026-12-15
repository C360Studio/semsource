package codecontext

import (
	"context"

	"github.com/c360studio/semengine/pkg/fusion"

	"github.com/c360studio/semsource/graph/prefixlist"
)

// splitBatchClient reads a batch again in halves when its reply is refused as
// response_too_large: the limit is on the reply's bytes, which no caller can
// know from the IDs alone (#732). It wraps the graph client itself, so every
// read of both lenses, the engine's own included, goes through it. Any other
// failure, and one entity too large on its own, is returned unchanged.
type splitBatchClient struct {
	fusion.RetrievalClient
}

// Entities reads ids, splitting only a batch refused as too large, and joins
// the parts as one read: request order, each repeated ID once.
func (c splitBatchClient) Entities(ctx context.Context, ids []string) (fusion.Hydration, error) {
	h, err := c.RetrievalClient.Entities(ctx, ids)
	if err == nil || len(ids) < 2 || !prefixlist.IsResponseTooLarge(err) {
		return h, err
	}
	// A repeated ID must not land in both halves, or it would return twice.
	seen := make(map[string]bool, len(ids))
	distinct := make([]string, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			distinct = append(distinct, id)
		}
	}
	if len(distinct) < 2 {
		// Only the repeats were shown to be too large: read the one ID once.
		return c.Entities(ctx, distinct)
	}
	mid := len(distinct) / 2
	first, err := c.Entities(ctx, distinct[:mid])
	if err != nil {
		return fusion.Hydration{}, err
	}
	second, err := c.Entities(ctx, distinct[mid:])
	if err != nil {
		return fusion.Hydration{}, err
	}
	return fusion.Hydration{
		Entities:   append(first.Entities, second.Entities...),
		Unhydrated: append(first.Unhydrated, second.Unhydrated...),
	}, nil
}
