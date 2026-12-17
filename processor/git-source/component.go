package gitsource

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
	"sync"
	"sync/atomic"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/retry"
	"github.com/c360studio/semengine/types"

	srcconfig "github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	githandler "github.com/c360studio/semsource/handler/git"
	"github.com/c360studio/semsource/internal/degraded"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/seedloss"
	"github.com/c360studio/semsource/internal/seedsup"
	"github.com/c360studio/semsource/internal/sourcestatus"
	"github.com/c360studio/semsource/workspace"
)

// gitSourceSchema defines the configuration schema for the git-source component.
var gitSourceSchema = component.GenerateConfigSchema(reflect.TypeOf(Config{}))

// sourceCfg is a minimal handler.SourceConfig adapter for the git handler.
// It satisfies the handler.SourceConfig interface without importing the handler
// package directly in this file.
type sourceCfg struct {
	path         string
	repoURL      string
	branch       string
	watchEnabled bool
}

func (s *sourceCfg) GetType() string             { return "git" }
func (s *sourceCfg) GetPath() string             { return s.path }
func (s *sourceCfg) GetPaths() []string          { return nil }
func (s *sourceCfg) GetURL() string              { return s.repoURL }
func (s *sourceCfg) GetBranch() string           { return s.branch }
func (s *sourceCfg) IsWatchEnabled() bool        { return s.watchEnabled }
func (s *sourceCfg) GetKeyframeMode() string     { return "" }
func (s *sourceCfg) GetKeyframeInterval() string { return "" }
func (s *sourceCfg) GetSceneThreshold() float64  { return 0 }

// Component implements the git-source processor.
// It delegates all repository operations to the existing handler/git package,
// which handles local path resolution, remote cloning, commit log walking,
// and change detection via polling.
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

	handler   *githandler.Handler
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

	// Metrics
	entitiesPublished atomic.Int64
	ingestErrors      atomic.Int64
	lastActivityMu    sync.RWMutex
	lastActivity      time.Time

	// distinct tracks distinct entity IDs for honest status counts
	// (publish counters inflate under periodic reindex — audit 2026-07-19).
	distinct *entitypub.DistinctTracker

	// Background goroutine cancellation
	cancelFuncs []context.CancelFunc
	workers     workerjoin.Group
}

// NewComponent creates a new git-source processor component.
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

	pollInterval, err := time.ParseDuration(config.PollInterval)
	if err != nil {
		// Validate() already caught malformed durations, but be defensive.
		return nil, fmt.Errorf("parse poll_interval: %w", err)
	}

	h := githandler.New(githandler.Config{
		PollInterval: pollInterval,
		MaxCommits:   config.MaxCommits,
		WorkspaceDir: config.WorkspaceDir,
		// Read here, never carried in the configuration (#272).
		Token:          srcconfig.GitToken(),
		TokenHosts:     srcconfig.GitTokenHosts(),
		Authority:      authority,
		BranchSlug:     config.BranchSlug,
		SkipSubmodules: config.Submodules != nil && !*config.Submodules,
		Logger:         deps.GetLogger(),
	})

	watchEnabled := config.WatchEnabled == nil || *config.WatchEnabled
	sc := &sourceCfg{
		path:         config.RepoPath,
		repoURL:      config.RepoURL,
		branch:       config.Branch,
		watchEnabled: watchEnabled,
	}

	pub, err := entitypub.New(deps.NATSClient, deps.GetLogger(),
		// Publish-boundary telemetry, keyed by instance so one stalled source
		// cannot hide behind healthy siblings. Registry is nil in tests.
		entitypub.WithMetrics(deps.MetricsRegistry, config.InstanceName))
	if err != nil {
		return nil, fmt.Errorf("create entity publisher: %w", err)
	}

	c := &Component{
		authority:  authority,
		name:       "git-source",
		config:     config,
		publisher:  pub,
		distinct:   entitypub.NewDistinctTracker(),
		natsClient: deps.NATSClient,
		logger:     deps.GetLogger(),
		platform:   deps.Platform,
		handler:    h,
		sourceCfg:  sc,
	}

	return c, nil
}

// Initialize prepares the component (no-op; preparation happens in NewComponent).
func (c *Component) Initialize() error {
	return nil
}

// Start performs the initial git ingest, then starts polling for new commits.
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

	repoDesc := c.config.RepoPath
	if repoDesc == "" {
		repoDesc = c.config.RepoURL
	}

	c.logger.Info("Starting git-source initial ingest",
		"repo", repoDesc,
		"org", c.config.Org,
		"branch", c.config.Branch)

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
	repoDesc := c.config.RepoPath
	if repoDesc == "" {
		repoDesc = c.config.RepoURL
	}

	// Retry initial ingest — the repo filesystem may not be ready yet if
	// a Docker volume mount is still settling or a clone is in progress.
	// retry.Do swallows interim errors, so we log each failed attempt at WARN
	// so operators can see why seeding is taking time instead of staring at a
	// silent status counter ticking up.
	var attempt atomic.Int32
	// seed is handed straight to the poll loop: its first poll compares
	// against the HEAD this ingest built from, on its checkout (#549).
	var seed githandler.Seed
	if err := retry.Do(ctx, retry.Persistent(), func() error {
		n := attempt.Add(1)
		if c.config.RepoPath != "" {
			if err := workspace.IsRepoReady(c.config.RepoPath); err != nil {
				c.logger.Warn("git-source: repo not ready — retrying",
					"repo", c.config.RepoPath,
					"attempt", n,
					"error", err)
				return err
			}
		}
		s, err := c.ingestOnce(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return err // stopped, not failing: no retry WARN
			}
			// A directory inside another repository is not transient
			// noise: show it on last_error while the retry waits for a
			// clone to land there (#507).
			if errors.Is(err, workspace.ErrNotRepoRoot) {
				c.seed.RecordAttempt(err)
			}
			c.logger.Warn("git-source: initial ingest attempt failed — retrying",
				"repo", repoDesc,
				"attempt", n,
				"error", err)
			return err
		}
		c.seed.RecordAttempt(nil)
		seed = s
		return nil
	}); err != nil {
		return fmt.Errorf("initial git ingest failed after %d attempts: %w", attempt.Load(), err)
	}

	c.logger.Info("Git-source initial ingest complete",
		"repo", repoDesc,
		"entities_published", c.entitiesPublished.Load())

	c.publishStatusReport(ctx, "watching")
	c.reportWhenSettled(ctx)

	cancel := c.startPolling(ctx, seed)

	c.mu.Lock()
	if cancel != nil {
		c.cancelFuncs = append(c.cancelFuncs, cancel)
	}
	// The status reporter is already running (started before the seed).
	c.mu.Unlock()

	return nil
}

// ingestOnce runs a single ingest pass: calls the git handler to produce
// typed EntityState values with vocabulary-predicate triples, then publishes
// each as an EntityPayload to NATS — no normalizer pass required. On success
// it returns the checkout and HEAD the states were built from, for
// startPolling; a single failed publication is counted and does not fail the
// pass.
func (c *Component) ingestOnce(ctx context.Context) (githandler.Seed, error) {
	states, seed, err := c.handler.IngestSeed(ctx, c.sourceCfg, c.authority)
	if err != nil {
		c.ingestErrors.Add(1)
		return githandler.Seed{}, fmt.Errorf("git handler ingest: %w", err)
	}

	for _, state := range states {
		// A cancelled pass stops at the next entity rather than publishing on.
		if err := ctx.Err(); err != nil {
			return githandler.Seed{}, fmt.Errorf("git ingest: %w", err)
		}
		payload, err := entitypub.PayloadFromState(state)
		if err != nil {
			c.logger.Warn("Invalid git entity state",
				"id", state.ID,
				"error", err)
			c.ingestErrors.Add(1)
			continue
		}

		if err := c.publishEntity(ctx, payload); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
				return githandler.Seed{}, fmt.Errorf("git ingest: %w", err)
			}
			c.logger.Warn("Failed to publish git entity",
				"id", state.ID,
				"error", err)
			c.ingestErrors.Add(1)
			continue
		}

		c.entitiesPublished.Add(1)
		c.distinct.Observe(state.ID)
		c.updateLastActivity()
	}

	return seed, nil
}

// startPolling starts a goroutine that watches for HEAD changes and re-ingests
// on each commit, from the seed's checkout and HEAD. Returns the cancel func
// for the polling goroutine, or nil if watch setup fails.
func (c *Component) startPolling(ctx context.Context, seed githandler.Seed) context.CancelFunc {
	pollCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))

	changeCh, err := c.handler.WatchSeeded(pollCtx, c.sourceCfg, seed)
	if err != nil {
		c.logger.Warn("Failed to start git polling watcher, skipping watch",
			"repo", c.config.RepoPath,
			"url", c.config.RepoURL,
			"error", err)
		cancel()
		return nil
	}

	if changeCh == nil {
		// Watch returned nil channel — watching disabled or not applicable.
		cancel()
		return nil
	}

	pollInterval, _ := time.ParseDuration(c.config.PollInterval)
	c.logger.Info("Git-source polling started",
		"interval", pollInterval)

	c.workers.JoinOnStop(func(joinCtx context.Context) error { return workerjoin.Channel(joinCtx, changeCh) })
	c.workers.Go(func() {
		for {
			select {
			case <-pollCtx.Done():
				return
			case event, ok := <-changeCh:
				if !ok {
					return
				}
				c.handleChangeEvent(pollCtx, event)
			}
		}
	})

	return cancel
}

// handleChangeEvent processes a change event from the git handler's watch channel.
// When the event carries EntityStates (the normalizer-free path), they are
// published directly. This is the expected path for git-source watch events
// when cfg.Org is configured.
func (c *Component) handleChangeEvent(ctx context.Context, event handler.ChangeEvent) {
	c.logger.Debug("Git-source change event received",
		"path", event.Path,
		"operation", event.Operation,
		"entity_states", len(event.EntityStates))

	for _, state := range event.EntityStates {
		// A cancelled pass stops at the next entity rather than publishing on.
		if err := ctx.Err(); err != nil {
			return
		}
		payload, err := entitypub.PayloadFromState(state)
		if err != nil {
			c.logger.Warn("Invalid git entity state on change",
				"id", state.ID,
				"error", err)
			c.ingestErrors.Add(1)
			continue
		}

		if err := c.publishEntity(ctx, payload); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
				return
			}
			c.logger.Warn("Failed to publish git entity on change",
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

// publishEntity enqueues an EntityPayload for buffered delivery to NATS.
// Send waits for buffer space until the send timeout or ctx ends.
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

// submoduleStates classifies the handler's latest probe for the status
// report. States: materialized, unmaterialized (declared and pinned but the
// tree is empty — the silently-missing-code case), excluded_by_config
// (submodules: false), declared_but_absent (stale .gitmodules entry with no
// gitlink), beyond_cap (nesting deeper than the inventory cap).
func (c *Component) submoduleStates() []sourcestatus.SubmoduleStatus {
	return classifySubmodules(c.handler.SubmoduleInventory(),
		c.config.Submodules != nil && !*c.config.Submodules)
}

// classifySubmodules maps a probe inventory to status states. skip reflects
// the submodules:false opt-out, which turns unmaterialized into
// excluded_by_config — deliberate absence, distinguishable from unexpected.
func classifySubmodules(inv *workspace.SubmoduleInventory, skip bool) []sourcestatus.SubmoduleStatus {
	if inv == nil {
		return nil
	}
	var out []sourcestatus.SubmoduleStatus
	for _, s := range inv.Submodules {
		st := sourcestatus.SubmoduleStatus{Path: s.Path}
		if len(s.SHA) >= 12 {
			st.SHA = s.SHA[:12]
		}
		switch {
		case s.Materialized:
			st.State = "materialized"
		case s.SHA == "":
			st.State = "declared_but_absent"
		case skip:
			st.State = "excluded_by_config"
		default:
			st.State = "unmaterialized"
		}
		out = append(out, st)
	}
	for _, p := range inv.BeyondCap {
		out = append(out, sourcestatus.SubmoduleStatus{Path: p, State: "beyond_cap"})
	}
	return out
}

// publishStatusReport sends a status report to the manifest component via NATS core.
// buildStatusReport assembles this source's status report. It is pure —
// no I/O and no phase mutation — so the field wiring, in particular the
// accepted/delivered/lost delivery figures, is directly assertable.
func (c *Component) buildStatusReport(phase string) sourcestatus.Report {
	fresh := c.handler.Freshness()
	var fetchedAt *time.Time
	if !fresh.FetchedAt.IsZero() {
		fetchedAt = &fresh.FetchedAt
	}
	return sourcestatus.Report{
		InstanceName: c.config.InstanceName,
		SourceType:   "git",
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
		ErrorCount:     c.ingestErrors.Load() + c.handler.WatchErrorCount() + c.publisher.Lost(),
		TypeCounts:     c.distinct.TypeCounts(),
		// The no-silent-entity-loss posture applied to inputs: every declared
		// submodule path and its state, so missing trees are visible on every
		// status surface instead of silently absent from the graph.
		Submodules: c.submoduleStates(),
		// Publisher distress: retrying against a refusing transport reports
		// no drops and no errors while being functionally stalled (#188).
		Backpressure: c.publisher.InBackpressure(),
		// Freshness (#541): the commit the states were built from and handed
		// to publication, and a URL-only source's last successful fetch.
		HeadCommit:  fresh.Head,
		LastFetchAt: fetchedAt,
		LastError:   lastError(fresh, c.seed.LastError()),
		Timestamp:   time.Now(),
	}
}

// watchFailed is the status code of a failed poll after the seed completed,
// the producer side of source-manifest's WatchFailed.
const watchFailed = "WATCH_FAILED"

// lastError reports the active poll failure when there is one, otherwise the
// seed supervisor's error. A running source never holds both: a successful
// seed clears its error before the watch starts, and an exhausted seed never
// starts it.
func lastError(fresh githandler.Freshness, seedErr *seedsup.Error) *seedsup.Error {
	if fresh.PollError == "" {
		return seedErr
	}
	return &seedsup.Error{Code: watchFailed, Message: fresh.PollError, Timestamp: fresh.PollErrorAt}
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

// InputPorts returns an empty slice — git-source generates data from git repositories.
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
	return gitSourceSchema
}

// Health returns the current health status.
func (c *Component) Health() component.HealthStatus {
	c.mu.RLock()
	running := c.running
	startTime := c.startTime
	c.mu.RUnlock()

	status := component.HealthStopped
	if running {
		status = component.HealthRunning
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
