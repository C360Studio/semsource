package docsource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/c360studio/semsource/internal/sourceauthority"
	"github.com/c360studio/semsource/internal/workerjoin"
	"log/slog"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/retry"
	"github.com/c360studio/semengine/storage/objectstore"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/graph/prefixlist"
	"github.com/c360studio/semsource/handler"
	dochandler "github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/internal/degraded"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/linkvis"
	"github.com/c360studio/semsource/internal/rootlifecycle"
	"github.com/c360studio/semsource/internal/seedloss"
	"github.com/c360studio/semsource/internal/seedsup"
	"github.com/c360studio/semsource/internal/sourcestatus"
	source "github.com/c360studio/semsource/source/vocabulary"
	"github.com/c360studio/semsource/workspace"
)

// lifecycleTriggerTimeout bounds the background NATS round trip triggering a
// staleness lifecycle pass. Fire-and-forget from the watch loop's
// perspective — a missing or slow responder degrades staleness marking, it
// never blocks or fails ingestion.
const lifecycleTriggerTimeout = 30 * time.Second

// docSourceSchema defines the configuration schema for the doc-source component.
var docSourceSchema = component.GenerateConfigSchema(reflect.TypeOf(Config{}))

// sourceCfg is a minimal handler.SourceConfig adapter for the doc handler.
// It satisfies the handler.SourceConfig interface without coupling this package
// to the full semsource config model.
type sourceCfg struct {
	paths        []string
	watchEnabled bool
	coalesceMs   int
}

func (s *sourceCfg) GetType() string             { return "docs" }
func (s *sourceCfg) GetPath() string             { return "" }
func (s *sourceCfg) GetPaths() []string          { return s.paths }
func (s *sourceCfg) GetURL() string              { return "" }
func (s *sourceCfg) GetBranch() string           { return "" }
func (s *sourceCfg) IsWatchEnabled() bool        { return s.watchEnabled }
func (s *sourceCfg) GetKeyframeMode() string     { return "" }
func (s *sourceCfg) GetKeyframeInterval() string { return "" }
func (s *sourceCfg) GetSceneThreshold() float64  { return 0 }
func (s *sourceCfg) GetCoalesceMs() int          { return s.coalesceMs }

// Component implements the doc-source processor.
// It delegates all filesystem operations to the existing handler/doc package,
// which handles directory walking, content hashing, and fsnotify-based watching.
type Component struct {
	authority entityid.Authority
	name      string
	config    Config
	publisher *entitypub.Publisher
	// seedLoss attributes publisher loss to one seed pass; the publisher's
	// own counters are monotonic and so can never clear.
	seedLoss   seedloss.Tracker
	natsClient *natsclient.Client
	logger     *slog.Logger
	platform   types.PlatformMeta

	handler   *dochandler.Handler
	sourceCfg *sourceCfg

	// Lifecycle
	running   bool
	startTime time.Time
	mu        sync.RWMutex

	// seed supervises the asynchronous initial seed (internal/seedsup): Start
	// must return promptly or the framework's component-start barrier keeps the
	// HTTP and metrics listeners from binding (semstreams#867).
	seed seedsup.Supervisor

	// phase is the lifecycle phase the periodic reporter publishes; atomic
	// because the reporter goroutine samples it while Start mutates it.
	phase atomic.Value
	// statusPublishFailing is edge-triggered (ADR-0011): status reporting IS the
	// readiness surface, so a failure must be visible at the default level
	// without logging once per interval while it persists.
	statusPublishFailing degraded.Condition
	// pathsUnavailable: a source that cannot reach its configured paths seeds
	// nothing, silently, for the whole retry window.
	pathsUnavailable degraded.Condition
	// lifecycleFailing: staleness marking has stopped working.
	lifecycleFailing degraded.Condition

	// Metrics
	entitiesPublished atomic.Int64
	ingestErrors      atomic.Int64
	lastActivityMu    sync.RWMutex
	lastActivity      time.Time

	// distinct tracks distinct entity IDs for honest status counts
	// (publish counters inflate under periodic reindex — audit 2026-07-19).
	distinct *entitypub.DistinctTracker

	// passageCounts is the last published passage count per document path, used
	// to notice a document shrinking so vanished passages get marked promptly.
	// In-memory and therefore lossy across a restart on purpose — the lifecycle
	// pass is graph-derived and converges the same answer without it.
	passageCountMu sync.Mutex
	passageCounts  map[string]int

	// changes is what this process last published per entity, so only a
	// known content change reconciles (#336, D4).
	changes changeTracker

	// Background goroutine cancellation
	cancelFuncs []context.CancelFunc
	workers     workerjoin.Group

	// linkFacts records a frozen seed's link statements, which must be
	// visible in the graph before it asks for the links-only pass
	// (one-shot-relationship-links D4); nil when watching. Set by Start
	// before the seed runs. linkLister and linkSend replace the listing and
	// the request in tests (nil means natsClient); linkWait replaces the
	// wait's clock and timer.
	linkFacts  *linkvis.Facts
	linkLister prefixlist.Client
	linkSend   func(context.Context, graph.LifecycleRunRequest) error
	linkWait   func(*linkvis.Waiter)

	// roots is the per-root state of a watching source: seeding, watching and
	// sweeping (roots.go). Nil for a watch:false source.
	roots *rootSet
	// graph reads one entity by exact ID; nil without NATS.
	graph exactReader
	// Test seams, nil in production: lifecycleSend replaces the pass request,
	// now the sweep clock, sweepTicks the tickers and afterTick the end of
	// each tick's work (everyTick), readiness the startup wait's schedule, and beforeWatch runs after an indexed root was last seen
	// to exist and before its watch starts.
	lifecycleSend func(context.Context, graph.LifecycleRunRequest) error
	now           func() time.Time
	sweepTicks    func(loop string) <-chan time.Time
	afterTick     func(loop string)
	readiness     *retry.Config
	beforeWatch   func(root string)
}

// NewComponent creates a new doc-source processor component.
func NewComponent(rawConfig json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
	config := DefaultConfig()
	if err := json.Unmarshal(rawConfig, &config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	authority, err := sourceauthority.Resolve(deps.Platform, config.Org)
	if err != nil {
		return nil, err
	}

	pubOpts := []entitypub.Option{
		// Publish-boundary telemetry, keyed by instance so one stalled source
		// cannot hide behind healthy siblings. Registry is nil in tests.
		entitypub.WithMetrics(deps.MetricsRegistry, config.InstanceName),
	}
	var reader exactReader
	if deps.NATSClient != nil {
		// Every doc publish carries the entity's complete semsource set
		// (TestDocWatchRepublishCarriesTheCompleteGroupSet); markReconcile
		// limits the reconcile to known content changes (#336, D4).
		reconciler, err := entitypub.NewSourceReconciler(deps.NATSClient)
		if err != nil {
			return nil, fmt.Errorf("create source reconciler: %w", err)
		}
		pubOpts = append(pubOpts, entitypub.WithReconcile(reconciler))
		reader = reconciler
	}
	pub, err := entitypub.New(deps.NATSClient, deps.GetLogger(), pubOpts...)
	if err != nil {
		return nil, fmt.Errorf("create entity publisher: %w", err)
	}
	// A minimal handler so c.handler is never nil before Start; Start rebuilds it
	// with the wired body store (which needs a context to attach). The live
	// handler is the one built in Start.
	h := dochandler.NewWithAuthority(authority, dochandler.WithProject(config.Project))

	sc := &sourceCfg{
		paths:        config.Paths,
		watchEnabled: config.WatchEnabled,
		coalesceMs:   config.CoalesceMs,
	}

	c := &Component{
		authority:     authority,
		name:          "doc-source",
		config:        config,
		publisher:     pub,
		distinct:      entitypub.NewDistinctTracker(),
		natsClient:    deps.NATSClient,
		logger:        deps.GetLogger(),
		platform:      deps.Platform,
		handler:       h,
		sourceCfg:     sc,
		passageCounts: make(map[string]int),
		graph:         reader,
	}

	return c, nil
}

// Initialize prepares the component (no-op; preparation happens in NewComponent).
func (c *Component) Initialize() error {
	return nil
}

// Start performs the initial document ingest across all configured paths, then
// sets up fsnotify watching if WatchEnabled is true.
func (c *Component) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return fmt.Errorf("component already running")
	}
	if c.publisher == nil {
		c.mu.Unlock()
		return fmt.Errorf("entity publisher required")
	}
	c.mu.Unlock()

	// Assemble handler storage: the fusion verbatim-body store, so doc-context
	// hydrates passages by handle (ADR-062) and graph-embedding embeds the same
	// offloaded body via the shared StoreRegistry (ADR-063). One CONTENT blob,
	// two consumers — no separate large-content store.
	// The body store is required, not best-effort. Without it every passage
	// loses its handle and its embedding, so doc_context returns empty bodies
	// and the semantic index is empty of document text — while the component
	// reports itself healthy. That silent-degradation shape is the failure this
	// service has repeatedly had to remove, so an unavailable store fails
	// startup instead.
	bodyStore, err := objectstore.NewStoreWithConfig(ctx, c.natsClient, objectstore.Config{
		BucketName:   graph.BodyStoreBucket,
		InstanceName: graph.BodyStoreInstance,
	})
	if err != nil {
		return fmt.Errorf("doc-source requires the verbatim body store (bucket %q): %w",
			graph.BodyStoreBucket, err)
	}
	c.handler = dochandler.NewWithAuthority(c.authority,
		dochandler.WithProject(c.config.Project),
		dochandler.WithBodyStore(bodyStore, graph.BodyStoreInstance))

	runCtx := context.WithoutCancel(ctx)
	c.publisher.Start(runCtx)
	c.seedLoss.Begin(c.publisher.Lost())
	c.linkFacts = nil
	if !c.config.WatchEnabled {
		c.linkFacts = &linkvis.Facts{}
	}
	c.publishStatusReport(ctx, "ingesting")

	// Started before the seed, not after it, so progress is visible while the
	// initial ingest runs. Cancel is registered immediately — the seed can
	// return an error, and a reporter registered only on the success path would
	// leak on that return.
	progressCancel := c.startStatusReporter(runCtx)
	c.mu.Lock()
	c.cancelFuncs = append(c.cancelFuncs, progressCancel)
	c.mu.Unlock()

	c.logger.Info("Starting doc-source initial ingest",
		"paths", c.config.Paths,
		"org", c.config.Org,
		"watch_enabled", c.config.WatchEnabled)

	// Everything from here is unbounded — the path retry alone is ~30
	// attempts — so it runs in a supervised goroutine and Start returns.
	// Holding the lifecycle hook across it blocks the framework's
	// component-start barrier, which prevents the HTTP status and metrics
	// listeners from binding at all (semstreams#867).
	c.markRunning()
	c.seed.Start(runCtx, c.logger, c.runSeed)
	return nil
}

// markRunning marks the component live. Running means STARTED, not
// seeded — `phase` is what distinguishes those.
func (c *Component) markRunning() {
	c.mu.Lock()
	c.running = true
	c.startTime = time.Now()
	c.mu.Unlock()
}

// runSeed performs the initial ingest and everything sequenced after it.
// It runs in its own goroutine; a failure surfaces through the source's
// last_error and a WARN, because there is no longer a Start to fail.
func (c *Component) runSeed(ctx context.Context) error {
	if c.config.WatchEnabled {
		return c.seedWatchedRoots(ctx)
	}
	// Retry initial ingest — paths may not exist yet if a git clone is still
	// in progress (repo expansion pattern). We check IsPathReady rather than
	// just os.Stat because git clone creates the directory before populating it.
	if err := retry.Do(ctx, retry.Persistent(), func() error {
		for _, p := range c.config.Paths {
			if err := workspace.IsPathReady(p); err != nil {
				// Bounded by retry.Persistent (~30 attempts), but a source that
				// never reaches its paths seeds nothing at all — surface it once
				// rather than leaving the whole wait at Debug.
				c.pathsUnavailable.Enter(c.logger,
					"source paths are not available yet — seeding cannot start",
					"path", p, "error", err)
				return err
			}
		}
		return c.ingestOnce(ctx)
	}); err != nil {
		return fmt.Errorf("initial doc ingest failed: %w", err)
	}
	c.pathsUnavailable.Clear(c.logger, "source paths became available")

	c.logger.Info("Doc-source initial ingest complete",
		"paths", c.config.Paths,
		"entities_published", c.entitiesPublished.Load())

	c.publishStatusReport(ctx, "watching")
	c.reportWhenSettled(ctx)
	c.awaitLinkVisibility(ctx)
	return nil
}

// ingestOnce runs a single ingest pass over every configured root.
func (c *Component) ingestOnce(ctx context.Context) error { return c.ingest(ctx, c.sourceCfg) }

// ingest calls IngestEntityStates on the doc handler for src's roots and
// publishes each EntityPayload to NATS.
func (c *Component) ingest(ctx context.Context, src *sourceCfg) error {
	states, err := c.handler.IngestEntityStates(ctx, src, c.authority)
	if err != nil {
		c.ingestErrors.Add(1)
		return fmt.Errorf("doc handler ingest: %w", err)
	}

	for _, state := range states {
		// A cancelled pass stops at the next entity rather than publishing on.
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("doc ingest: %w", err)
		}
		c.stampOwner(state)
		payload, err := entitypub.PayloadFromState(state)
		if err != nil {
			c.logger.Warn("Invalid doc entity state",
				"id", state.ID,
				"error", err)
			c.ingestErrors.Add(1)
			continue
		}

		fp := c.markReconcile(payload)
		if err := c.publishEntity(ctx, payload); err != nil {
			c.logger.Warn("Failed to publish doc entity",
				"id", state.ID,
				"error", err)
			c.ingestErrors.Add(1)
			continue
		}
		c.changes.record(payload.ID, fp)

		c.entitiesPublished.Add(1)
		c.distinct.Observe(state.ID)
		c.updateLastActivity()
	}

	return nil
}

// handleChangeEvent processes a typed change event from the doc handler.
func (c *Component) handleChangeEvent(ctx context.Context, event handler.ChangeEvent) {
	c.logger.Debug("Doc-source change event received",
		"path", event.Path,
		"operation", event.Operation,
		"entity_states", len(event.EntityStates))

	if event.Operation == handler.OperationDelete {
		if c.deleteTriggersLifecycleRun() {
			c.triggerForPath(ctx, event.Path, graph.LifecycleReasonFileDeleted)
		}
		return
	}

	// Prefer pre-built EntityStates.
	if len(event.EntityStates) > 0 {
		for _, state := range event.EntityStates {
			c.stampOwner(state)
			payload, err := entitypub.PayloadFromState(state)
			if err != nil {
				stateID := ""
				if state != nil {
					stateID = state.ID
				}
				c.logger.Warn("Invalid doc entity state on change",
					"id", stateID,
					"error", err)
				c.ingestErrors.Add(1)
				continue
			}
			fp := c.markReconcile(payload)
			if err := c.publishEntity(ctx, payload); err != nil {
				c.logger.Warn("Failed to publish doc entity on change",
					"id", state.ID,
					"error", err)
				c.ingestErrors.Add(1)
				continue
			}
			c.changes.record(payload.ID, fp)
			c.entitiesPublished.Add(1)
			c.distinct.Observe(state.ID)
			c.updateLastActivity()
		}
		c.notePassageCount(ctx, event.Path, event.EntityStates)
		// A document that came back still carries the marker its deletion got:
		// the republish does not touch it, only a pass does (#456).
		if event.Operation == handler.OperationCreate && c.deleteTriggersLifecycleRun() {
			c.triggerForPath(ctx, event.Path, graph.LifecycleReasonPathMissing)
		}
		return
	}

	c.ingestErrors.Add(1)
	c.logger.Warn("Doc-source change event missing required EntityStates",
		"path", event.Path,
		"operation", event.Operation)
}

// lifecycleRoots scopes staleness passes to the configured roots: the owner
// fact, the request and the path match all come from the one helper, so the
// stamp and the sweep agree (#286, #457).
func (c *Component) lifecycleRoots() *rootlifecycle.Roots {
	instance := c.config.InstanceName
	if instance == "" {
		instance = "doc-source"
	}
	return rootlifecycle.New(rootlifecycle.Config{
		Instance: instance,
		Org:      c.config.Org,
		Paths:    c.config.Paths,
		System:   func(root string) string { return dochandler.SystemSlug(c.config.Project, root) },
	})
}

// stampOwner writes the owner fact of the root a document came from, so only
// that root's sweep judges it (#286). A state with no root carries none and is
// never judged by a sweep.
func (c *Component) stampOwner(state *handler.EntityState) { c.lifecycleRoots().Stamp(state) }

// publishEntity enqueues an EntityPayload for buffered publishing via entitypub.
func (c *Component) publishEntity(ctx context.Context, payload *graph.EntityPayload) error {
	c.linkFacts.Record(payload.ID, payload.TripleData)
	return c.publisher.Send(ctx, payload)
}

// awaitLinkVisibility ends a frozen seed's recording and, once the publisher
// has settled it, waits for its passages' mentions to be visible in the graph,
// then asks for one links-only pass (one-shot-relationship-links D4). A
// watched source asks for nothing here.
func (c *Component) awaitLinkVisibility(ctx context.Context) {
	facts := c.linkFacts
	if facts == nil {
		return
	}
	facts.Seal()
	send := c.linkSend
	if send == nil {
		send = func(ctx context.Context, req graph.LifecycleRunRequest) error {
			_, err := graph.PublishLifecycleTrigger(ctx, c.natsClient, req)
			return err
		}
	}
	var lister prefixlist.Client = c.linkLister
	if lister == nil {
		if c.natsClient == nil {
			return // no graph to list: a component built without NATS
		}
		lister = c.natsClient
	}
	w := linkvis.Waiter{Facts: facts, Client: lister, Org: c.authority.Org, Send: send, Logger: c.logger,
		Failing: &c.lifecycleFailing,
		// Report the links request's outcome at once (doc-links-status D2).
		Changed: func() { c.publishStatusReport(ctx, c.currentPhase()) }}
	if c.linkWait != nil {
		c.linkWait(&w)
	}
	c.workers.Go(func() { w.AfterSettled(ctx, c.publisher.WaitSettled) })
}

// notePassageCount records how many passages a document just published and
// announces scope to the lifecycle pass when that count DROPPED.
//
// A shrinking document is invisible to the pass's filesystem check — every
// passage of a ten-passage document that is now seven passages long still
// carries the path of a file that is still on disk — so the three orphans would
// otherwise keep serving deleted prose as current. The pass itself decides what
// is stale (index versus the parent's DocChunkCount); this only makes it prompt.
//
// The count is tracked in memory rather than read back from the graph, so the
// common edit costs no I/O at all. That makes it lossy across a restart by
// design: the pass is graph-derived and converges the same answer on its next
// run, which is exactly the division of labour the fast path assumes.
func (c *Component) notePassageCount(ctx context.Context, path string, states []*handler.EntityState) {
	passages := 0
	for _, st := range states {
		if st != nil && stateIsPassage(st) {
			passages++
		}
	}

	c.passageCountMu.Lock()
	if c.passageCounts == nil {
		// A Component assembled directly rather than through NewComponent still
		// has to survive a change event; a nil map here would panic on write.
		c.passageCounts = make(map[string]int)
	}
	previous, seen := c.passageCounts[path]
	c.passageCounts[path] = passages
	c.passageCountMu.Unlock()

	if !seen {
		// First sighting of this path — no previous count to compare against.
		return
	}
	if !c.deleteTriggersLifecycleRun() || passages >= previous {
		return
	}
	if len(c.rootsForPath(path)) == 0 {
		return
	}
	c.logger.Debug("document shrank; announcing scope so vanished passages are marked",
		"path", path, "was", previous, "now", passages)
	c.triggerForPath(ctx, path, graph.LifecycleReasonPassageRemoved)
}

// stateIsPassage reports whether an entity state is a passage rather than the
// parent document, read from the emitted DocType fact.
func stateIsPassage(state *handler.EntityState) bool {
	for i := range state.Triples {
		if state.Triples[i].Predicate == source.DocType {
			v, _ := state.Triples[i].Object.(string)
			return v == "passage"
		}
	}
	return false
}

// deleteTriggersLifecycleRun reports whether a delete event should announce
// scope to the staleness lifecycle pass. False only when watching is
// disabled — a frozen source (D5) never goes stale, so its vanished paths
// must never be marked. The fsnotify fan-in goroutine only runs when
// WatchEnabled is true anyway, so this is belt-and-suspenders, but it keeps
// the invariant directly unit-testable without a live fsnotify pipeline.
func (c *Component) deleteTriggersLifecycleRun() bool {
	return c.config.WatchEnabled
}

// rootsForPath returns every configured root that contains path, as
// configured. Roots may overlap — [root, root/sub] — and each containing root
// ingested its own view of the file, a distinct document owned by that root,
// so a lifecycle event must announce every one of them: sweeping only the
// first would leave the others' views current after the file is gone (#286).
func (c *Component) rootsForPath(path string) []string { return c.lifecycleRoots().RootsFor(path) }

// triggerForPath asks for a staleness pass (processor/supersession) for every
// root that contains path, in the background so the watch loop is never
// blocked. A refused request is sent again on the next tick.
func (c *Component) triggerForPath(ctx context.Context, path, reason string) {
	for _, root := range c.rootsForPath(path) {
		c.workers.Go(func() { c.trigger(ctx, root, reason) })
	}
}

func (c *Component) trigger(ctx context.Context, root, reason string) {
	if !c.requestPass(ctx, root, reason) {
		c.roots.resend(root)
	}
}

// requestPass sends one staleness request for root, as configured, and
// reports whether the staleness service accepted it.
func (c *Component) requestPass(ctx context.Context, root, reason string) bool {
	send := c.lifecycleSend
	if send == nil {
		send = rootlifecycle.NATSPublisher(c.natsClient)
	}
	runCtx, cancel := context.WithTimeout(ctx, lifecycleTriggerTimeout)
	defer cancel()
	if err := send(runCtx, c.lifecycleRoots().Request(root, reason)); err != nil {
		if ctx.Err() != nil {
			return false // stopping: a cancelled request is not a failing one
		}
		// When this fails, staleness marking stops and retracted entities
		// linger. Edge-triggered (ADR-0011).
		c.lifecycleFailing.Enter(c.logger,
			"staleness lifecycle trigger is failing — retractions may linger",
			"root", root, "reason", reason, "error", err)
		return false
	}
	c.lifecycleFailing.Clear(c.logger, "staleness lifecycle trigger recovered")
	return true
}

// updateLastActivity safely updates the last activity timestamp.
func (c *Component) updateLastActivity() {
	c.lastActivityMu.Lock()
	c.lastActivity = time.Now()
	c.lastActivityMu.Unlock()
}

// getLastActivity safely retrieves the last activity timestamp.
func (c *Component) getLastActivity() time.Time {
	c.lastActivityMu.RLock()
	defer c.lastActivityMu.RUnlock()
	return c.lastActivity
}

// setPhase records the phase the periodic reporter should publish.
func (c *Component) setPhase(phase string) { c.phase.Store(phase) }

// currentPhase returns the phase to report, defaulting to the seeding phase
// because the reporter now starts before the initial seed completes.
func (c *Component) currentPhase() string {
	if p, ok := c.phase.Load().(string); ok && p != "" {
		return p
	}
	return "ingesting"
}

// publishStatusReport sends a status report to the manifest component via NATS core.
// buildStatusReport assembles this source's status report. It is pure —
// no I/O and no phase mutation — so the field wiring, in particular the
// accepted/delivered/lost delivery figures, is directly assertable.
func (c *Component) buildStatusReport(phase string) sourcestatus.Report {
	return sourcestatus.Report{
		InstanceName: c.config.InstanceName,
		SourceType:   "docs",
		Phase:        phase,
		// doc-links-status D2: a source indexed once reports its links
		// request; a watched source reports nothing.
		DocLinks:    c.linkFacts.State(),
		EntityCount: c.distinct.Count(),
		// Delivery figures: acceptance is not arrival. OfferedTotal is what
		// this source handed to the publisher; DeliveredTotal is what the
		// publisher confirmed onto the stream; LostTotal is the difference
		// that never arrived (overflow drops + terminal failures).
		// Offered includes what the publisher refused on overflow: a drop is a
		// loss of an entity this source had, not a non-event. Counting only
		// accepted hand-offs would put drops in LostTotal but not here, and
		// the figures would not reconcile.
		OfferedTotal:   c.entitiesPublished.Load() + c.publisher.Dropped(),
		DeliveredTotal: c.publisher.Published(),
		LostTotal:      c.publisher.Lost(),
		SeedLost:       c.seedLoss.LostSince(c.publisher.Lost()),
		// The handler's refusals are documents whose ID cannot fit; they
		// publish nothing, so only this count shows them.
		ErrorCount: c.ingestErrors.Load() + c.publisher.Lost() + c.handler.RefusedCount(),
		TypeCounts: c.distinct.TypeCounts(),
		// Publisher distress: retrying against a refusing transport reports
		// no drops and no errors while being functionally stalled (#188).
		Backpressure: c.publisher.InBackpressure(),
		LastError:    c.seed.LastError(),
		Timestamp:    time.Now(),
	}
}

// reportWhenSettled publishes one more status report once the publisher has
// settled everything the seed handed it. The seed-end report is built straight
// after the last Send, so it can carry delivered < offered; without this the
// figures correct only on the periodic tick (#284). ctx is the seed context,
// which Stop cancels before it joins the workers.
func (c *Component) reportWhenSettled(ctx context.Context) {
	c.workers.Go(func() {
		if c.publisher.WaitSettled(ctx) == nil {
			c.publishStatusReport(ctx, c.currentPhase())
		}
	})
}

func (c *Component) publishStatusReport(ctx context.Context, phase string) {
	// Publishing a phase IS the transition, so the reporter's sampled phase can
	// never diverge from the last one published.
	c.setPhase(phase)
	report := c.buildStatusReport(phase)
	data, err := json.Marshal(report)
	if err != nil {
		c.logger.Warn("failed to marshal status report", "error", err)
		return
	}
	if err := c.natsClient.Publish(ctx, "semsource.internal.status", data); err != nil {
		// Status reporting IS the readiness surface: failing silently makes a
		// healthy component look stalled to every consumer, or vice versa.
		// Reported on the transition into failure, not once per interval.
		c.statusPublishFailing.Enter(c.logger,
			"status reporting is failing — readiness will go stale", "error", err)
		return
	}
	c.statusPublishFailing.Clear(c.logger, "status reporting recovered")
}

// startStatusReporter starts a goroutine that periodically re-publishes the
// component's status so the source-manifest component always has fresh data.
// Returns a cancel func that stops the goroutine.
func (c *Component) startStatusReporter(ctx context.Context) context.CancelFunc {
	rCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c.workers.Go(func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-rCtx.Done():
				return
			case <-ticker.C:
				// Sample the CURRENT phase: one reporter covers the seed and the
				// watch window, so a long seed is observable while it runs
				// instead of publishing status only at its two edges.
				c.publishStatusReport(rCtx, c.currentPhase())
			}
		}
	})
	return cancel
}

// Stop gracefully stops the component; ctx bounds the seed join and cleanup.
func (c *Component) Stop(ctx context.Context) error {
	c.mu.RLock()
	running := c.running
	c.mu.RUnlock()
	if !running {
		return nil
	}
	// No step returns early: the publisher is stopped whatever came before,
	// so what it still holds is counted rather than abandoned (#451). An
	// expired ctx makes its flush bound fire at once.
	var result error
	c.seed.Stop(ctx, c.logger)
	if err := ctx.Err(); err != nil {
		result = errors.Join(result, fmt.Errorf("join seed: %w", err))
	}
	c.mu.Lock()
	cancels := c.cancelFuncs
	c.cancelFuncs = nil
	c.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}

	if err := c.workers.Wait(ctx); err != nil {
		result = errors.Join(result, fmt.Errorf("join source workers: %w", err))
	}
	if err := c.publisher.Stop(ctx); err != nil {
		result = errors.Join(result, err)
	}
	if result != nil {
		return result
	}
	c.mu.Lock()
	c.running = false
	c.mu.Unlock()
	return nil
}

// Discoverable interface implementation

// InputPorts returns an empty slice — doc-source generates data from the filesystem.
func (c *Component) InputPorts() []component.Port {
	return []component.Port{}
}

// OutputPorts returns the configured output port definitions.
func (c *Component) OutputPorts() []component.Port {
	if c.config.Ports == nil {
		return []component.Port{}
	}

	ports := make([]component.Port, len(c.config.Ports.Outputs))
	for i, portDef := range c.config.Ports.Outputs {
		ports[i] = buildPort(portDef, component.DirectionOutput)
	}
	return ports
}

// buildPort creates a component.Port from a PortDefinition.
func buildPort(portDef component.PortDefinition, direction component.Direction) component.Port {
	return component.Port{
		Name:        portDef.Name,
		Direction:   direction,
		Required:    portDef.Required,
		Description: portDef.Description,
		Config:      portDef.Config,
	}
}

// ConfigSchema returns the configuration schema.
func (c *Component) ConfigSchema() component.ConfigSchema {
	return docSourceSchema
}

// Health returns the current health status.
func (c *Component) Health() component.HealthStatus {
	c.mu.RLock()
	running := c.running
	startTime := c.startTime
	c.mu.RUnlock()

	status, lastErr := component.HealthStopped, ""
	if running {
		status = component.HealthRunning
	}
	if running && c.lifecycleFailing.Active() {
		// Degraded, not unhealthy: an unhealthy component makes the whole
		// service not ready, and the source still answers. The WARN that
		// entered the condition carries the cause (ADR-0011).
		status, lastErr = component.HealthDegraded, "staleness lifecycle work is failing or past its bound; doc links may be missing"
	}

	return component.HealthStatus{
		Healthy:    running,
		LastCheck:  time.Now(),
		ErrorCount: int(c.ingestErrors.Load() + c.publisher.Lost()),
		Uptime:     time.Since(startTime),
		Status:     status,
		LastError:  lastErr,
	}
}

// DataFlow returns current data flow metrics.
func (c *Component) DataFlow() component.FlowMetrics {
	return component.FlowMetrics{
		MessagesPerSecond: 0,
		BytesPerSecond:    0,
		ErrorRate:         0,
		LastActivity:      c.getLastActivity(),
	}
}
