package videosource

import (
	"context"
	"errors"
	"slices"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
)

// listingReader reads one entity's stored state by exact ID: a direct get of
// its key, so it shows the latest applied write.
type listingReader interface {
	ReadAuthoritative(ctx context.Context, id string) (*gtypes.ExactEntity, error)
}

const (
	// applyWaitBudget bounds how long a changed keyframe listing is awaited
	// in the graph before its pass is given up until the video's next
	// publish.
	applyWaitBudget = 2 * time.Minute
	applyPollStart  = 20 * time.Millisecond
	applyPollMax    = time.Second
)

// keyframeChange is a video publish whose keyframe listing the graph does
// not hold yet. Once the graph holds it, the staleness pass judges the
// video's keyframes against it (entity-staleness, D5).
type keyframeChange struct {
	id   string
	root string
	refs []string
	gen  uint64
}

// keyframeChangeOf reads the stored listing of the video state describes,
// before state is published, and returns the change its publish makes, or
// nil when it makes none: state lists no successful extraction, the graph
// already holds its listing, or the graph has never held the video, so no
// keyframe of it is stored. A failed read is no evidence the listing is
// unchanged, so it counts as a change.
//
// A video with an earlier change not yet judged is always changed: that
// change's pass has not run, and this publish takes it over. Claiming a
// change supersedes the earlier one, whose wait then ends without a pass.
func (c *Component) keyframeChangeOf(ctx context.Context, state *handler.EntityState) *keyframeChange {
	if c.graph == nil || state == nil || state.Root == "" {
		return nil
	}
	refs, ok := graph.KeyframeListing(state.Triples)
	if !ok {
		return nil
	}
	changed := true
	stored, err := c.graph.ReadAuthoritative(ctx, state.ID)
	switch {
	case isEntityNotFound(err):
		changed = false
	case err == nil && stored != nil && stored.Entity != nil:
		held, listed := graph.KeyframeListing(stored.Entity.Triples)
		changed = !listed || !slices.Equal(held, refs)
	}

	c.keyframeMu.Lock()
	defer c.keyframeMu.Unlock()
	if _, pending := c.unjudged[state.ID]; !changed && !pending {
		return nil
	}
	c.keyframeGen++
	if c.unjudged == nil {
		c.unjudged = make(map[string]uint64)
	}
	c.unjudged[state.ID] = c.keyframeGen
	return &keyframeChange{id: state.ID, root: state.Root, refs: refs, gen: c.keyframeGen}
}

// judgeWhenApplied waits in the background until the graph holds change's
// listing and then triggers the staleness pass for its root. A pass requested
// when the publish is only queued can read the previous revision and keep a
// dropped keyframe live (#518). A change whose wait ends unapplied, is
// superseded, or whose trigger is refused stays unjudged, so the video's next
// publish triggers again even with an unchanged listing.
//
// shortcut: a change still unapplied after applyWaitBudget, or whose trigger
// fails, is judged only at the video's next publish or the next seed's
// sweep; upgrade to a retrying trigger if a graph that far behind is seen.
func (c *Component) judgeWhenApplied(ctx context.Context, change *keyframeChange) {
	c.workers.Go(func() {
		if !c.awaitListing(ctx, change) {
			return
		}
		if !c.lifecycle.Run(ctx, change.root, graph.LifecycleReasonKeyframeRemoved) {
			return
		}
		c.keyframeMu.Lock()
		defer c.keyframeMu.Unlock()
		if c.unjudged[change.id] == change.gen {
			delete(c.unjudged, change.id)
		}
	})
}

// awaitListing polls the stored video until it holds change's listing, and
// reports whether it did before the budget ran out, ctx ended, or a later
// change of the video superseded this one.
func (c *Component) awaitListing(ctx context.Context, change *keyframeChange) bool {
	waitCtx, cancel := context.WithTimeout(ctx, applyWaitBudget)
	defer cancel()
	wait := applyPollStart
	for {
		if c.supersededChange(change) {
			return false
		}
		stored, err := c.graph.ReadAuthoritative(waitCtx, change.id)
		if err == nil && stored != nil && stored.Entity != nil {
			if held, ok := graph.KeyframeListing(stored.Entity.Triples); ok && slices.Equal(held, change.refs) {
				return true
			}
		}
		select {
		case <-waitCtx.Done():
			if ctx.Err() == nil {
				c.logger.Warn("video keyframe listing not applied within budget; its staleness pass waits for the video's next publish",
					"id", change.id, "budget", applyWaitBudget)
			}
			return false
		case <-time.After(wait):
		}
		wait = min(2*wait, applyPollMax)
	}
}

func (c *Component) supersededChange(change *keyframeChange) bool {
	c.keyframeMu.Lock()
	defer c.keyframeMu.Unlock()
	return c.unjudged[change.id] != change.gen
}

// isEntityNotFound reports graph-ingest's classified entity_not_found.
func isEntityNotFound(err error) bool {
	var ce *errs.ClassifiedError
	return errors.As(err, &ce) && ce.Code == gtypes.ErrorCodeEntityNotFound
}
