package codecontext

import (
	"context"
	"strings"

	"github.com/c360studio/semengine/pkg/fusion"
)

// handleSeedClient resolves a full node handle as exactly that entity (D5).
//
// Without it a handle misses or overreaches: the code lens sends a dotted token
// to symbol mode, where the name index knows no entity by its ID, and the docs
// lens sends one to prefix mode, where passage "…-1" also matches "…-10". A query
// isHandle accepts is answered by one entity read instead: the entity when it
// loads, nothing (the engine's miss) when the read found no such key, and the
// handle itself when the read failed for that one ID, so the engine reports it
// unhydrated rather than a miss the read never established. Under a request
// repository (D2) a handle in another system is a miss without a read. NL
// queries and every other query pass through.
//
// It wraps outermost, ahead of exactSeedClient (whose title filter would drop a
// seed queried by its ID), repositoryClient and the path seeds (a code ID may
// contain a slash), so it applies the repository itself.
type handleSeedClient struct {
	fusion.RetrievalClient
	isHandle func(string) bool
}

// Resolve answers a handle by one entity read and passes anything else through.
func (c handleSeedClient) Resolve(ctx context.Context, q fusion.ResolveQuery) (fusion.Resolution, error) {
	if q.Mode == fusion.ResolveModeNL || !c.isHandle(q.Query) {
		return c.RetrievalClient.Resolve(ctx, q)
	}
	id := strings.TrimSpace(q.Query)
	if system := repositoryFrom(ctx); system != "" && systemOf(id) != system {
		return fusion.Resolution{}, nil
	}
	hydration, err := c.RetrievalClient.Entities(ctx, []string{id})
	if err != nil {
		return fusion.Resolution{}, err
	}
	for _, u := range hydration.Unhydrated {
		if u.Handle == id && u.Reason == fusion.UnhydratedNotFound {
			return fusion.Resolution{}, nil
		}
	}
	return fusion.Resolution{Seeds: []fusion.Seed{{ID: id}}}, nil
}
