// Package rootlifecycle joins a filesystem source to the staleness pass
// (entity-staleness): it stamps each published state with its root's owner
// fact and triggers the pass for a root after the seed settles and on a watch
// delete or create. cfgfile-source carries the same logic inline; the three
// media sources share it here, and doc-source takes its request scope, owner
// and path match from it but sends its own sweeps.
package rootlifecycle

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/c360studio/semengine/natsclient"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/degraded"
	"github.com/c360studio/semsource/internal/workerjoin"
)

// triggerTimeout bounds the background NATS round trip triggering one pass.
const triggerTimeout = 30 * time.Second

// resendInterval is how long a refused seed sweep waits before it is sent again.
const resendInterval = 30 * time.Second

// Config describes one source's roots.
type Config struct {
	// Instance is the source's instance name; with the root it forms the
	// owner key.
	Instance string
	Org      string
	// Paths are the configured roots, as configured.
	Paths []string
	// Watching is false for a watch:false source, a frozen snapshot that
	// never goes stale, so its seed sweeps nothing.
	Watching bool
	// System is the system segment a root's entities carry.
	System func(root string) string
	// Publish sends one pass request.
	Publish func(context.Context, graph.LifecycleRunRequest) error
	Logger  *slog.Logger
	// Workers owns the background passes; the source's Stop joins it.
	Workers *workerjoin.Group
}

// Roots triggers the staleness pass for one source's roots.
type Roots struct {
	cfg Config
	// failing: staleness marking has stopped working (ADR-0011).
	failing degraded.Condition
}

// New returns the lifecycle helper for cfg.
func New(cfg Config) *Roots { return &Roots{cfg: cfg} }

// NATSPublisher sends pass requests over client.
func NATSPublisher(client *natsclient.Client) func(context.Context, graph.LifecycleRunRequest) error {
	return func(ctx context.Context, req graph.LifecycleRunRequest) error {
		_, err := graph.PublishLifecycleTrigger(ctx, client, req)
		return err
	}
}

// Owner is the owner key of one configured root, keyed by its absolute form
// so the stamp and the sweep agree.
func (r *Roots) Owner(root string) string {
	return graph.LifecycleOwner(r.cfg.Instance, absolute(root))
}

// Stamp writes the owner fact of the root state came from, so only that
// root's pass judges it. A state with no root is left alone.
func (r *Roots) Stamp(state *handler.EntityState) {
	if state == nil || state.Root == "" {
		return
	}
	state.Triples = append(state.Triples, graph.LifecycleOwnerTriple(state.ID, r.Owner(state.Root), state.UpdatedAt))
}

// Request scopes a pass to one root: the system its entities carry and the
// owner they were stamped with.
func (r *Roots) Request(root, reason string) graph.LifecycleRunRequest {
	return graph.LifecycleRunRequest{
		Org:      r.cfg.Org,
		Systems:  []string{r.cfg.System(root)},
		RootPath: absolute(root),
		Reason:   reason,
		Owner:    r.Owner(root),
	}
}

// SweepRoots are the roots the settled seed sweeps: every root of a watching
// source, none of a frozen one.
func (r *Roots) SweepRoots() []string {
	if !r.cfg.Watching {
		return nil
	}
	return r.cfg.Paths
}

// Sweep runs the pass for every root the settled seed sweeps, so a file
// deleted while the process was down is marked and one re-created is cleared.
// It returns once every sweep is accepted or ctx ends.
func (r *Roots) Sweep(ctx context.Context) {
	for _, root := range r.SweepRoots() {
		req := r.Request(root, graph.LifecycleReasonPathMissing)
		req.SeedSweep = true
		UntilAccepted(ctx, func() bool { return r.send(ctx, req) })
	}
}

// UntilAccepted calls send until it reports the request accepted, waiting
// resendInterval between calls, or until ctx ends. Nothing else repeats a seed
// sweep, so a refused one would be lost until the next restart.
func UntilAccepted(ctx context.Context, send func() bool) {
	for !send() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(resendInterval):
		}
	}
}

// RootsFor returns every distinct configured root that contains path, as
// configured, since the system slug is derived from the configured form. Two
// spellings of one directory that carry different systems are two roots: each
// published its own entities.
func (r *Roots) RootsFor(path string) []string {
	path = absolute(path)
	var roots []string
	seen := make(map[[2]string]bool, len(r.cfg.Paths))
	for _, p := range r.cfg.Paths {
		absRoot := absolute(p)
		key := [2]string{absRoot, r.cfg.System(p)}
		if seen[key] {
			continue
		}
		// Rel, not a prefix test: a "/" root would need the prefix "//".
		if rel, err := filepath.Rel(absRoot, path); err == nil && rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			seen[key] = true
			roots = append(roots, p)
		}
	}
	return roots
}

// TriggerFor runs the pass, in the background, for every root that contains
// path, so the watch loop never blocks on a full graph pass.
func (r *Roots) TriggerFor(ctx context.Context, path string) {
	for _, root := range r.RootsFor(path) {
		r.cfg.Workers.Go(func() { r.Run(ctx, root, graph.LifecycleReasonFileDeleted) })
	}
}

// Run sends one pass request and reports whether the staleness service
// accepted it. A failure is reported on the transition into it: while it
// fails, staleness marking has stopped.
func (r *Roots) Run(ctx context.Context, root, reason string) bool {
	return r.send(ctx, r.Request(root, reason))
}

func (r *Roots) send(ctx context.Context, req graph.LifecycleRunRequest) bool {
	runCtx, cancel := context.WithTimeout(ctx, triggerTimeout)
	defer cancel()
	if err := r.cfg.Publish(runCtx, req); err != nil {
		r.failing.Enter(r.cfg.Logger,
			"staleness lifecycle trigger is failing — retractions may linger",
			"root", req.RootPath, "reason", req.Reason, "error", err)
		return false
	}
	r.failing.Clear(r.cfg.Logger, "staleness lifecycle trigger recovered")
	return true
}

func absolute(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
