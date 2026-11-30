package videosource

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/sourceauthority"
	"github.com/c360studio/semsource/internal/workerjoin"
	"log/slog"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	videohandler "github.com/c360studio/semsource/handler/video"
	"github.com/c360studio/semsource/internal/degraded"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/rootlifecycle"
	"github.com/c360studio/semsource/internal/seedloss"
	"github.com/c360studio/semsource/internal/seedsup"
	"github.com/c360studio/semsource/internal/sourcestatus"
	source "github.com/c360studio/semsource/source/vocabulary"
	"github.com/c360studio/semsource/storage/filestore"
)

// videoSourceSchema defines the configuration schema for the video-source component.
var videoSourceSchema = component.GenerateConfigSchema(reflect.TypeOf(Config{}))

// sourceCfg is a minimal handler.SourceConfig adapter for the video handler.
// It satisfies the handler.SourceConfig interface without coupling this package
// to the full semsource config model.
type sourceCfg struct {
	paths            []string
	watchEnabled     bool
	coalesceMs       int
	keyframeMode     string
	keyframeInterval string
	sceneThreshold   float64
}

func (s *sourceCfg) GetType() string             { return "video" }
func (s *sourceCfg) GetPath() string             { return "" }
func (s *sourceCfg) GetPaths() []string          { return s.paths }
func (s *sourceCfg) GetURL() string              { return "" }
func (s *sourceCfg) GetBranch() string           { return "" }
func (s *sourceCfg) IsWatchEnabled() bool        { return s.watchEnabled }
func (s *sourceCfg) GetKeyframeMode() string     { return s.keyframeMode }
func (s *sourceCfg) GetKeyframeInterval() string { return s.keyframeInterval }
func (s *sourceCfg) GetSceneThreshold() float64  { return s.sceneThreshold }
func (s *sourceCfg) GetCoalesceMs() int          { return s.coalesceMs }

// Component implements the video-source processor.
// It delegates all filesystem operations to the existing handler/video package,
// which handles directory walking, ffprobe metadata extraction, keyframe extraction,
// and fsnotify-based watching. When FileStoreRoot is configured, binary content
// is stored in the local filesystem via filestore.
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

	handler   *videohandler.Handler
	sourceCfg *sourceCfg
	fileStore *filestore.Store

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

	// Metrics
	entitiesPublished atomic.Int64
	ingestErrors      atomic.Int64
	lastActivityMu    sync.RWMutex
	lastActivity      time.Time

	// distinct tracks distinct entity IDs for honest status counts
	// (publish counters inflate under periodic reindex — audit 2026-07-19).
	distinct *entitypub.DistinctTracker

	// lifecycle joins this source to the staleness pass: the owner fact on
	// every published state and the per-root triggers (entity-staleness).
	lifecycle *rootlifecycle.Roots

	// keyframeSets is the keyframe ID set each video, by entity ID, last
	// published after a successful extraction. Kept in memory and lost on
	// restart: the seed's sweep converges what a restart forgets.
	keyframeSetMu sync.Mutex
	keyframeSets  map[string][]string

	// Background goroutine cancellation
	cancelFuncs []context.CancelFunc
	workers     workerjoin.Group
}

// NewComponent creates a new video-source processor component.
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

	// Build handler options; start with org for entity ID construction.
	opts := []videohandler.Option{videohandler.WithAuthority(authority)}

	// Wire binary storage when a root directory is configured.
	var fs *filestore.Store
	if config.FileStoreRoot != "" {
		s, err := filestore.New(config.FileStoreRoot, true)
		if err != nil {
			return nil, fmt.Errorf("create file store: %w", err)
		}
		fs = s
		opts = append(opts, videohandler.WithStore(s))
	}

	h := videohandler.New(opts...)

	sc := &sourceCfg{
		paths:            config.Paths,
		watchEnabled:     config.WatchEnabled,
		coalesceMs:       config.CoalesceMs,
		keyframeMode:     config.KeyframeMode,
		keyframeInterval: config.KeyframeInterval,
		sceneThreshold:   config.SceneThreshold,
	}

	pubOpts := []entitypub.Option{
		// Publish-boundary telemetry, keyed by instance so one stalled source
		// cannot hide behind healthy siblings. Registry is nil in tests.
		entitypub.WithMetrics(deps.MetricsRegistry, config.InstanceName),
	}
	if deps.NATSClient != nil {
		// Every video-source publish carries the entity's complete semsource set
		// (TestWatchPublishCarriesTheSeedGroupSet); the seed and store-write
		// faults are marked SkipReconcile (#336).
		reconciler, err := entitypub.NewSourceReconciler(deps.NATSClient)
		if err != nil {
			return nil, fmt.Errorf("create source reconciler: %w", err)
		}
		pubOpts = append(pubOpts, entitypub.WithReconcile(reconciler))
	}
	pub, err := entitypub.New(deps.NATSClient, deps.GetLogger(), pubOpts...)
	if err != nil {
		return nil, fmt.Errorf("create entity publisher: %w", err)
	}

	c := &Component{
		authority:  authority,
		name:       "video-source",
		config:     config,
		publisher:  pub,
		distinct:   entitypub.NewDistinctTracker(),
		natsClient: deps.NATSClient,
		logger:     deps.GetLogger(),
		platform:   deps.Platform,
		handler:    h,
		sourceCfg:  sc,
		fileStore:  fs,
	}

	instance := config.InstanceName
	if instance == "" {
		instance = "video-source"
	}
	c.lifecycle = rootlifecycle.New(rootlifecycle.Config{
		Instance: instance,
		Org:      authority.Org,
		Paths:    config.Paths,
		Watching: config.WatchEnabled,
		System:   entityid.SystemSlug,
		Publish:  rootlifecycle.NATSPublisher(deps.NATSClient),
		Logger:   c.logger,
		Workers:  &c.workers,
	})

	return c, nil
}

// Initialize prepares the component (no-op; preparation happens in NewComponent).
func (c *Component) Initialize() error {
	return nil
}

// Start performs the initial video ingest across all configured paths, then
// sets up fsnotify watching if WatchEnabled is true.
func (c *Component) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return fmt.Errorf("component already running")
	}
	c.mu.Unlock()

	runCtx := context.WithoutCancel(ctx)
	c.publisher.Start(runCtx)

	c.seedLoss.Begin(c.publisher.Lost())
	c.publishStatusReport(ctx, "ingesting")

	// Started before the seed, not after it, so progress is visible while the
	// initial ingest runs. Cancel is registered immediately — the seed can
	// return an error, and a reporter registered only on the success path would
	// leak on that return.
	progressCancel := c.startStatusReporter(runCtx)
	c.mu.Lock()
	c.cancelFuncs = append(c.cancelFuncs, progressCancel)
	c.mu.Unlock()

	// The initial ingest is unbounded, so it runs in a supervised goroutine
	// and Start returns. Holding the lifecycle hook across it blocks the
	// framework's component-start barrier, which prevents the HTTP status and
	// metrics listeners from binding at all (semstreams#867).
	c.markRunning()
	c.seed.Start(runCtx, c.logger, c.runSeed)
	return nil
}

// markRunning marks the component live. Running means STARTED, not seeded —
// `phase` is what distinguishes those.
func (c *Component) markRunning() {
	c.mu.Lock()
	c.running = true
	c.startTime = time.Now()
	c.mu.Unlock()
}

// runSeed performs the initial ingest and everything sequenced after it. A
// failure surfaces through last_error and a WARN, because there is no
// longer a Start to fail.
func (c *Component) runSeed(ctx context.Context) error {
	c.logger.Info("Starting video-source initial ingest",
		"paths", c.config.Paths,
		"org", c.config.Org,
		"watch_enabled", c.config.WatchEnabled,
		"keyframe_mode", c.config.KeyframeMode,
		"keyframe_interval", c.config.KeyframeInterval)

	if err := c.ingestOnce(ctx); err != nil {
		return fmt.Errorf("initial video ingest failed: %w", err)
	}

	c.logger.Info("Video-source initial ingest complete",
		"paths", c.config.Paths,
		"entities_published", c.entitiesPublished.Load())

	c.publishStatusReport(ctx, "watching")
	c.reportWhenSettled(ctx)

	cancel := c.startWatching(ctx)

	c.mu.Lock()
	if cancel != nil {
		c.cancelFuncs = append(c.cancelFuncs, cancel)
	}
	// The status reporter is already running (started before the seed).
	c.mu.Unlock()

	return nil
}

// ingestOnce runs a single ingest pass: calls IngestEntityStates on the video
// handler and publishes each EntityState directly as a graph.EntityPayload,
// bypassing the normalizer entirely.
func (c *Component) ingestOnce(ctx context.Context) error {
	states, err := c.handler.IngestEntityStates(ctx, c.sourceCfg, c.authority)
	if err != nil {
		c.ingestErrors.Add(1)
		return fmt.Errorf("video handler ingest: %w", err)
	}

	for _, state := range states {
		// A cancelled pass stops at the next entity rather than publishing on.
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("video ingest: %w", err)
		}
		c.lifecycle.Stamp(state)
		payload, err := entityStateToPayload(state)
		if err != nil {
			c.logger.Warn("Invalid video entity state",
				"id", state.ID,
				"error", err)
			c.ingestErrors.Add(1)
			continue
		}
		// The seed is a first pass: this process has not seen the content
		// change, so it does not reconcile (#336, D4).
		payload.SkipReconcile = true
		if err := c.publishEntity(ctx, payload); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
				return fmt.Errorf("video ingest: %w", err)
			}
			c.logger.Warn("Failed to publish video entity",
				"id", state.ID,
				"error", err)
			c.ingestErrors.Add(1)
			continue
		}
		c.entitiesPublished.Add(1)
		c.distinct.Observe(state.ID)
		c.updateLastActivity()
	}
	c.noteKeyframeSets(ctx, states)

	return nil
}

// startWatching starts a goroutine that fans in fsnotify events from all watched
// paths and re-publishes changed video entities. Returns the cancel func for
// the watch goroutine, or nil if watching is disabled or setup fails.
func (c *Component) startWatching(ctx context.Context) context.CancelFunc {
	watchCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))

	changeCh, err := c.handler.Watch(watchCtx, c.sourceCfg)
	if err != nil {
		c.logger.Warn("Failed to start video watcher, skipping watch",
			"paths", c.config.Paths,
			"error", err)
		cancel()
		return nil
	}

	if changeCh == nil {
		// Watch returned nil channel — WatchEnabled is false.
		cancel()
		return nil
	}

	c.logger.Info("Video-source fsnotify watching started", "paths", c.config.Paths)

	c.workers.JoinOnStop(func(joinCtx context.Context) error { return workerjoin.Channel(joinCtx, changeCh) })
	c.workers.Go(func() {
		for {
			select {
			case <-watchCtx.Done():
				return
			case event, ok := <-changeCh:
				if !ok {
					return
				}
				c.handleChangeEvent(watchCtx, event)
			}
		}
	})

	return cancel
}

// handleChangeEvent processes a change event from the video handler's watch channel.
// It uses event.EntityStates (populated by enrichEvent when org is set) so that
// no normalizer pass is needed.
func (c *Component) handleChangeEvent(ctx context.Context, event handler.ChangeEvent) {
	c.logger.Debug("Video-source change event received",
		"path", event.Path,
		"operation", event.Operation,
		"entity_states", len(event.EntityStates))

	// A deleted file's entity stays in the graph; the staleness pass marks
	// it once it finds the file gone, and a create (a re-created file, or an
	// editor's save by rename) clears that mark. A plain modify needs no
	// pass: the file is still there.
	if event.Operation == handler.OperationDelete {
		c.lifecycle.TriggerFor(ctx, event.Path)
		return
	}
	// The create's pass fires after its republish is queued, narrowing the
	// window in which the pass races this event's own writes.
	if event.Operation == handler.OperationCreate {
		defer c.lifecycle.TriggerFor(ctx, event.Path)
	}

	// A watch event is content this process saw change, so it reconciles,
	// unless a store write failed and a reference it normally carries is
	// missing (#336). Conservative: one fault skips the whole event.
	// The pass for a changed keyframe set fires after the republish is queued.
	defer c.noteKeyframeSets(ctx, event.EntityStates)
	faulted := videohandler.StoreFaulted(event.Entities)
	for _, state := range event.EntityStates {
		// A cancelled pass stops at the next entity rather than publishing on.
		if err := ctx.Err(); err != nil {
			return
		}
		c.lifecycle.Stamp(state)
		payload, err := entityStateToPayload(state)
		if err != nil {
			c.logger.Warn("Invalid video entity state on change",
				"id", state.ID,
				"error", err)
			c.ingestErrors.Add(1)
			continue
		}
		payload.SkipReconcile = faulted
		if err := c.publishEntity(ctx, payload); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
				return
			}
			c.logger.Warn("Failed to publish video entity on change",
				"id", state.ID,
				"error", err)
			c.ingestErrors.Add(1)
			continue
		}
		c.entitiesPublished.Add(1)
		c.distinct.Observe(state.ID)
		c.updateLastActivity()
	}
}

// noteKeyframeSets records each video's keyframe set after a successful
// extraction and triggers the staleness pass for the video's root when the
// set differs from the one last published for it.
//
// A keyframe an edit drops still carries the path of a video that is present,
// so no filesystem check sees it; the pass judges it against the video's list
// (entity-staleness, D5) and this only makes that prompt. It compares sets,
// not counts, so a frame that moved at an equal count triggers too. The first
// sighting of a video has nothing to compare, and a failed or skipped
// extraction publishes no set, so neither triggers nor replaces the last one.
func (c *Component) noteKeyframeSets(ctx context.Context, states []*handler.EntityState) {
	for _, state := range states {
		if state == nil || state.Root == "" || !extractionOK(state) {
			continue
		}
		set := keyframeRefs(state)
		c.keyframeSetMu.Lock()
		if c.keyframeSets == nil {
			c.keyframeSets = make(map[string][]string)
		}
		previous, seen := c.keyframeSets[state.ID]
		c.keyframeSets[state.ID] = set
		c.keyframeSetMu.Unlock()
		if !seen || slices.Equal(previous, set) {
			continue
		}
		root := state.Root
		c.workers.Go(func() { c.lifecycle.Run(ctx, root, graph.LifecycleReasonKeyframeRemoved) })
	}
}

// extractionOK reports a video state whose latest keyframe extraction was ok.
func extractionOK(state *handler.EntityState) bool {
	for _, tr := range state.Triples {
		if tr.Predicate == source.MediaKeyframeExtraction {
			return tr.Object == source.KeyframeExtractionOK
		}
	}
	return false
}

// keyframeRefs returns the keyframe IDs a video state references, sorted.
func keyframeRefs(state *handler.EntityState) []string {
	refs := []string{}
	for _, tr := range state.Triples {
		if tr.Predicate == source.MediaKeyframe {
			if id, ok := tr.Object.(string); ok {
				refs = append(refs, id)
			}
		}
	}
	slices.Sort(refs)
	return refs
}

// entityStateToPayload converts a handler.EntityState to a graph.EntityPayload
// for publication to the NATS graph ingestion stream.
func entityStateToPayload(state *handler.EntityState) (*graph.EntityPayload, error) {
	return entitypub.PayloadFromState(state)
}

// publishEntity enqueues an EntityPayload for buffered publishing via the entity publisher.
func (c *Component) publishEntity(ctx context.Context, payload *graph.EntityPayload) error {
	return c.publisher.Send(ctx, payload)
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
		SourceType:   "video",
		Phase:        phase,
		EntityCount:  c.distinct.Count(),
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
		ErrorCount:     c.ingestErrors.Load() + c.publisher.Lost(),
		TypeCounts:     c.distinct.TypeCounts(),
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
//
// Once settled, a watching source also sweeps every root, so a file deleted
// while this process was down is marked and one re-created is cleared.
func (c *Component) reportWhenSettled(ctx context.Context) {
	c.workers.Go(func() {
		if c.publisher.WaitSettled(ctx) != nil {
			return
		}
		c.publishStatusReport(ctx, c.currentPhase())
		c.lifecycle.Sweep(ctx)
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

// InputPorts returns an empty slice — video-source generates data from the filesystem.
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
	return videoSourceSchema
}

// Health returns the current health status.
func (c *Component) Health() component.HealthStatus {
	c.mu.RLock()
	running := c.running
	startTime := c.startTime
	c.mu.RUnlock()

	status := "stopped"
	if running {
		status = "running"
	}

	return component.HealthStatus{
		Healthy:    running,
		LastCheck:  time.Now(),
		ErrorCount: int(c.ingestErrors.Load() + c.publisher.Lost()),
		Uptime:     time.Since(startTime),
		Status:     status,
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
