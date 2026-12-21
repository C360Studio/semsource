package supersession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/sourceauthority"
	"github.com/c360studio/semsource/internal/workerjoin"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/fusion"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semengine/storage/storeregistry"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/degraded"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/graphstatus"
)

// Component runs the versioned-source correspondence and supersession pass.
type Component struct {
	authority entityid.Authority
	name      string
	config    Config
	client    *natsclient.Client
	// graphStatus reads ADR-083 readiness envelopes from GRAPH_STATUS, which
	// replaced the removed graph.index.query.status request/reply.
	graphStatus *graphstatus.Reader
	logger      *slog.Logger

	// storeRegistry is the shared {StorageInstance → store} resolver (ADR-063),
	// injected via deps; nil in standalone/tests, where the body resolver falls
	// back to attaching its own objectstore over the CONTENT bucket.
	storeRegistry *storeregistry.Registry

	// configuredVersions maps each project to the sorted, distinct versions
	// the enabled ast-source watch paths declared at boot. Only the factory
	// sets it, from the composition root's snapshot; raw component config
	// cannot, so no configured value is ever offered as a source's version.
	// A version diff that misses names these as values to retry with; it
	// never decides whether a diff runs.
	//
	// shortcut: boot snapshot, so a version retained from a source removed
	// since boot is diffable but not named; read the live source set when
	// source removal projects (it is unavailable today).
	configuredVersions map[string][]string

	mu           sync.RWMutex
	running      bool
	stopping     bool
	startTime    time.Time
	publisher    *entitypub.Publisher
	queryClient  *prefixQuerier
	mutClient    lifecycleMutator
	triggerSub   *natsclient.Subscription
	diffSub      *natsclient.Subscription
	lifecycleSub *natsclient.Subscription
	sourceSub    *natsclient.Subscription
	linksSub     *natsclient.Subscription
	bodyResolver *fusion.BodyResolver
	cancel       context.CancelFunc
	lastRun      time.Time
	lastStats    passStats

	// runGate serializes every lifecycle owner with cancellation-aware admission.
	runGate requestGate
	workers workerjoin.Group

	// lifecycle holds accepted lifecycle requests for the one worker Start
	// runs (design D2); lifecycleFailing reports a failing pass, which no
	// requester hears about, edge-triggered (ADR-0011).
	lifecycle        lifecycleQueue
	lifecycleFailing degraded.Condition
	// staleSeen maps each entity this component believes carries
	// entity.lifecycle.stale to the owner fact it was seen with, so a pass can
	// judge one the prefix listing omitted (readOmittedStale, #424). Only
	// lifecycleAttempt and what it calls touch it, always with runGate held,
	// whose token hand-off orders one pass's accesses before the next's. It is
	// not capped, and holds IDs and owners only: an ID leaves when a pass in
	// its scope clears it or reads it gone or unmarked, so the IDs of a system
	// no later pass covers stay for the life of the process.
	staleSeen map[string]string
	// shared is the listing the last pass left for the waiting requests it
	// covers, nil when there is none (#733). Only the lifecycle worker and the
	// pass it runs touch it.
	shared *passListing
	// Test seams, nil in production: onLifecyclePass observes every finished
	// pass, onLifecycleStat every path probe, and beforeLifecycleAdmit runs
	// between a request's validation and its admission to the queue.
	// indexRetryWait is the pause before a re-run on revision_not_reached;
	// NewComponent sets it, and a test component built directly waits none.
	indexRetryWait time.Duration
	// entityHead replaces entityStatesHead's JetStream read in tests.
	entityHead           func(context.Context) (uint64, error)
	onLifecyclePass      func(graph.LifecycleRunRequest, graph.LifecycleRunResponse, error)
	onLifecycleStat      func(path string)
	beforeLifecycleAdmit func()
	// now replaces the links-only clock's time in tests; linksBound shortens
	// the links-only bound; onLifecycleSettled runs once a dequeued request's
	// outcome is settled; clockAfter replaces the links-only clock's timer;
	// onLinksWatched runs after each clock evaluation with the time it judged
	// by and when it evaluates next.
	now                func() time.Time
	linksBound         time.Duration
	onLifecycleSettled func(graph.LifecycleRunRequest)
	clockAfter         func(time.Duration) <-chan time.Time
	onLinksWatched     func(at, next time.Time)

	// links is the links-only work owed and its clock's state (D5).
	links linksOwed
}

// NewComponent constructs the supersession component from raw config and deps.
func NewComponent(rawConfig json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
	config := DefaultConfig()
	if err := json.Unmarshal(rawConfig, &config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	authority, err := sourceauthority.Resolve(deps.Platform, "")
	if err != nil {
		return nil, err
	}
	prefix := authority.Org + "." + authority.Platform
	if config.Prefix != "" && config.Prefix != prefix && !strings.HasPrefix(config.Prefix, prefix+".") {
		return nil, fmt.Errorf("supersession prefix must stay within deployment authority %s", prefix)
	}
	if config.Prefix == "" {
		config.Prefix = prefix
	}
	return &Component{
		authority:      authority,
		name:           "supersession",
		config:         config,
		client:         deps.NATSClient,
		graphStatus:    graphstatus.New(deps.NATSClient),
		logger:         deps.GetLogger(),
		storeRegistry:  deps.StoreRegistry,
		indexRetryWait: indexRetryWait,
	}, nil
}

// Initialize prepares the component (no-op).
func (c *Component) Initialize() error { return nil }

// Start wires the entity publisher and query client, subscribes to the run
// trigger, and optionally starts the periodic ticker.
func (c *Component) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return fmt.Errorf("component already running")
	}
	// Requests left from a previous run were discarded with it (design D4).
	// Reopened before the lifecycle subscription exists, so nothing accepted
	// at this boot is lost.
	c.lifecycle.open()
	c.links.reset()
	c.stopping = false
	c.mu.Unlock()

	pub, err := entitypub.New(c.client, c.logger)
	if err != nil {
		return fmt.Errorf("create entity publisher: %w", err)
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	pub.Start(runCtx)
	c.mu.Lock()
	c.publisher = pub
	c.mu.Unlock()

	q := &prefixQuerier{client: c.client}
	mut, err := projection.NewMutationClient(projection.MutationClientConfig{
		NATS:      c.client,
		Contracts: []projection.Contract{graph.SourceEntityContract()},
		Timeout:   lifecycleMutationTimeout,
	})
	if err != nil {
		cancel()
		return fmt.Errorf("create mutation client: %w", err)
	}

	resolver, err := c.buildBodyResolver(ctx)
	if err != nil {
		cancel()
		return fmt.Errorf("build body resolver: %w", err)
	}

	sub, diffSub, lifecycleSub, err := c.subscribeHandlers(ctx, runCtx)
	if err != nil {
		cancel()
		return err
	}

	c.mu.Lock()
	c.publisher = pub
	c.queryClient = q
	c.mutClient = mut
	c.triggerSub = sub
	c.diffSub = diffSub
	c.lifecycleSub = lifecycleSub
	c.bodyResolver = resolver
	c.cancel = cancel
	c.running = true
	c.startTime = time.Now()
	c.mu.Unlock()

	c.logger.Info("supersession listening for run requests", "subject", c.config.triggerSubject())
	c.logger.Info("supersession listening for version-diff queries", "subject", versionDiffSubject)
	c.logger.Info("supersession listening for lifecycle-run requests", "subject", graph.LifecycleTriggerSubject)

	c.workers.Go(func() { c.runLifecycleWorker(runCtx, q) })
	c.workers.Go(func() { c.runLinksClock(runCtx) })

	if d := c.config.intervalDuration(); d > 0 {
		c.workers.Go(func() { c.periodic(runCtx, d) })
		c.logger.Info("supersession periodic pass enabled", "interval", d.String())
	}
	return nil
}

// subscribeHandlers registers the five request/reply subscriptions Start
// needs (the correspondence-pass trigger, the version-diff query, and the
// staleness lifecycle-run and source projection triggers, and the links status). Each acquired handle
// remains owned by the component if a later acquisition fails; the manager cancels failed Start and
// calls Stop to drain those handles within its cleanup deadline. runCtx is the
// component's run context, which a triggered pass publishes under.
func (c *Component) subscribeHandlers(ctx, runCtx context.Context) (sub, diffSub, lifecycleSub *natsclient.Subscription, err error) {
	subject := c.config.triggerSubject()
	sub, err = c.client.SubscribeForRequests(ctx, subject, func(reqCtx context.Context, _ []byte) ([]byte, error) {
		stats, runErr := c.runPass(reqCtx, runCtx)
		if runErr != nil {
			return nil, runErr
		}
		return json.Marshal(stats)
	})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("subscribe %s: %w", subject, err)
	}

	c.mu.Lock()
	c.triggerSub = sub
	c.mu.Unlock()

	diffSub, err = c.client.SubscribeForRequests(ctx, versionDiffSubject,
		func(reqCtx context.Context, body []byte) ([]byte, error) {
			return c.serveDiff(reqCtx, body)
		})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("subscribe %s: %w", versionDiffSubject, err)
	}

	c.mu.Lock()
	c.diffSub = diffSub
	c.mu.Unlock()

	lifecycleSub, err = c.client.SubscribeForRequests(ctx, graph.LifecycleTriggerSubject,
		func(reqCtx context.Context, body []byte) ([]byte, error) {
			return c.handleLifecycleRun(reqCtx, body)
		})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("subscribe %s: %w", graph.LifecycleTriggerSubject, err)
	}

	c.mu.Lock()
	c.lifecycleSub = lifecycleSub
	c.mu.Unlock()
	sourceSub, sourceErr := c.client.SubscribeForRequests(ctx, sourceProjectionSubject, c.handleSourceProjection)
	if sourceErr != nil {
		return nil, nil, nil, fmt.Errorf("subscribe %s: %w", sourceProjectionSubject, sourceErr)
	}
	c.mu.Lock()
	c.sourceSub = sourceSub
	c.mu.Unlock()
	linksSub, linksErr := c.client.SubscribeForRequests(ctx, graph.LinksStatusSubject, c.handleLinksStatus)
	if linksErr != nil {
		return nil, nil, nil, fmt.Errorf("subscribe %s: %w", graph.LinksStatusSubject, linksErr)
	}
	c.mu.Lock()
	c.linksSub = linksSub
	c.mu.Unlock()
	return sub, diffSub, lifecycleSub, nil
}

// periodic runs the pass on a fixed interval until the context is cancelled.
func (c *Component) periodic(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := c.runPass(ctx, ctx); err != nil {
				c.logger.Warn("supersession periodic pass failed", "error", err)
			}
		}
	}
}

// runPass executes one correspondence + supersession pass: enumerate versioned
// code entities, group and order them, compute lineage edges, and publish only
// the additive delta. Read-and-append only — never retracts or overwrites — and
// idempotent via diffNew. Passes are serialized (runGate). ctx bounds the
// pass's admission and enumeration; runCtx, the component's run context, is
// the one its edge publishes wait on, so a caller's deadline ending on a full
// buffer cannot refuse edges uncounted — only Stop ends those waits.
func (c *Component) runPass(ctx, runCtx context.Context) (passStats, error) {
	release, err := c.runGate.acquire(ctx)
	if err != nil {
		return passStats{}, err
	}
	defer release()

	c.mu.RLock()
	q := c.queryClient
	c.mu.RUnlock()
	if q == nil {
		return passStats{}, fmt.Errorf("supersession not started")
	}

	entities, truncated, err := q.queryPrefixAll(ctx, c.config.Prefix, c.config.maxEntities())
	if err != nil {
		return passStats{}, fmt.Errorf("enumerate entities: %w", err)
	}
	if truncated {
		c.logger.Warn("supersession enumeration hit max_entities cap; correspondence groups "+
			"split across the cap will have incomplete lineage this pass",
			"max_entities", c.config.maxEntities())
	}

	cands := make([]candidate, 0, len(entities))
	existing := make(map[string][]message.Triple, len(entities))
	for i := range entities {
		cand, ok := candidateFromEntity(entities[i])
		if !ok {
			continue
		}
		cands = append(cands, cand)
		existing[cand.id] = entities[i].Triples
	}

	desired, stats := desiredEdges(groupByCorrespondence(cands))
	stats.Entities = len(cands)
	stats.Truncated = truncated

	delta := diffNew(desired, existing)
	updated := c.publishDelta(runCtx, delta)

	c.mu.Lock()
	c.lastRun = time.Now()
	c.lastStats = stats
	c.mu.Unlock()

	c.logger.Info("supersession pass complete",
		"entities", stats.Entities,
		"groups", stats.Groups,
		"corresponding", stats.Corresponding,
		"supersedes", stats.Supersedes,
		"changed", stats.Changed,
		"incomparable", stats.Incomparable,
		"entities_updated", updated)
	return stats, nil
}

// publishDelta appends each entity's fresh lineage triples via the entity
// publisher (the graph.ingest.entity merge path). One EntityPayload per entity
// carries only the delta triples — no ontology re-stamp (the target is already
// classified) and an operational indexing profile (the ingest merge keeps the
// target's original profile). Returns the number of entities updated.
func (c *Component) publishDelta(ctx context.Context, delta map[string][]message.Triple) int {
	c.mu.RLock()
	pub := c.publisher
	c.mu.RUnlock()
	if pub == nil {
		return 0
	}

	updated := 0
	for id, triples := range delta {
		payload := &graph.EntityPayload{
			ID:                  id,
			TripleData:          triples,
			UpdatedAt:           time.Now(),
			IndexingProfileHint: graph.IndexingProfileControl,
		}
		if err := entitypub.ValidatePayload(payload); err != nil {
			c.logger.Warn("invalid supersession edge payload; skipping", "id", id, "error", err)
			continue
		}
		if err := pub.Send(ctx, payload); err != nil {
			c.logger.Warn("supersession edge publish dropped", "id", id, "error", err)
			continue
		}
		updated++
	}
	return updated
}

// Stop cancels the periodic loop, unsubscribes, and flushes the publisher.
func (c *Component) Stop(ctx context.Context) error {
	c.mu.Lock()
	c.stopping = true
	cancel := c.cancel
	subs := []*natsclient.Subscription{c.diffSub, c.lifecycleSub, c.sourceSub, c.linksSub, c.triggerSub}
	pub := c.publisher
	c.mu.Unlock()
	// Sealed before the worker is cancelled: from here a lifecycle request is
	// refused rather than accepted into a queue nothing will run.
	c.lifecycle.close()
	if cancel != nil {
		cancel()
	}
	var result error
	for _, sub := range subs {
		if sub != nil {
			result = errors.Join(result, sub.Drain(ctx))
		}
	}
	// No step returns early: the publisher is stopped whatever came before,
	// so what it still holds is counted rather than abandoned (#451).
	if err := c.workers.Wait(ctx); err != nil {
		result = errors.Join(result, fmt.Errorf("join supersession worker: %w", err))
	}
	// Direct projectors are synchronous callers, outside subscription/worker
	// ownership. After sealing admission, this gate joins every accepted call.
	if release, err := c.runGate.acquire(ctx); err != nil {
		result = errors.Join(result, fmt.Errorf("join supersession projection: %w", err))
	} else {
		defer release()
	}
	if pub != nil {
		result = errors.Join(result, pub.Stop(ctx))
	}
	if result != nil {
		return result
	}
	c.mu.Lock()
	c.cancel = nil
	c.diffSub = nil
	c.lifecycleSub = nil
	c.sourceSub = nil
	c.linksSub = nil
	c.triggerSub = nil
	c.publisher = nil
	c.queryClient = nil
	c.mutClient = nil
	c.running = false
	c.mu.Unlock()
	return nil
}

// InputPorts implements component.Discoverable.
func (c *Component) InputPorts() []component.Port {
	defs := sourceProjectionPorts()
	ports := make([]component.Port, len(defs))
	for i, d := range defs {
		ports[i] = component.Port{Name: d.Name, Direction: component.DirectionInput, Required: d.Required,
			Description: d.Description, Config: d.Config}
	}
	return ports
}

// OutputPorts implements component.Discoverable.
func (c *Component) OutputPorts() []component.Port {
	if c.config.Ports == nil {
		return []component.Port{}
	}
	ports := make([]component.Port, len(c.config.Ports.Outputs))
	for i, portDef := range c.config.Ports.Outputs {
		ports[i] = component.Port{
			Name:        portDef.Name,
			Direction:   component.DirectionOutput,
			Required:    portDef.Required,
			Description: portDef.Description,
			Config:      portDef.Config,
		}
	}
	return ports
}

// ConfigSchema implements component.Discoverable.
func (c *Component) ConfigSchema() component.ConfigSchema {
	return supersessionSchema
}

// Health implements component.Discoverable.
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
		Healthy:   running,
		LastCheck: time.Now(),
		Uptime:    time.Since(startTime),
		Status:    status,
		LastError: lastErr,
	}
}

// DataFlow implements component.Discoverable.
func (c *Component) DataFlow() component.FlowMetrics {
	return component.FlowMetrics{}
}

// RequestSubjects returns every NATS request/reply subject this component
// serves, for the subject-ownership guard. See sourcemanifest.RequestSubjects.
func RequestSubjects() []string {
	return []string{versionDiffSubject, sourceProjectionSubject, graph.LinksStatusSubject}
}
