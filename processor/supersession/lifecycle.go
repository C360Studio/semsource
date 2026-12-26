package supersession

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"errors"

	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/inroot"
	semsourceast "github.com/c360studio/semsource/source/ast"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// lifecycleMutationTimeout bounds each mutation-lane round trip. Generous:
// the pass runs off a background trigger, never a caller's synchronous
// request path.
const lifecycleMutationTimeout = 15 * time.Second

// lifecycleEdgeSource tags the emitted marker triple's provenance.
const lifecycleEdgeSource = "lifecycle"

// This file implements the lifecycle pass (entity-staleness spec, design
// D2/D4): it converges the entity.lifecycle.stale marker against reality for
// a caller-announced scope. Housed alongside the correspondence/supersession
// pass because it reuses the same enumeration machinery (QueryPrefixAll) and
// trigger shape (NATS subject, request/reply). The pass never infers scope on
// its own — ordinary file/passage callers state org+systems and, for a filesystem check, a
// root path explicitly in a graph.LifecycleRunRequest. Whole-source removal is unavailable.

// handleLifecycleRun is the NATS request handler for graph.LifecycleTriggerSubject.
// It refuses a request that fails validateLifecycleRequest with an error reply
// and otherwise queues it and replies accepted at once, without waiting for
// the pass (design D1): a pass over a large graph outlasts any request
// timeout, and the handler's context is not one Stop can cancel.
func (c *Component) handleLifecycleRun(_ context.Context, data []byte) ([]byte, error) {
	var req graph.LifecycleRunRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, fmt.Errorf("decode lifecycle run request: %w", err)
	}
	if err := c.validateLifecycleRequest(req); err != nil {
		return nil, err
	}
	if hook := c.beforeLifecycleAdmit; hook != nil {
		hook()
	}
	// Refused with errLifecycleStopping once Stop has sealed the queue.
	push := c.lifecycle.push
	if req.LinksOnly {
		push = c.admitLinksOnly
	}
	merged, err := push(normalizeLifecycleRequest(req))
	if err != nil {
		return nil, err
	}
	if merged {
		c.logger.Debug("lifecycle request merged into an identical pending one",
			"systems", req.Systems, "root_path", req.RootPath, "reason", req.Reason)
	}
	return json.Marshal(graph.LifecycleRunResponse{Accepted: true})
}

// validateLifecycleRequest makes every check on a request that can fail
// without touching the graph. The handler and the queued pass both call it,
// so what is refused at the door and what a pass refuses cannot drift apart.
func (c *Component) validateLifecycleRequest(req graph.LifecycleRunRequest) error {
	if req.LinksOnly {
		return c.validateLinksOnly(req)
	}
	if req.Reason == graph.LifecycleReasonSourceRemoved {
		return fmt.Errorf("SOURCE_LIFECYCLE_UNAVAILABLE: source lifecycle projection is unavailable")
	}
	if req.Org == "" || len(req.Systems) == 0 {
		return fmt.Errorf("lifecycle run: org and systems are required")
	}
	if req.Reason == "" {
		return fmt.Errorf("lifecycle run: reason is required")
	}
	if req.Org != c.authority.Org {
		return fmt.Errorf("lifecycle request org %q differs from deployment authority", req.Org)
	}
	stat, err := livenessOracle(req)
	if err != nil {
		return err
	}
	// symbol_removed is derived from observed containment loss, and readers
	// hide what carries it (#458). A request with no liveness oracle stamps
	// its reason on every unmarked entity in scope, so it would hide live
	// code; such a request may not carry it (review round 1, finding 3).
	if stat == nil && req.Reason == graph.LifecycleReasonSymbolRemoved {
		return fmt.Errorf("lifecycle run: reason %s is derived from containment and needs a liveness oracle", req.Reason)
	}
	// declaration_removed is derived the same way, from a manifest's current
	// declaration listing (#421 D2).
	if stat == nil && req.Reason == graph.LifecycleReasonDeclarationRemoved {
		return fmt.Errorf("lifecycle run: reason %s is derived from a manifest listing and needs a liveness oracle", req.Reason)
	}
	if len(req.Deleted) > 0 && (req.Reason != graph.LifecycleReasonFileDeleted || req.RootPath == "") {
		return fmt.Errorf("lifecycle run: deleted needs reason %s and root_path", graph.LifecycleReasonFileDeleted)
	}
	for _, p := range req.Deleted {
		if !filepath.IsLocal(filepath.FromSlash(p)) || cleanDeleted(p) == "." {
			return fmt.Errorf("lifecycle run: deleted path %q is not a path below the root", p)
		}
	}
	return nil
}

// validateLinksOnly accepts a links-only request carrying only this
// deployment's org (one-shot-relationship-links D4). A reason or any marking
// scope refuses it: the pass makes no marker decision, so a request that names
// one asks for something it would not do.
func (c *Component) validateLinksOnly(req graph.LifecycleRunRequest) error {
	if req.Org != c.authority.Org {
		return fmt.Errorf("lifecycle request org %q differs from deployment authority", req.Org)
	}
	if req.Reason != "" || len(req.Systems) > 0 || req.RootPath != "" || req.Absent != nil || req.Owner != "" || len(req.Deleted) > 0 || req.SeedSweep || req.ChangesOnly || req.Present != nil {
		return fmt.Errorf("lifecycle run: a links-only request carries only org")
	}
	return nil
}

// runLifecyclePass enumerates every entity in req.Org+req.Systems' scope and
// converges each entity's entity.lifecycle.stale marker against reality. How
// reality is determined depends on which liveness oracle the request carries —
// a filesystem root, an explicit absent set, or neither, in which case every
// in-scope entity is unconditionally marked. See LifecycleRunRequest. Passes are
// serialized against the correspondence pass via runGate. Read-then-write-only-
// the-delta, so re-running converges rather than duplicating markers.
func (c *Component) runLifecyclePass(ctx context.Context, req graph.LifecycleRunRequest) (graph.LifecycleRunResponse, error) {
	if err := c.validateLifecycleRequest(req); err != nil {
		return graph.LifecycleRunResponse{}, err
	}
	release, err := c.runGate.acquire(ctx)
	if err != nil {
		return graph.LifecycleRunResponse{}, err
	}
	defer release()

	c.mu.RLock()
	q := c.queryClient
	mut := c.mutClient
	c.mu.RUnlock()
	if q == nil || mut == nil {
		return graph.LifecycleRunResponse{}, fmt.Errorf("supersession not started")
	}

	// A source's own republish can land between a mutation's authoritative
	// read and graph-ingest's compare, refusing the write with
	// revision_mismatch (#424). Only that refusal, or the doc linker's index
	// lookup refused as revision_not_reached (it asks for a revision written a
	// moment before) or index_not_ready (the index's initial build), or the linker
	// reading a passage written after the attempt's head (it starts again from
	// a head covering that passage), or a seed sweep's transient listing or marker
	// failure (nothing else repeats that sweep, #741), re-runs the pass, which re-reads current state, and only
	// lifecycleAttempts times; the gate stays
	// held across attempts (no attempt acquires it, so holding cannot deadlock,
	// and no other pass interleaves). Every other failure returns at once.
	var total graph.LifecycleRunResponse
	for attempt := 1; ; attempt++ {
		run := c.lifecycleAttempt
		if req.LinksOnly {
			run = c.linksOnlyAttempt
		}
		resp, conflictOnly, err := run(ctx, q, mut, req)
		total.Entities, total.Paths = resp.Entities, resp.Paths
		total.Marked += resp.Marked
		total.Cleared += resp.Cleared
		if err == nil || !conflictOnly || attempt == lifecycleAttempts || ctx.Err() != nil {
			return total, err
		}
		c.logger.Info("lifecycle pass failed on something a re-run can pass; re-running",
			"systems", req.Systems, "root_path", req.RootPath, "attempt", attempt, "error", err)
		// An index behind the asked revision, or still building, catches up by
		// itself; re-asking at
		// once, as at the end of a seed, would spend every attempt in its lag.
		// A seed sweep's outage likewise needs a moment.
		if (isIndexBehind(err) || req.SeedSweep) && c.indexRetryWait > 0 {
			select {
			case <-time.After(c.indexRetryWait):
			case <-ctx.Done():
				return total, err
			}
		}
	}
}

// indexRetryWait is how long a pass waits before re-running when the graph
// index had not reached the revision the doc linker asked for, and how long a
// seed sweep waits.
const indexRetryWait = 2 * time.Second

// lifecycleAttempts bounds the passes one request runs when every failure is
// one a re-run can pass (owner ruling on #424).
const lifecycleAttempts = 3

// lifecycleAttempt is one read-decide-write pass. It takes the listing an
// earlier pass kept for this request, or makes its own, and keeps it for the
// waiting requests it covers only when it succeeds: after any failure the
// re-run and the next request list again (#733). conflictOnly reports that
// every failure it returns is a revision_mismatch refusal, which wrote nothing,
// or, for a seed sweep, a transient listing or marker failure.
func (c *Component) lifecycleAttempt(ctx context.Context, q *prefixQuerier, mut lifecycleMutator, req graph.LifecycleRunRequest) (resp graph.LifecycleRunResponse, conflictOnly bool, err error) {
	listing, retry, err := c.takeListing(ctx, q)
	if err != nil {
		return graph.LifecycleRunResponse{}, req.SeedSweep && retry, err
	}
	entities := listing.entities
	systemSet := make(map[string]struct{}, len(req.Systems))
	for _, s := range req.Systems {
		systemSet[s] = struct{}{}
	}
	statFn, err := livenessOracle(req)
	if err != nil {
		return graph.LifecycleRunResponse{}, false, err
	}
	statFn = c.cancellableStat(ctx, statFn)
	inScope := lifecycleScope(entities, systemSet, req.Owner, statFn != nil)
	omitted, found, readErr := c.readOmittedStale(ctx, mut, entities, systemSet, req.Owner, statFn != nil)
	if len(entities)+found > c.config.maxEntities() {
		// The exact reads prove the graph holds more than the listing showed:
		// a complete listing would have been refused above, so this is too.
		return graph.LifecycleRunResponse{}, false, fmt.Errorf("lifecycle enumeration truncated at max_entities")
	}
	judged := append(inScope, omitted...)
	toMark, toClear, pathCount := decideRequest(judged, req, statFn)
	if err := ctx.Err(); err != nil {
		// Stop came during the scan or the reads: what it decided is not acted on.
		return graph.LifecycleRunResponse{}, false, err
	}
	owners := c.rememberMarked(judged)

	resp = graph.LifecycleRunResponse{Entities: len(judged), Paths: pathCount}
	// A failed exact read is not a revision_mismatch, so it alone re-runs only
	// a seed sweep's pass, and only when transient (transientOnly below).
	failures := readErr
	conflictOnly = readErr == nil
	// applied records the markers this attempt wrote, for the linker (D5).
	applied := make(map[string]bool, len(toMark)+len(toClear))

	for _, tr := range toMark {
		if err := ctx.Err(); err != nil {
			return resp, false, err
		}
		if err := markStale(ctx, mut, tr); err != nil {
			failures = errors.Join(failures, err)
			conflictOnly = conflictOnly && isRevisionMismatch(err)
			continue
		}
		resp.Marked++
		applied[tr.Subject] = true
		c.rememberStale(tr.Subject, owners[tr.Subject])
	}
	for _, id := range toClear {
		if err := ctx.Err(); err != nil {
			return resp, false, err
		}
		if err := clearStale(ctx, mut, id); err != nil {
			failures = errors.Join(failures, err)
			conflictOnly = conflictOnly && isRevisionMismatch(err)
			continue
		}
		resp.Cleared++
		applied[id] = false
		delete(c.staleSeen, id)
	}

	in := linkInput{
		entities: append(slices.Clone(entities), omitted...), applied: applied,
		head: listing.head, headErr: listing.headErr, budget: c.config.maxEntities() - len(entities) - found,
		replaced: make(map[string][]message.Triple),
	}
	conflictOnly, failures = c.linkAfterMarkers(ctx, q, mut, &in, conflictOnly || req.SeedSweep && transientOnly(failures), failures)
	// Any failed head read drops the listing, this pass's refresh included.
	if failures == nil && in.headErr == nil {
		c.keepListing(listing, toMark, toClear, in.replaced)
	}

	c.logger.Info("lifecycle pass complete",
		"org", req.Org, "systems", req.Systems, "reason", req.Reason, "root_path", req.RootPath,
		"entities", resp.Entities, "paths", resp.Paths, "marked", resp.Marked, "cleared", resp.Cleared,
		"omitted_judged", len(omitted), "listing_reused", listing.reused)
	return resp, conflictOnly, failures
}

// linksOnlyAttempt is lifecycleAttempt for a links-only request: the same head
// read and listing, then only the linker, with no scope, oracle, omitted-stale
// read or marker write (one-shot-relationship-links D4).
// errListingMoved ends a links-only attempt whose listing is not shown
// complete: the store wrote under it, or a head read around it failed. The
// listing may have left out a key, so it is retried.
var errListingMoved = errors.New("the links-only listing is not shown complete")

func (c *Component) linksOnlyAttempt(ctx context.Context, q *prefixQuerier, mut lifecycleMutator, req graph.LifecycleRunRequest) (graph.LifecycleRunResponse, bool, error) {
	// graph.query.prefix can leave out a key overwritten while it lists
	// (semengine#821), and nothing re-runs a frozen source's pass: it counts
	// only when two successful, equal head reads around its listing show the
	// store took no write meanwhile, so the listing covers every passage and
	// target. A failed read proves nothing (review rounds 1 and 2, finding 2).
	head, headErr := c.entityStatesHead(ctx)
	if headErr != nil {
		return graph.LifecycleRunResponse{}, false, fmt.Errorf("%w: head before the listing: %v", errListingMoved, headErr)
	}
	entities, truncated, err := q.queryPrefixAll(ctx, c.authority.Org+"."+c.authority.Platform, c.config.maxEntities())
	if err != nil {
		return graph.LifecycleRunResponse{}, false, fmt.Errorf("enumerate entities: %w", err)
	}
	if truncated {
		return graph.LifecycleRunResponse{}, false, fmt.Errorf("lifecycle enumeration truncated at max_entities")
	}
	if after, err := c.entityStatesHead(ctx); err != nil || after != head {
		return graph.LifecycleRunResponse{}, false, fmt.Errorf("%w (head %d before, %d after, %v)", errListingMoved, head, after, err)
	}
	conflictOnly, err := c.linkAfterMarkers(ctx, q, mut, &linkInput{
		entities: entities, applied: map[string]bool{},
		head: head, headErr: headErr, budget: c.config.maxEntities() - len(entities),
	}, true, nil)
	c.logger.Info("links-only lifecycle pass complete", "org", req.Org, "entities", len(entities), "error", err)
	return graph.LifecycleRunResponse{}, conflictOnly, err
}

// readOmittedStale reads by exact ID each entity this component remembers as
// marked stale that falls in the pass's scope but is missing from listed, and
// returns those that exist and are in scope, to be judged with the listed ones
// (#424), and how many of the read entities exist, which the caller counts
// against max_entities with the listing. graph.query.prefix answers from a key-value watcher snapshot that can
// leave out a key overwritten while the listing runs; an exact read is a
// direct get of the key and cannot.
//
// It terminates and is bounded: one read per remembered, omitted, in-scope ID
// per attempt (so at most lifecycleAttempts per request), with no re-read and
// no wait, and the set it walks holds only IDs believed marked. An ID is
// forgotten when a pass clears it or an exact read shows it gone or unmarked;
// a listing, the reader under suspicion, never removes one. A failed read is
// joined into the pass's error as a failed mark or clear is: the pass reports
// failing and the ID is kept, so the next pass reads it again.
//
// shortcut: covers only entities this process marked or saw marked in a pass;
// a restart empties the set, an omitted entity not yet marked is not judged,
// an omitted doc parent leaves its passages unjudged, without the count they
// are judged by, until a later pass lists it (the doc source asks for one at
// least every 2 hours, #495), and a remembered ID whose system no later pass covers stays in
// the set. Remove when SemEngine's prefix listing stops omitting
// overwritten keys (C360Studio/semengine#821).
func (c *Component) readOmittedStale(ctx context.Context, mut lifecycleMutator, listed []gtypes.EntityState, systems map[string]struct{}, owner string, hasOracle bool) ([]gtypes.EntityState, int, error) {
	if len(c.staleSeen) == 0 {
		return nil, 0, nil
	}
	present := make(map[string]struct{})
	for i := range listed {
		if _, ok := systems[entityIDSystem(listed[i].ID)]; ok {
			present[listed[i].ID] = struct{}{}
		}
	}
	var omitted []string
	for id, seenOwner := range c.staleSeen {
		if _, ok := present[id]; !ok && inLifecycleScope(id, seenOwner, systems, owner, hasOracle) {
			omitted = append(omitted, id)
		}
	}
	slices.Sort(omitted)

	var read []gtypes.EntityState
	var failures error
	for _, id := range omitted {
		if ctx.Err() != nil {
			break // lifecycleAttempt returns the cancellation and acts on nothing
		}
		exact, err := mut.ReadAuthoritative(ctx, id)
		switch {
		case isEntityNotFound(err):
			delete(c.staleSeen, id)
		case err != nil:
			failures = errors.Join(failures, fmt.Errorf("read omitted stale entity %s: %w", id, err))
		case isMarkedStale(exact.Entity.Triples):
			// Refreshes the owner, so a moved entity is pre-filtered by its new one.
			c.rememberStale(id, tripleString(exact.Entity.Triples, source.EntityLifecycleOwner))
			read = append(read, *exact.Entity)
		default:
			delete(c.staleSeen, id)
			read = append(read, *exact.Entity)
		}
	}
	return lifecycleScope(read, systems, owner, hasOracle), len(read), failures
}

// rememberMarked remembers each of entities that carries the marker, with its
// owner fact, and returns every entity's owner fact for the marks a pass is
// about to write.
func (c *Component) rememberMarked(entities []gtypes.EntityState) map[string]string {
	owners := make(map[string]string, len(entities))
	for i := range entities {
		id, owner := entities[i].ID, tripleString(entities[i].Triples, source.EntityLifecycleOwner)
		owners[id] = owner
		if isMarkedStale(entities[i].Triples) {
			c.rememberStale(id, owner)
		}
	}
	return owners
}

func (c *Component) rememberStale(id, owner string) {
	if c.staleSeen == nil {
		c.staleSeen = make(map[string]string)
	}
	c.staleSeen[id] = owner
}

// cancellableStat wraps a liveness oracle so that once ctx ends no further
// path is probed: a scan over a slow mount must not spend Stop's deadline on
// filesystem calls whose answers will be thrown away. A probe skipped this way
// answers "present"; lifecycleAttempt discards the scan's decisions when ctx
// has ended, so the answer is never acted on.
func (c *Component) cancellableStat(ctx context.Context, stat func(string) bool) func(string) bool {
	if stat == nil {
		return nil
	}
	hook := c.onLifecycleStat
	return func(path string) bool {
		if ctx.Err() != nil {
			return true
		}
		if hook != nil {
			hook(path)
		}
		return stat(path)
	}
}

// isRevisionMismatch reports graph-ingest's classified revision_mismatch
// refusal, which the mutation client carries as MutationError.Code.
func isRevisionMismatch(err error) bool {
	var me *projection.MutationError
	return errors.As(err, &me) && me.Code == gtypes.ErrorCodeRevisionMismatch
}

// transientOnly reports whether every failure err joins is one that a pass
// run again from fresh state can be spared: a revision_mismatch, or a
// transient error.
func transientOnly(err error) bool {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		errs := joined.Unwrap()
		for _, e := range errs {
			if !transientOnly(e) {
				return false
			}
		}
		return len(errs) > 0
	}
	var me *projection.MutationError
	if errors.As(err, &me) && me.Kind == projection.MutationCommitUnknown {
		// Classed fatal because sending such a write again could apply it
		// twice. A new pass does not send it again: it reads the marker and
		// writes only what still differs, so the cause under that class decides.
		cause := errors.Unwrap(me.Err)
		return cause != nil && transientOnly(cause)
	}
	return isRevisionMismatch(err) || errs.IsTransient(err) || natsclient.IsNoResponders(err)
}

// lifecycleScope selects the entities a pass judges: those in the request's
// systems and, when the request carries a liveness oracle, whose owner fact
// names the request's owner. A system slug is shared by every root configured
// with the same project, so the system alone would let one root's sweep judge
// another root's artifacts (#286). An entity with no owner fact is never
// judged by an oracle sweep: no root has shown it is that root's to judge.
func lifecycleScope(entities []gtypes.EntityState, systems map[string]struct{}, owner string, hasOracle bool) []gtypes.EntityState {
	var inScope []gtypes.EntityState
	for i := range entities {
		entityOwner := tripleString(entities[i].Triples, source.EntityLifecycleOwner)
		if inLifecycleScope(entities[i].ID, entityOwner, systems, owner, hasOracle) {
			inScope = append(inScope, entities[i])
		}
	}
	return inScope
}

// inLifecycleScope is lifecycleScope's rule for one entity, given its ID and
// its owner fact, so a remembered ID is held to the same rule without a read.
func inLifecycleScope(id, entityOwner string, systems map[string]struct{}, owner string, hasOracle bool) bool {
	if _, ok := systems[entityIDSystem(id)]; !ok {
		return false
	}
	return !hasOracle || entityOwner == owner
}

// livenessOracle turns a request into the function that answers "is the
// artifact at this path still there?", or nil when the request carries no way
// to tell.
//
// RootPath and Absent are two different oracles and a request carrying both is
// rejected rather than resolved by precedence: whichever one lost would go on
// disagreeing silently, and the visible symptom is entities that will not
// retract or will not come back.
func livenessOracle(req graph.LifecycleRunRequest) (func(path string) bool, error) {
	if req.RootPath != "" && req.Absent != nil {
		return nil, fmt.Errorf("lifecycle run: root_path and absent are mutually exclusive")
	}
	if (req.RootPath != "" || req.Absent != nil) && req.Owner == "" {
		return nil, fmt.Errorf("lifecycle run: owner is required with root_path or absent")
	}
	if err := validateChangesOnly(req); err != nil {
		return nil, err
	}

	if req.RootPath != "" {
		return func(path string) bool {
			if rel, media := strings.CutPrefix(path, mediaPathMark); media {
				return mediaPresent(req.RootPath, rel)
			}
			path, doc := strings.CutPrefix(path, docPathMark)
			// Code, doc and media paths are root-relative; a config file's
			// path fact is absolute (#393), and joining it to the root would
			// never stat.
			if !filepath.IsAbs(path) {
				path = filepath.Join(req.RootPath, path)
			}
			info, err := os.Stat(path)
			return err == nil && !(doc && info.IsDir())
		}, nil
	}

	if req.Absent != nil {
		// The caller enumerated its own source and completed; anything it did
		// not name is present. A path it never mentions is therefore live,
		// which is what lets an artifact that came back clear its marker on
		// this same pass rather than waiting for a re-seed.
		absent := make(map[string]struct{}, len(req.Absent))
		for _, path := range req.Absent {
			absent[path] = struct{}{}
		}
		return func(path string) bool {
			_, gone := absent[unmarkedPath(path)]
			return !gone
		}, nil
	}

	return nil, nil
}

// validateChangesOnly checks a change-only request's shape (#891 D1): it needs
// a non-nil Absent and reason file_deleted (the owner and the root exclusion
// are checked with every absent set), refuses observed deletes, and names no
// path in both sets. Present is meaningless without the mode, so it refuses
// that too rather than being ignored.
func validateChangesOnly(req graph.LifecycleRunRequest) error {
	if !req.ChangesOnly {
		if req.Present != nil {
			return fmt.Errorf("lifecycle run: present needs changes_only")
		}
		return nil
	}
	if req.Absent == nil {
		return fmt.Errorf("lifecycle run: changes_only needs an absent set")
	}
	if req.Reason != graph.LifecycleReasonFileDeleted {
		return fmt.Errorf("lifecycle run: changes_only needs reason %s", graph.LifecycleReasonFileDeleted)
	}
	if len(req.Deleted) > 0 {
		return fmt.Errorf("lifecycle run: changes_only refuses deleted")
	}
	absent := make(map[string]struct{}, len(req.Absent))
	for _, p := range req.Absent {
		absent[p] = struct{}{}
	}
	for _, p := range req.Present {
		if _, both := absent[p]; both {
			return fmt.Errorf("lifecycle run: path %q is both absent and present", p)
		}
	}
	return nil
}

// mediaPathMark prefixes a media entity's path in the pass's path index, so
// the root oracle judges it by the media walk's rules rather than by a plain
// stat. A NUL byte never occurs in a path, so no other path carries it.
const mediaPathMark = "\x00media\x00"

// docPathMark does the same for a document's or passage's path: a directory
// there is not the document's file, while a code folder's path is a directory.
const docPathMark = "\x00doc\x00"

// unmarkedPath is a presence key without its mark.
func unmarkedPath(key string) string {
	return strings.TrimPrefix(strings.TrimPrefix(key, mediaPathMark), docPathMark)
}

// presenceKey returns the path an entity's liveness is judged by: its path
// fact, marked when it is a media or document path.
func presenceKey(triples []message.Triple) (string, bool) {
	if p := tripleString(triples, source.MediaFilePath); p != "" {
		return mediaPathMark + p, true
	}
	if p := tripleString(triples, source.DocFilePath); p != "" {
		return docPathMark + p, true
	}
	return pathOf(triples)
}

// mediaPresent reports whether the media walk would still ingest rel under
// root, as the image, video and audio handlers walk and watch (inroot): every
// directory between the root and the file is a real directory, since the walk
// does not descend through a link; the file is not a directory; and a link
// resolves inside the root to something that is not a directory. A file the
// walk would skip, or a link the watcher would treat as deleted, is absent.
// The extension check is not repeated: the path is the one the walk ingested.
func mediaPresent(root, rel string) bool {
	resolvedRoot, err := inroot.Resolve(root)
	if err != nil {
		return false
	}
	path := inroot.Physical(root)
	parts := strings.Split(filepath.FromSlash(rel), string(filepath.Separator))
	for i, part := range parts {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if err != nil {
			return false
		}
		if i < len(parts)-1 {
			if !info.IsDir() {
				return false
			}
			continue
		}
		if info.IsDir() {
			return false
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if !inroot.Inside(resolvedRoot, path) {
				return false
			}
			if target, err := os.Stat(path); err != nil || target.IsDir() {
				return false
			}
		}
	}
	return true
}

// decideRequest is one request's decisions. A request that names the paths a
// watch delete observed (Deleted) chooses each missing path's reason from
// them: file_deleted at or under a named path, path_missing for an absence
// the pass found by itself (#458 D1, review round 3 finding 2). Without
// Deleted, every missing path takes the request's reason, as before.
func decideRequest(judged []gtypes.EntityState, req graph.LifecycleRunRequest, stat func(path string) bool) (toMark []message.Triple, toClear []string, pathCount int) {
	var observed func(path string) bool
	if len(req.Deleted) > 0 {
		named := make(map[string]bool, len(req.Deleted))
		for _, d := range req.Deleted {
			named[cleanDeleted(d)] = true
		}
		observed = func(p string) bool { return underNamed(rootRelative(req.RootPath, p), named) }
	}
	return decideLifecycleActionsNamed(judged, req.Reason, observed, unnamedPaths(req), stat)
}

// unnamedPaths returns, for a change-only request, the predicate true for a
// path the request names in neither set (#891 D2); nil for any other request.
func unnamedPaths(req graph.LifecycleRunRequest) func(path string) bool {
	if !req.ChangesOnly {
		return nil
	}
	named := make(map[string]struct{}, len(req.Absent)+len(req.Present))
	for _, p := range req.Absent {
		named[p] = struct{}{}
	}
	for _, p := range req.Present {
		named[p] = struct{}{}
	}
	return func(path string) bool {
		_, ok := named[unmarkedPath(path)]
		return !ok
	}
}

// groupByPresenceKey groups entities by the path their liveness is judged by;
// an entity with no path predicate is left out, since nothing can judge it.
func groupByPresenceKey(entities []gtypes.EntityState) map[string][]gtypes.EntityState {
	byPath := make(map[string][]gtypes.EntityState)
	for i := range entities {
		if p, ok := presenceKey(entities[i].Triples); ok {
			byPath[p] = append(byPath[p], entities[i])
		}
	}
	return byPath
}

// pathPresence answers whether path's artifact is present: by its document's
// marker for a path a change-only request does not name, by stat otherwise.
// judged is false when the path is left untouched.
func pathPresence(path string, group []gtypes.EntityState, unnamed, stat func(string) bool) (present, judged bool) {
	if unnamed != nil && unnamed(path) {
		return documentPresence(group)
	}
	return stat(path), true
}

// documentPresence judges a path a change-only request does not name by its
// document's own marker (#891 D2): the group's entity with a document path and
// no chunk index. present is false when that document carries file_deleted or
// path_missing; ok is false when the group has no document, which leaves the
// path untouched. Judging the whole group by it heals a passage a part-failed
// pass left on the other side of its document's marker.
func documentPresence(group []gtypes.EntityState) (present, ok bool) {
	for i := range group {
		if tripleString(group[i].Triples, source.DocFilePath) == "" || isPassage(group[i].Triples) {
			continue
		}
		switch staleReason(group[i].Triples) {
		case graph.LifecycleReasonFileDeleted, graph.LifecycleReasonPathMissing:
			return false, true
		}
		present, ok = true, true
	}
	return present, ok
}

// rootRelative is a presence key as a slash-separated path below root: a marked
// key loses its mark, an absolute config path is made relative to root, made
// absolute first as the liveness oracle's stat resolves it (a root of "." is
// the working directory; round 4, finding 2). A path outside root returns "",
// which no name matches.
func rootRelative(root, p string) string {
	p = unmarkedPath(p)
	if filepath.IsAbs(p) {
		if abs, err := filepath.Abs(root); err == nil {
			root = abs
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || !filepath.IsLocal(rel) {
			return ""
		}
		p = rel
	}
	return filepath.ToSlash(p)
}

// cleanDeleted is a named path's canonical spelling: slash-separated and
// cleaned, so ./q.go and q.go name one file.
func cleanDeleted(p string) string {
	return path.Clean(filepath.ToSlash(p))
}

// underNamed reports whether p, or a directory above it, is a named path.
func underNamed(p string, named map[string]bool) bool {
	for {
		if named[p] {
			return true
		}
		i := strings.LastIndex(p, "/")
		if i < 0 {
			return false
		}
		p = p[:i]
	}
}

// missingPathReason is the reason a pass stamps on an entity whose path is
// gone: the request's own when it is a filesystem reason, path_missing
// otherwise. A passage or keyframe reason is evidence about a file that is
// present, so it never describes a missing one, whichever pass finds it
// (#517).
func missingPathReason(reason string) string {
	if reason == graph.LifecycleReasonFileDeleted {
		return reason
	}
	return graph.LifecycleReasonPathMissing
}

// decideLifecycleActions is the pure diff/converge core, isolated from all
// NATS/filesystem I/O so it is unit-testable with fakes. stat is injected and
// reports whether the given entity-relative path still has its artifact; it is
// nil when the request carried no way to tell. Idempotent: an already-marked
// entity whose artifact is still missing produces no action, and an unmarked
// entity whose artifact is present produces no action — only the boundary
// crossings do.
func decideLifecycleActions(inScope []gtypes.EntityState, reason string, stat func(path string) bool) (toMark []message.Triple, toClear []string, pathCount int) {
	return decideLifecycleActionsNamed(inScope, reason, nil, nil, stat)
}

// markMissing appends the markers for one missing path's group. With named
// (a request naming observed deletes) the reason is chosen for the path:
// file_deleted at or under a named path, which also replaces an earlier pass's
// path_missing, and path_missing otherwise; without it, the request's own. A
// symbol_removed symbol whose file then goes missing takes the filesystem
// reason (#458 D1): visibility follows the reason. A declaration_removed
// config entity whose manifest goes missing does the same (#421 D2). Other
// markers stay.
func markMissing(toMark []message.Triple, group []gtypes.EntityState, path, reason string, named func(path string) bool) []message.Triple {
	want, observed := missingPathReason(reason), false
	if named != nil {
		observed = named(path)
		want = graph.LifecycleReasonPathMissing
		if observed {
			want = graph.LifecycleReasonFileDeleted
		}
	}
	for i := range group {
		cur := staleReason(group[i].Triples)
		if !isMarkedStale(group[i].Triples) || cur == graph.LifecycleReasonSymbolRemoved ||
			cur == graph.LifecycleReasonDeclarationRemoved ||
			(observed && cur == graph.LifecycleReasonPathMissing) {
			toMark = append(toMark, staleTriple(group[i].ID, want))
		}
	}
	return toMark
}

// decideLifecycleActionsNamed is decideLifecycleActions for a request naming
// observed deletes (decideRequest); named is nil for any other request. unnamed
// is non-nil only for a change-only request, and a path it reports is judged
// by its document's marker instead of stat (documentPresence). Each path is
// stat-ed once and each entity gets at most one action.
func decideLifecycleActionsNamed(inScope []gtypes.EntityState, reason string, named, unnamed func(path string) bool, stat func(path string) bool) (toMark []message.Triple, toClear []string, pathCount int) {
	if stat == nil {
		// Nothing to check liveness against — the source itself is gone, so
		// every in-scope entity is unconditionally stale.
		for i := range inScope {
			if isMarkedStale(inScope[i].Triples) {
				continue
			}
			toMark = append(toMark, staleTriple(inScope[i].ID, reason))
		}
		return toMark, toClear, 0
	}

	parentCounts := make(map[string]int)
	for _, entity := range inScope {
		if n, ok := tripleInt(entity.Triples, source.DocChunkCount); ok && n >= 0 {
			parentCounts[entity.ID] = n
		}
	}
	videos := keyframeListings(inScope)
	symbols := newContainmentJudge(inScope)
	byPath := groupByPresenceKey(inScope)
	pathCount = len(byPath)

	for path, group := range byPath {
		present, judged := pathPresence(path, group, unnamed, stat)
		if !judged {
			continue
		}
		if !present {
			toMark = markMissing(toMark, group, path, reason, named)
			continue
		}
		declarations, haveManifest := manifestListing(group)
		// The file is present, but a document that SHRANK leaves passages
		// behind that no filesystem check can see: every passage of a
		// ten-passage document that is now seven passages long still carries
		// the path of a file that is very much still there. The parent's
		// DocChunkCount is the only evidence, so liveness for a passage is
		// index < count rather than stat().
		for i := range group {
			if isSourceRemoved(group[i].Triples) {
				continue
			}
			if isDeclaredConfig(group[i]) {
				// A config entity of a manifest that is still here keeps that
				// manifest's path; only the manifest's current listing shows
				// whether the latest parse still declares it (#421 D1).
				toMark, toClear = judgeDeclared(group[i], declarations, haveManifest, toMark, toClear)
				continue
			}
			if isCodeSymbol(group[i].Triples) {
				// A symbol deleted from a file that is still here keeps that
				// file's path; only its declared parents show it is gone (#458).
				toMark, toClear = symbols.judge(group[i], toMark, toClear)
				continue
			}
			if parent, ok := keyframeParent(group[i].Triples); ok {
				mark, unmark := judgeKeyframe(group[i], parent, videos)
				if mark {
					toMark = append(toMark, staleTriple(group[i].ID, graph.LifecycleReasonKeyframeRemoved))
				}
				if unmark {
					toClear = append(toClear, group[i].ID)
				}
				continue
			}
			liveCount, haveCount := passageParentCount(group[i], parentCounts)
			marked := isMarkedStale(group[i].Triples)
			vanished := haveCount && isVanishedPassage(group[i].Triples, liveCount)
			switch {
			case vanished && !marked:
				toMark = append(toMark, staleTriple(group[i].ID, graph.LifecycleReasonPassageRemoved))
			case !vanished && marked:
				// Without the parent's count there is no evidence either way, so
				// clearing a passage's marker here would resurrect a genuinely
				// vanished passage whenever enumeration truncated before its
				// parent — and re-mark it on the next full pass. Absence of
				// evidence must not read as evidence of liveness.
				if !haveCount && isPassage(group[i].Triples) {
					continue
				}
				toClear = append(toClear, group[i].ID)
			}
		}
	}
	return toMark, toClear, pathCount
}

// keyframeListings collects, keyed by video ID, the keyframes every video in
// entities lists after a successful extraction (graph.KeyframeListing). A
// video whose latest extraction failed or was skipped lists nothing and is
// left out: it is no evidence.
func keyframeListings(entities []gtypes.EntityState) map[string]map[string]bool {
	videos := make(map[string]map[string]bool)
	for i := range entities {
		refs, ok := graph.KeyframeListing(entities[i].Triples)
		if !ok {
			continue
		}
		listed := make(map[string]bool, len(refs))
		for _, id := range refs {
			listed[id] = true
		}
		videos[entities[i].ID] = listed
	}
	return videos
}

// keyframeParent returns the video a keyframe belongs to, through its typed
// keyframe-of edge; ok is false for an entity that is not a keyframe.
func keyframeParent(triples []message.Triple) (string, bool) {
	for _, tr := range triples {
		if tr.Predicate == source.MediaKeyframeOf && tr.Datatype == message.EntityReferenceDatatype {
			if id, ok := tr.Object.(string); ok && id != "" {
				return id, true
			}
		}
	}
	return "", false
}

// judgeKeyframe decides a keyframe whose video file is present against its
// video's latest extraction (entity-staleness, D5). Only an ok extraction is
// evidence: one that does not list the keyframe marks it, one that lists it
// clears it. A failed or skipped extraction, or a video missing from the
// listing, is no evidence either way, so the keyframe is left as it is. The
// pass compares IDs, not counts, so a frame that moved at an equal count is
// still caught.
func judgeKeyframe(keyframe gtypes.EntityState, parent string, videos map[string]map[string]bool) (mark, unmark bool) {
	listing, ok := videos[parent]
	if !ok {
		return false, false
	}
	marked := isMarkedStale(keyframe.Triples)
	listed := listing[keyframe.ID]
	return !listed && !marked, listed && marked
}

// passageParentCount uses the producer's exact typed parent edge. Sharing a path
// does not grant another source or revision authority over a passage's liveness.
func passageParentCount(entity gtypes.EntityState, parentCounts map[string]int) (int, bool) {
	parent := ""
	for _, tr := range entity.Triples {
		if tr.Predicate == source.CodeBelongs && tr.Datatype == message.EntityReferenceDatatype {
			if value, ok := tr.Object.(string); ok {
				if parent != "" && parent != value {
					return 0, false
				}
				parent = value
			}
		}
	}
	if parent == "" {
		return 0, false
	}
	count, ok := parentCounts[parent]
	return count, ok
}

func isSourceRemoved(triples []message.Triple) bool {
	for _, tr := range triples {
		if tr.Predicate == source.EntityLifecycleStale && lifecycleReason(tr.Object) == graph.LifecycleReasonSourceRemoved {
			return true
		}
	}
	return false
}

// isPassage reports whether triples describe a passage rather than a parent
// document or a code entity, identified by carrying a chunk index at all.
func isPassage(triples []message.Triple) bool {
	_, ok := tripleInt(triples, source.DocChunkIndex)
	return ok
}

// isVanishedPassage reports whether triples describe a passage whose ordinal is
// at or beyond its parent's current passage count — i.e. a passage the document
// no longer has. An entity with no chunk index is not a passage and is never
// vanished by this rule.
func isVanishedPassage(triples []message.Triple, liveCount int) bool {
	idx, ok := tripleInt(triples, source.DocChunkIndex)
	return ok && idx >= liveCount
}

// tripleInt reads a numeric triple object. The producer emits a Go int, but
// these entities arrive back through a JSON query round trip, where that int is
// a float64 — so both must be accepted or every passage judgement silently
// fails closed and no phantom is ever marked.
func tripleInt(triples []message.Triple, predicate string) (int, bool) {
	for i := range triples {
		if triples[i].Predicate != predicate {
			continue
		}
		switch v := triples[i].Object.(type) {
		case int:
			return v, true
		case int64:
			return int(v), true
		case float64:
			return int(v), true
		case json.Number:
			n, err := v.Int64()
			return int(n), err == nil
		}
		return 0, false
	}
	return 0, false
}

// entityIDSystem extracts the system segment (index 3) from a 6-part entity
// ID: org.platform.domain.system.type.instance. Returns "" for a malformed ID.
func entityIDSystem(id string) string {
	parts := strings.SplitN(id, ".", 6)
	if len(parts) < 6 {
		return ""
	}
	return parts[2]
}

// isMarkedStale reports whether triples already carries the staleness marker.
func isMarkedStale(triples []message.Triple) bool {
	for i := range triples {
		if triples[i].Predicate == source.EntityLifecycleStale {
			return true
		}
	}
	return false
}

// pathOf returns an entity's backing artifact path, checked across the code,
// doc, config-file and media path predicates (an entity carries at most one).
func pathOf(triples []message.Triple) (string, bool) {
	for _, pred := range []string{semsourceast.CodePath, source.DocFilePath, source.ConfigFilePath, source.MediaFilePath} {
		if p := tripleString(triples, pred); p != "" {
			return p, true
		}
	}
	return "", false
}

// staleTriple builds the entity.lifecycle.stale marker triple.
func staleTriple(subject, reason string) message.Triple {
	return message.Triple{
		Subject:    subject,
		Predicate:  source.EntityLifecycleStale,
		Object:     reason,
		Source:     lifecycleEdgeSource,
		Timestamp:  time.Now(),
		Confidence: 1.0,
	}
}

// markStale reconciles one entity's lifecycle predicate group to exactly the
// marker triple, through the typed CAS mutation client. Reconcile (not append)
// makes re-marking idempotent by construction — the old add_batch path needed
// decideLifecycleActions' dedup guard to avoid duplicating markers; this does
// not, though the guard still spares round trips. One transport attempt; the
// framework never retries a mutation for the caller.
func markStale(ctx context.Context, mut lifecycleMutator, marker message.Triple) error {
	_, err := reconcileStale(ctx, mut, marker, "")
	return err
}

func reconcileStale(ctx context.Context, mut lifecycleMutator, marker message.Triple, requestID string) (projection.MutationReceipt, error) {
	receipt, err := mut.Reconcile(ctx, projection.ReconcileMutation{
		Contract: graph.SourceEntityContract().Name,
		Group:    graph.GroupLifecycle,
		EntityID: marker.Subject,
		Desired:  []message.Triple{marker},
		Metadata: projection.MutationMetadata{
			RequestID: requestID,
			Source:    lifecycleEdgeSource,
			Timestamp: marker.Timestamp,
		},
	})
	if err != nil {
		return receipt, fmt.Errorf("reconcile lifecycle marker on %s: %w", marker.Subject, err)
	}
	return receipt, nil
}

// clearStale reconciles one entity's lifecycle predicate group to empty. An
// entity_not_found outcome is benign here — an entity that no longer exists
// has nothing to clear — and is skipped without error, mirroring the old
// update lane's silent no-op on absent predicates. Every other failure
// surfaces distinctly and nothing here is retried. runLifecyclePass may re-run
// the whole pass against re-read state, never this call alone: on a
// revision_mismatch refusal (owner ruling on #424) and, for a seed sweep, on a
// transient failure (#741).
func clearStale(ctx context.Context, mut lifecycleMutator, id string) error {
	_, err := mut.Reconcile(ctx, projection.ReconcileMutation{
		Contract: graph.SourceEntityContract().Name,
		Group:    graph.GroupLifecycle,
		EntityID: id,
		Desired:  nil,
		Metadata: projection.MutationMetadata{
			Source:    lifecycleEdgeSource,
			Timestamp: time.Now(),
		},
	})
	if err != nil {
		if isEntityNotFound(err) {
			return nil
		}
		return fmt.Errorf("reconcile lifecycle clear on %s: %w", id, err)
	}
	return nil
}

// isEntityNotFound reports graph-ingest's classified entity_not_found, which
// the mutation client passes through from its exact read.
func isEntityNotFound(err error) bool {
	var ce *errs.ClassifiedError
	return errors.As(err, &ce) && ce.Code == gtypes.ErrorCodeEntityNotFound
}

func lifecycleReason(value any) string { reason, _ := value.(string); return reason }
