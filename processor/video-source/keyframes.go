package videosource

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"time"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// listingReader reads one entity's stored state by exact ID: a direct get of
// its key, so it shows the latest applied write.
type listingReader interface {
	ReadAuthoritative(ctx context.Context, id string) (*gtypes.ExactEntity, error)
}

const (
	// applyWaitRound bounds one round of waiting for a changed keyframe
	// listing to apply, and caps the delay before the next round.
	applyWaitRound = 2 * time.Minute
	applyPollStart = 20 * time.Millisecond
	applyPollMax   = time.Second
)

// keyframeChange is a video publish whose keyframe listing the graph does
// not hold yet. Once one read shows its stamp and listing, the staleness pass
// judges the video's keyframes against it (entity-staleness, D5).
type keyframeChange struct {
	id    string
	root  string
	refs  []string
	gen   uint64
	stamp string
	// needsPass is false only for a video's first publish over an absent
	// parent with no change before it: nothing older can be stored to drop.
	needsPass bool
}

// stampTriple is the publication stamp the change's publish carries, in the
// same parent write as its references and count.
func (k *keyframeChange) stampTriple() message.Triple {
	return message.Triple{Subject: k.id, Predicate: source.MediaKeyframePublication, Object: k.stamp,
		Source: entityid.PlatformSemsource, Confidence: 1.0}
}

// keyframeChangeOf reads the stored listing of the video state describes,
// before state is published, and returns the change its publish makes, or
// nil when it makes none: state lists no successful extraction, or the graph
// already holds its listing and no earlier change is pending. A failed read
// is no evidence the listing is unchanged, and an absent parent may be a
// first publish still queued, so both count as a change.
//
// A video with an earlier change not yet judged is always changed: that
// change's pass has not run, and this publish takes its obligation over.
// Claiming a change supersedes the earlier one, whose wait then ends without
// a pass. Each change gets a fresh stamp: a per-process random prefix and the
// change's generation, so stamps never repeat across restarts.
func (c *Component) keyframeChangeOf(ctx context.Context, state *handler.EntityState) *keyframeChange {
	if c.graph == nil || state == nil || state.Root == "" {
		return nil
	}
	refs, ok := graph.KeyframeListing(state.Triples)
	if !ok {
		return nil
	}
	changed, needsPass := true, true
	stored, err := c.graph.ReadAuthoritative(ctx, state.ID)
	switch {
	case isEntityNotFound(err):
		needsPass = false
	case err == nil && stored != nil && stored.Entity != nil:
		held, listed := graph.KeyframeListing(stored.Entity.Triples)
		changed = !listed || !slices.Equal(held, refs)
	}

	c.keyframeMu.Lock()
	defer c.keyframeMu.Unlock()
	_, pending := c.unjudged[state.ID]
	if !changed && !pending {
		return nil
	}
	if c.stampPrefix == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		c.stampPrefix = hex.EncodeToString(b)
	}
	c.keyframeGen++
	if c.unjudged == nil {
		c.unjudged = make(map[string]uint64)
	}
	c.unjudged[state.ID] = c.keyframeGen
	return &keyframeChange{
		id: state.ID, root: state.Root, refs: refs, gen: c.keyframeGen,
		stamp:     c.stampPrefix + "-" + strconv.FormatUint(c.keyframeGen, 10),
		needsPass: needsPass || pending,
	}
}

// dropsStoredKeyframes reports whether state, a video whose latest extraction
// failed or was skipped, would leave keyframe edges an earlier extraction
// stored. A failed or skipped extraction references no keyframe (D5), so its
// publish must reconcile those edges away even on a seed, which otherwise
// skips reconcile (#336 D4); it triggers no pass, so every keyframe keeps its
// marker. A failed read counts: dropping edges no extraction vouches for is
// always right.
func (c *Component) dropsStoredKeyframes(ctx context.Context, state *handler.EntityState) bool {
	if c.graph == nil || state == nil || !slices.ContainsFunc(state.Triples, func(tr message.Triple) bool {
		return tr.Predicate == source.MediaKeyframeExtraction
	}) {
		return false
	}
	if _, ok := graph.KeyframeListing(state.Triples); ok {
		return false
	}
	stored, err := c.graph.ReadAuthoritative(ctx, state.ID)
	switch {
	case isEntityNotFound(err):
		return false
	case err != nil || stored == nil || stored.Entity == nil:
		return true
	}
	return slices.ContainsFunc(stored.Entity.Triples, func(tr message.Triple) bool {
		return tr.Predicate == source.MediaKeyframe
	})
}

// judgeWhenApplied waits in the background until one read of the graph
// shows change's own stamp and listing, then triggers the staleness pass for
// its root. A pass requested when the publish is only queued, or when an
// earlier revision with an equal listing is stored, can keep a dropped
// keyframe live (#518). The wait runs in bounded rounds and re-arms, after a
// delay that doubles up to applyWaitRound, for as long as change is the
// video's current one and ctx, which Stop cancels, is live; a refused trigger
// keeps the change pending and re-arms too. A first publish with nothing
// before it clears without a pass. A newer change supersedes this one and
// takes over its obligation (entity-staleness, D5).
func (c *Component) judgeWhenApplied(ctx context.Context, change *keyframeChange) {
	// A frozen (watch-disabled) source runs no lifecycle pass: one would judge
	// every file of the root against a snapshot (D4).
	if !c.sourceCfg.watchEnabled {
		return
	}
	c.workers.Go(func() {
		round := c.waitRound()
		rearm := min(applyPollMax, round)
		for {
			applied, live := c.awaitListing(ctx, change, round)
			if !live {
				return
			}
			if applied && (!change.needsPass || c.lifecycle.Run(ctx, change.root, graph.LifecycleReasonKeyframeRemoved)) {
				c.keyframeMu.Lock()
				if c.unjudged[change.id] == change.gen {
					delete(c.unjudged, change.id)
				}
				c.keyframeMu.Unlock()
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(rearm):
			}
			rearm = min(2*rearm, round)
		}
	})
}

// awaitListing polls the stored video for one round until a single read shows
// change's stamp and listing. applied reports that it did; live is false once
// ctx ends or a later change of the video supersedes this one, when the wait
// stops.
func (c *Component) awaitListing(ctx context.Context, change *keyframeChange, round time.Duration) (applied, live bool) {
	roundCtx, cancel := context.WithTimeout(ctx, round)
	defer cancel()
	wait := applyPollStart
	for {
		if c.supersededChange(change) {
			return false, false
		}
		stored, err := c.graph.ReadAuthoritative(roundCtx, change.id)
		if err == nil && stored != nil && stored.Entity != nil && holdsChange(stored.Entity.Triples, change) {
			return true, true
		}
		select {
		case <-roundCtx.Done():
			if ctx.Err() != nil {
				return false, false
			}
			c.logger.Warn("video keyframe listing not applied within a wait round; waiting again",
				"id", change.id, "round", round)
			return false, true
		case <-time.After(wait):
		}
		wait = min(2*wait, applyPollMax)
	}
}

// holdsChange reports whether stored video triples carry change's own
// publication stamp and its listing: the graph applied change's publish.
func holdsChange(triples []message.Triple, change *keyframeChange) bool {
	if !slices.ContainsFunc(triples, func(tr message.Triple) bool {
		return tr.Predicate == source.MediaKeyframePublication && tr.Object == change.stamp
	}) {
		return false
	}
	held, ok := graph.KeyframeListing(triples)
	return ok && slices.Equal(held, change.refs)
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

// waitRound is the length of one wait round.
func (c *Component) waitRound() time.Duration {
	if c.applyRound > 0 {
		return c.applyRound
	}
	return applyWaitRound
}
