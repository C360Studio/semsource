package sourcemanifest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semsource/internal/degraded"
	"github.com/c360studio/semsource/internal/graphstatus"
	"github.com/c360studio/semsource/internal/workerjoin"
	"github.com/nats-io/nats.go"
)

const (
	// manifestSubject is the NATS subject for publishing manifest events.
	manifestSubject = "graph.ingest.manifest"

	// querySubject is the NATS subject for request/reply source queries.
	querySubject = "graph.query.sources"

	// summaryQuerySubject is the NATS subject for on-demand summary queries.
	//
	// This is graph.query.SOURCE_summary, not graph.query.summary. The substrate's
	// graph-query serves graph.query.summary with a different payload
	// (graph.SummaryData), and both components run in one SemSource process — so
	// while source-manifest also subscribed there, the reply was a race between
	// two shapes and the subject had no contract. The consumer integration guide
	// always assigned graph.query.summary to graph-query; SemSource was the
	// squatter. Consumers wanting this payload use this subject or
	// GET /source-manifest/summary.
	summaryQuerySubject = "graph.query.sourceSummary"
)

// Component implements the source-manifest processor.
// On startup it serves the manifest on graph.query.sources and the predicate
// schema on graph.query.predicates (and over HTTP) from memory, then broadcasts
// both to the GRAPH stream. The broadcasts are best-effort: one the stream
// refuses (a GRAPH at its cap answers 10077) is retried in the background until
// it is delivered or the component stops, so a full stream never stops the
// process (#399). It also aggregates status reports from source components and
// publishes ingestion status to consumers.
type Component struct {
	name   string
	config Config
	// heartbeatFailing: the heartbeat is the liveness signal, so its loss must
	// be visible without logging once per interval (ADR-0011).
	heartbeatFailing degraded.Condition
	// manifestBroadcastFailing and predicatesBroadcastFailing log a refused
	// start-time broadcast once on entry and once on delivery, not per retry.
	manifestBroadcastFailing   degraded.Condition
	predicatesBroadcastFailing degraded.Condition
	// publishStream is a test seam over the GRAPH stream publish. Production
	// leaves it nil and publishes through client.
	publishStream func(ctx context.Context, subject string, data []byte) error
	// broadcastBackoffMin and broadcastBackoffMax bound the retry delay of a
	// refused start-time broadcast. Zero means 500 ms and 10 s.
	broadcastBackoffMin time.Duration
	broadcastBackoffMax time.Duration
	client              *natsclient.Client
	logger              *slog.Logger
	// readinessRequest is a test seam for the two bounded index-status probes
	// used by the workbench capability document. Production leaves it nil and
	// reads GRAPH_STATUS through graphStatus instead.
	readinessRequest readinessRequestFunc
	readinessTimeout time.Duration
	// linksRequest is a test seam for the staleness service's links status
	// (graph.LinksStatusSubject); production leaves it nil and asks client.
	linksRequest func(context.Context) ([]byte, error)
	// graphStatus reads ADR-083 readiness envelopes from the GRAPH_STATUS KV
	// bucket. It replaces the removed graph.index.query.status request/reply.
	graphStatus *graphstatus.Reader

	// Manifest query
	querySub     *natsclient.Subscription
	responseData []byte // pre-marshaled manifest for HTTP and NATS responses
	// manifestMu guards responseData and the underlying sources slice
	// (config.Sources is stable post-Start, but the canonical "what's
	// configured" list is mutated by ingest Add/Remove).
	manifestMu      sync.RWMutex
	manifestSources []ManifestSource

	// Status aggregation
	aggregator     *statusAggregator
	statusSub      *natsclient.Subscription
	statusQuerySub *natsclient.Subscription
	statusData     []byte // pre-marshaled latest status for HTTP and NATS
	// statusBuilt is a test seam: refreshStatus calls it between building a
	// snapshot and storing it. Nil outside tests.
	statusBuilt  func()
	statusMu     sync.RWMutex
	seedComplete bool
	// removedSources guards against in-flight periodic reports from
	// deregistered components resurrecting phantom status entries. Cleared
	// per-instance on re-add. Guarded by statusMu.
	removedSources map[string]struct{}
	// discovery is the latest runtime discovery check, served on every
	// status snapshot. Nil when no source discovers. Guarded by statusMu.
	discovery *DiscoveryStatus

	// Predicate schema
	predicatesQuerySub *natsclient.Subscription
	predicatesData     []byte // pre-marshaled predicate schema for HTTP and NATS

	// Summary query
	summaryQuerySub *natsclient.Subscription

	// Ingest API (graph.ingest.add/remove + HTTP POST/DELETE/GET /sources).
	// ingestCfg is nil until RegisterIngestHandlers runs (host wires it after
	// Start); the HTTP façade handlers read it at request time and 503 while nil.
	// Guarded by c.mu.
	desiredMu  requestGate // serializes desired component and next-boot manifest writes
	ingestSubs []*natsclient.Subscription
	ingestCfg  *IngestHandlerConfig

	// Background goroutine cancellation
	cancelFuncs []context.CancelFunc
	workers     workerjoin.Group

	running   bool
	startTime time.Time
	mu        sync.RWMutex
}

// NewComponent creates a new source-manifest component.
func NewComponent(rawConfig json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
	config := DefaultConfig()
	if err := json.Unmarshal(rawConfig, &config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return &Component{
		name:        "source-manifest",
		config:      config,
		client:      deps.NATSClient,
		logger:      deps.GetLogger(),
		graphStatus: graphstatus.New(deps.NATSClient),
	}, nil
}

// Initialize prepares the component (no-op).
func (c *Component) Initialize() error { return nil }

// Start serves the manifest and predicate schema, broadcasts both to GRAPH
// (best-effort: a refused broadcast is retried in the background, never
// returned), then begins listening for source status reports and serving
// queries.
func (c *Component) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return fmt.Errorf("component already running")
	}
	c.mu.Unlock()

	if err := c.startManifest(ctx); err != nil {
		return err
	}
	if err := c.startPredicateSchema(ctx); err != nil {
		return err
	}
	if err := c.startStatusAggregation(ctx); err != nil {
		return err
	}

	c.mu.Lock()
	c.running = true
	c.startTime = time.Now()
	c.mu.Unlock()
	if c.ingestCfg != nil {
		if err := c.RegisterIngestHandlers(ctx, *c.ingestCfg); err != nil {
			return fmt.Errorf("start source management: %w", err)
		}
		if len(c.ingestCfg.Discovery) > 0 {
			cancel := c.startDiscoveryCheck(ctx, c.ingestCfg.Discovery, discoveryInterval(c.ingestCfg.Discovery))
			c.mu.Lock()
			c.cancelFuncs = append(c.cancelFuncs, cancel)
			c.mu.Unlock()
		}
	}
	return nil
}

// startManifest sets up the manifest query handler, then broadcasts the
// manifest.
func (c *Component) startManifest(ctx context.Context) error {
	c.manifestMu.Lock()
	c.manifestSources = append([]ManifestSource(nil), c.config.Sources...)
	c.manifestMu.Unlock()
	if _, err := c.marshalManifest(); err != nil {
		return err
	}

	sub, err := c.client.SubscribeForRequests(ctx, querySubject, func(_ context.Context, _ []byte) ([]byte, error) {
		c.manifestMu.RLock()
		defer c.manifestMu.RUnlock()
		return c.responseData, nil
	})
	if err != nil {
		return fmt.Errorf("subscribe %s: %w", querySubject, err)
	}
	c.querySub = sub
	c.logger.Info("listening for source queries", "subject", querySubject)

	c.broadcast(ctx, &c.manifestBroadcastFailing, "source manifest", c.publishManifest)
	return nil
}

// marshalManifest re-marshals the current manifest sources into responseData
// and returns the payload. Caller must NOT hold manifestMu.
func (c *Component) marshalManifest() (*ManifestPayload, error) {
	c.manifestMu.RLock()
	payload := &ManifestPayload{
		Namespace: c.config.Namespace,
		Sources:   append([]ManifestSource(nil), c.manifestSources...),
		Timestamp: time.Now(),
	}
	c.manifestMu.RUnlock()

	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal manifest response: %w", err)
	}

	c.manifestMu.Lock()
	c.responseData = raw
	c.manifestMu.Unlock()
	return payload, nil
}

// publishManifest re-marshals the current manifest, so a late delivery is
// never stale, and publishes it to manifestSubject.
func (c *Component) publishManifest(ctx context.Context) error {
	payload, err := c.marshalManifest()
	if err != nil {
		return err
	}
	if err := c.publishPayload(ctx, ManifestType, payload, manifestSubject); err != nil {
		return fmt.Errorf("publish manifest: %w", err)
	}
	return nil
}

// startPredicateSchema builds the predicate schema, sets up its query
// handler, then broadcasts it.
func (c *Component) startPredicateSchema(ctx context.Context) error {
	sourceTypes := c.configuredSourceTypes()
	schema := buildPredicateSchema(sourceTypes)

	var err error
	c.predicatesData, err = json.Marshal(schema)
	if err != nil {
		return fmt.Errorf("marshal predicates response: %w", err)
	}

	sub, err := c.client.SubscribeForRequests(ctx, predicatesQuerySubject, func(_ context.Context, _ []byte) ([]byte, error) {
		return c.predicatesData, nil
	})
	if err != nil {
		return fmt.Errorf("subscribe %s: %w", predicatesQuerySubject, err)
	}
	c.predicatesQuerySub = sub
	c.logger.Info("listening for predicate queries", "subject", predicatesQuerySubject)

	c.broadcast(ctx, &c.predicatesBroadcastFailing, "predicate schema", func(pubCtx context.Context) error {
		if err := c.publishPayload(pubCtx, PredicatesType, schema, predicatesSubject); err != nil {
			return fmt.Errorf("publish predicate schema: %w", err)
		}
		return nil
	})
	return nil
}

// broadcast makes one start-time publish attempt. A refusal does not fail
// Start: the surfaces already answer from memory, and a full GRAPH stream only
// drains once Start returns and graph-ingest runs (#399). It is logged once and
// handed to a background retry that runs until delivery or Stop.
func (c *Component) broadcast(ctx context.Context, failing *degraded.Condition, what string, publish func(context.Context) error) {
	if err := publish(ctx); err != nil {
		failing.Enter(c.logger, what+" broadcast refused — retrying in the background",
			"error", err)
		c.retryBroadcast(ctx, failing, what, publish)
		return
	}
	c.logger.Info(what+" broadcast published", "namespace", c.config.Namespace)
}

// retryBroadcast retries publish with capped exponential backoff until it
// succeeds or Stop cancels it. It never gives up: the served copy keeps
// answering, and a stream reader sees the broadcast late, not never.
func (c *Component) retryBroadcast(ctx context.Context, failing *degraded.Condition, what string, publish func(context.Context) error) {
	retryCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c.mu.Lock()
	c.cancelFuncs = append(c.cancelFuncs, cancel)
	c.mu.Unlock()
	minDelay, maxDelay := c.broadcastBackoffMin, c.broadcastBackoffMax
	if minDelay <= 0 {
		minDelay = 500 * time.Millisecond
	}
	if maxDelay <= 0 {
		maxDelay = 10 * time.Second
	}
	c.workers.Go(func() {
		delay := minDelay
		for {
			timer := time.NewTimer(delay)
			select {
			case <-retryCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if err := publish(retryCtx); err == nil {
				failing.Clear(c.logger, what+" broadcast delivered after retry")
				return
			}
			delay = min(2*delay, maxDelay)
		}
	})
}

// startStatusAggregation subscribes to internal status reports, starts the
// heartbeat loop, and sets up the seed timeout.
func (c *Component) startStatusAggregation(ctx context.Context) error {
	c.aggregator = newStatusAggregator(c.config.ExpectedSourceCount)

	// Publish initial seeding status.
	initialStatus := c.aggregator.buildStatus(c.config.Namespace)
	c.updateStatusData(initialStatus)
	if err := c.publishPayload(ctx, StatusType, initialStatus, statusSubject); err != nil {
		c.logger.Warn("failed to publish initial status", "error", err)
	}

	// Subscribe to internal status reports from source components.
	sub, err := c.client.Subscribe(ctx, statusReportSubject, func(msgCtx context.Context, msg *nats.Msg) {
		c.handleStatusReport(msgCtx, msg.Data)
	})
	if err != nil {
		return fmt.Errorf("subscribe %s: %w", statusReportSubject, err)
	}
	c.statusSub = sub

	// Subscribe for on-demand status queries.
	querySub, err := c.client.SubscribeForRequests(ctx, statusQuerySubject, func(_ context.Context, _ []byte) ([]byte, error) {
		c.statusMu.RLock()
		defer c.statusMu.RUnlock()
		return c.statusData, nil
	})
	if err != nil {
		return fmt.Errorf("subscribe %s: %w", statusQuerySubject, err)
	}
	c.statusQuerySub = querySub
	c.logger.Info("listening for status queries", "subject", statusQuerySubject)

	// Subscribe for on-demand summary queries.
	summarySub, err := c.client.SubscribeForRequests(ctx, summaryQuerySubject, func(_ context.Context, _ []byte) ([]byte, error) {
		summary := c.buildSummary()
		return json.Marshal(summary)
	})
	if err != nil {
		return fmt.Errorf("subscribe %s: %w", summaryQuerySubject, err)
	}
	c.summaryQuerySub = summarySub
	c.logger.Info("listening for summary queries", "subject", summaryQuerySubject)

	// Start heartbeat and seed timeout goroutines.
	runCtx := context.WithoutCancel(ctx)
	heartbeatCancel := c.startHeartbeat(runCtx)
	c.cancelFuncs = append(c.cancelFuncs, heartbeatCancel)

	timeoutCancel := c.startSeedTimeout(runCtx)
	if timeoutCancel != nil {
		c.cancelFuncs = append(c.cancelFuncs, timeoutCancel)
	}

	return nil
}

// handleStatusReport processes an incoming status report from a source component.
func (c *Component) handleStatusReport(ctx context.Context, data []byte) {
	// Strict decode into the ONE shared report type: semsource is a single
	// process, so producer and consumer are always the same build — an
	// unknown field can only mean code bypassed internal/sourcestatus, and
	// accepting it leniently is how fields were silently lost before (#188).
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var report SourceStatusReport
	if err := dec.Decode(&report); err != nil {
		c.logger.Error("status report violates the shared contract; dropping report",
			"error", err)
		return
	}

	c.statusMu.Lock()
	if _, removed := c.removedSources[report.InstanceName]; removed {
		// A deregistered component's last in-flight report must not
		// resurrect its status entry (source-removal-integrity).
		c.statusMu.Unlock()
		return
	}
	wasComplete := c.seedComplete
	// The previous phase was degraded through the sticky loss/timeout flag or
	// through an errored source, which degrades without setting that flag.
	wasDegraded := c.aggregator.degraded || c.aggregator.anyErrored()
	c.aggregator.update(&report)
	// Seed-complete means SEEDED (every source watching/idle), not merely
	// all-reported — components report "ingesting" at Start, and treating
	// first-reports as completion was exactly the mid-seed ready gate the
	// audit flagged (honest-readiness-and-errors). This also keeps the
	// seed-timeout live until sources actually finish seeding.
	nowComplete := c.aggregator.allSeeded() && !c.aggregator.anyErrored()
	if nowComplete {
		c.seedComplete = true
	}
	// buildStatus owns the sticky degraded flag: it clears it when the phase
	// is ready and keeps it set while a seed pass's loss holds the phase at
	// degraded.
	status := c.aggregator.buildStatus(c.config.Namespace)
	c.storeStatusLocked(status)
	c.statusMu.Unlock()

	// Publish the phase transition to consumers. Recovery (degraded → ready)
	// must be checked first because wasComplete is also false in that case
	// (we intentionally don't set seedComplete on the degraded timeout).
	// Recovery keys on the phase actually built, not on nowComplete: seed
	// loss keeps a fully seeded aggregate degraded, and announcing recovery
	// on every report while it does flooded the log (#524).
	switch {
	case wasDegraded && status.Phase == PhaseReady:
		c.logger.Info("late source reported — recovered from degraded",
			"total_entities", status.TotalEntities,
			"sources", len(status.Sources))
		if err := c.publishPayload(ctx, StatusType, status, statusSubject); err != nil {
			c.logger.Warn("failed to publish recovery status", "error", err)
		}
	case nowComplete && !wasComplete:
		c.logger.Info("all sources seeded — seed complete",
			"total_entities", status.TotalEntities,
			"sources", len(status.Sources))
		if err := c.publishPayload(ctx, StatusType, status, statusSubject); err != nil {
			c.logger.Warn("failed to publish seed-complete status", "error", err)
		}
	}
}

// startHeartbeat publishes status periodically.
func (c *Component) startHeartbeat(ctx context.Context) context.CancelFunc {
	interval := parseDurationOrDefault(c.config.HeartbeatInterval, 30*time.Second)
	hbCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))

	c.workers.Go(func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-hbCtx.Done():
				return
			case <-ticker.C:
				status := c.refreshStatus()

				if err := c.publishPayload(hbCtx, StatusType, status, statusSubject); err != nil {
					// The heartbeat IS the liveness signal; losing it silently
					// makes a live instance look dead. Edge-triggered (ADR-0011).
					c.heartbeatFailing.Enter(c.logger,
						"heartbeat publishing is failing — liveness will look stale", "error", err)
				} else {
					c.heartbeatFailing.Clear(c.logger, "heartbeat publishing recovered")
				}
			}
		}
	})

	return cancel
}

// startSeedTimeout sets a deadline for all sources to report.
func (c *Component) startSeedTimeout(ctx context.Context) context.CancelFunc {
	timeout := parseDurationOrDefault(c.config.SeedTimeout, 120*time.Second)
	if c.config.ExpectedSourceCount <= 0 {
		return nil
	}

	toCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))

	c.workers.Go(func() {
		timer := time.NewTimer(timeout)
		defer timer.Stop()

		select {
		case <-toCtx.Done():
			return
		case <-timer.C:
			c.statusMu.Lock()
			if c.seedComplete {
				c.statusMu.Unlock()
				return
			}
			// Do NOT set seedComplete here — the timer is one-shot so there's
			// nothing to guard against re-firing, and marking seed complete
			// prevents the recovery publish in handleStatusReport from firing
			// when a late source finally reports.
			status := c.aggregator.markDegraded(c.config.Namespace)
			c.storeStatusLocked(status)
			c.statusMu.Unlock()

			c.logger.Warn("seed timeout — marking status degraded (may recover)",
				"expected", c.config.ExpectedSourceCount,
				"received", len(status.Sources))

			if err := c.publishPayload(toCtx, StatusType, status, statusSubject); err != nil {
				c.logger.Warn("failed to publish degraded status", "error", err)
			}
		}
	})

	return cancel
}

// updateStatusData pre-marshals the latest status for query responses.
func (c *Component) updateStatusData(status *StatusPayload) {
	c.statusMu.Lock()
	c.storeStatusLocked(status)
	c.statusMu.Unlock()
}

// storeStatusLocked stores status as the served snapshot. The caller holds
// statusMu for writing and built status under that same hold. Building under
// the lock and storing after releasing it let an older snapshot overwrite a
// newer one: the heartbeat and a source's periodic report tick together, and
// the stale figures were then served until the next tick (#268).
func (c *Component) storeStatusLocked(status *StatusPayload) {
	status.Discovery = c.discovery
	data, err := json.Marshal(status)
	if err != nil {
		c.logger.Warn("failed to marshal status", "error", err)
		return
	}
	c.statusData = data
}

// refreshStatus rebuilds the served snapshot from the aggregator's current
// reports and returns it.
func (c *Component) refreshStatus() *StatusPayload {
	c.statusMu.Lock()
	defer c.statusMu.Unlock()
	status := c.aggregator.buildStatus(c.config.Namespace)
	if c.statusBuilt != nil {
		c.statusBuilt()
	}
	c.storeStatusLocked(status)
	return status
}

// buildSummary constructs a SummaryPayload from current aggregator state
// and the predicate schema. Called on-demand for query responses. It takes the
// write lock because buildStatus updates the aggregator's degraded flag (#278).
func (c *Component) buildSummary() *SummaryPayload {
	c.statusMu.Lock()
	status := c.aggregator.buildStatus(c.config.Namespace)
	c.statusMu.Unlock()

	// Aggregate type counts by domain across all source instances.
	domainMap := make(map[string]*DomainSummary)
	for _, src := range status.Sources {
		for key, count := range src.TypeCounts {
			parts := strings.SplitN(key, ".", 2)
			if len(parts) != 2 {
				continue
			}
			domain, eType := parts[0], parts[1]
			ds, ok := domainMap[domain]
			if !ok {
				ds = &DomainSummary{Domain: domain}
				domainMap[domain] = ds
			}
			ds.EntityCount += count
			// Accumulate type counts.
			found := false
			for i := range ds.Types {
				if ds.Types[i].Type == eType {
					ds.Types[i].Count += count
					found = true
					break
				}
			}
			if !found {
				ds.Types = append(ds.Types, TypeCount{Type: eType, Count: count})
			}
			// Track contributing sources.
			hasSource := false
			for _, s := range ds.Sources {
				if s == src.InstanceName {
					hasSource = true
					break
				}
			}
			if !hasSource {
				ds.Sources = append(ds.Sources, src.InstanceName)
			}
		}
	}

	// Convert map to sorted slice (sort by entity count descending).
	domains := make([]DomainSummary, 0, len(domainMap))
	for _, ds := range domainMap {
		// Sort types by count descending.
		sort.Slice(ds.Types, func(i, j int) bool {
			return ds.Types[i].Count > ds.Types[j].Count
		})
		domains = append(domains, *ds)
	}
	sort.Slice(domains, func(i, j int) bool {
		return domains[i].EntityCount > domains[j].EntityCount
	})

	// Get predicate schema.
	sourceTypes := c.configuredSourceTypes()
	predicates := buildPredicateSchema(sourceTypes)

	return &SummaryPayload{
		Namespace:      c.config.Namespace,
		Phase:          status.Phase,
		EntityIDFormat: "{org}.{platform}.{system}.{domain}.{type}.{instance}",
		TotalEntities:  status.TotalEntities,
		Domains:        domains,
		Predicates:     predicates.Sources,
		Timestamp:      time.Now(),
	}
}

// publishPayload marshals and publishes a payload to JetStream.
func (c *Component) publishPayload(ctx context.Context, msgType message.Type, payload message.Payload, subject string) error {
	if c.client == nil && c.publishStream == nil {
		return fmt.Errorf("publish %s: NATS client is unavailable", subject)
	}
	msg := message.NewBaseMessage(msgType, payload, "semsource")
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}
	if c.publishStream != nil {
		return c.publishStream(ctx, subject, data)
	}
	return c.client.PublishToStream(ctx, subject, data)
}

// configuredSourceTypes returns the unique source types from config.
func (c *Component) configuredSourceTypes() []string {
	seen := make(map[string]bool)
	var types []string
	for _, src := range c.config.Sources {
		if !seen[src.Type] {
			seen[src.Type] = true
			types = append(types, src.Type)
		}
	}
	return types
}

// Stop gracefully stops the component.
func (c *Component) Stop(ctx context.Context) error {
	c.mu.RLock()
	cancels := append([]context.CancelFunc(nil), c.cancelFuncs...)
	subs := []*natsclient.Subscription{c.querySub, c.statusSub, c.statusQuerySub, c.predicatesQuerySub, c.summaryQuerySub}
	subs = append(subs, c.ingestSubs...)
	c.mu.RUnlock()
	for _, cancel := range cancels {
		if cancel != nil {
			cancel()
		}
	}
	var result error
	for _, sub := range subs {
		if sub != nil {
			result = errors.Join(result, sub.Drain(ctx))
		}
	}
	if result != nil {
		return result
	}
	if err := c.workers.Wait(ctx); err != nil {
		return fmt.Errorf("join manifest workers: %w", err)
	}
	c.mu.Lock()
	c.querySub = nil
	c.statusSub = nil
	c.statusQuerySub = nil
	c.predicatesQuerySub = nil
	c.summaryQuerySub = nil
	c.ingestSubs = nil
	c.cancelFuncs = nil
	c.running = false
	c.mu.Unlock()
	return nil
}

// InputPorts implements component.Discoverable.
func (c *Component) InputPorts() []component.Port {
	return []component.Port{}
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
	return manifestSchema
}

// Health implements component.Discoverable.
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
		Healthy:   running,
		LastCheck: time.Now(),
		Uptime:    time.Since(startTime),
		Status:    status,
	}
}

// DataFlow implements component.Discoverable.
func (c *Component) DataFlow() component.FlowMetrics {
	return component.FlowMetrics{}
}

// RegisterHTTPHandlers registers the /sources, /status, /capabilities, and /predicates
// endpoints on the ServiceManager's shared HTTP mux.
func (c *Component) RegisterHTTPHandlers(prefix string, mux *http.ServeMux) {
	if prefix != "" && prefix[len(prefix)-1] != '/' {
		prefix = prefix + "/"
	}

	// The /sources surface: GET list (existing) plus the ADR-0007 registration
	// façade — POST add, GET/{id} handle, DELETE/{id} remove. Method-scoped
	// patterns (Go 1.22+) so the write endpoints coexist with the list.
	sourcesPath := prefix + "sources"
	mux.HandleFunc("GET "+sourcesPath, c.handleSources)
	mux.HandleFunc("POST "+sourcesPath, c.handleAddHTTP)
	mux.HandleFunc("GET "+sourcesPath+"/{id}", c.handleSourceHTTP)
	mux.HandleFunc("DELETE "+sourcesPath+"/{id}", c.handleRemoveHTTP)
	mux.HandleFunc("GET "+sourcesPath+"/{id}/lifecycle", c.handleLifecycleHTTP)
	c.logger.Info("registered HTTP handlers", "path", sourcesPath)

	statusPath := prefix + "status"
	mux.HandleFunc(statusPath, c.handleStatus)
	c.logger.Info("registered HTTP handler", "path", statusPath)

	healthPath := prefix + "health"
	mux.HandleFunc(healthPath, c.handleHealth)
	c.logger.Info("registered HTTP handler", "path", healthPath)

	capabilitiesPath := prefix + "capabilities"
	mux.HandleFunc(capabilitiesPath, c.handleWorkbenchCapabilities)
	c.logger.Info("registered HTTP handler", "path", capabilitiesPath)

	predicatesPath := prefix + "predicates"
	mux.HandleFunc(predicatesPath, c.handlePredicates)
	c.logger.Info("registered HTTP handler", "path", predicatesPath)

	summaryPath := prefix + "summary"
	mux.HandleFunc(summaryPath, c.handleSummary)
	c.logger.Info("registered HTTP handler", "path", summaryPath)
}

// requireRunning checks whether Start() has completed. If not, it writes a
// 503 Service Unavailable response and returns false.
func (c *Component) requireRunning(w http.ResponseWriter) bool {
	c.mu.RLock()
	started := c.running
	c.mu.RUnlock()
	if !started {
		http.Error(w, "component not started", http.StatusServiceUnavailable)
		return false
	}
	return true
}

// handleSources serves the pre-marshaled manifest payload.
func (c *Component) handleSources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !c.requireRunning(w) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	c.manifestMu.RLock()
	raw := c.responseData
	c.manifestMu.RUnlock()
	w.Write(raw)
}

// handleStatus serves the current aggregated status.
func (c *Component) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !c.requireRunning(w) {
		return
	}
	c.statusMu.RLock()
	data := c.statusData
	c.statusMu.RUnlock()

	// Readiness parity with the MCP source_status tool (audit 2026-07-19): the
	// README documents polling this endpoint for index.ready / embedding.ready,
	// but those fields never existed here. Additive top-level fields keep the
	// envelope backward compatible (namespace/phase/sources untouched); failed
	// sub-queries yield explicit {available:false, reason}, never key omission.
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err == nil {
		ctx := r.Context()
		payload["index"] = c.fetchIndexReadiness(ctx, structuralReadinessKey, "structural index")
		if c.config.semanticEnabled() {
			payload["embedding"] = c.fetchSemanticReadiness(ctx, "semantic index")
		} else {
			payload["embedding"] = disabledIndexReadiness("Semantic index")
		}
		linksRaw, linksErr := c.requestLinksStatus(ctx)
		payload["doc_links"] = DocLinksJSON(data, linksRaw, linksErr)
		payload["note"] = ReadinessNote
		if merged, mErr := json.Marshal(payload); mErr == nil {
			data = merged
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write(data)
}

// HealthPayload is the UI-compatible health envelope served over HTTP.
type HealthPayload struct {
	Component     string            `json:"component"`
	Healthy       bool              `json:"healthy"`
	Status        string            `json:"status"`
	Message       string            `json:"message"`
	Namespace     string            `json:"namespace,omitempty"`
	Phase         string            `json:"phase,omitempty"`
	TotalEntities int64             `json:"total_entities,omitempty"`
	SubStatuses   []HealthSubStatus `json:"sub_statuses,omitempty"`
	Timestamp     time.Time         `json:"timestamp"`
}

// HealthSubStatus is an optional detail row consumed by SemTeams UI.
type HealthSubStatus struct {
	Component string `json:"component"`
	Healthy   bool   `json:"healthy"`
	Message   string `json:"message"`
}

// handleHealth serves a SemTeams UI-compatible health envelope derived from the
// source-manifest component's live aggregate status.
func (c *Component) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	c.mu.RLock()
	running := c.running
	c.mu.RUnlock()

	payload := c.buildHealthPayload(running)
	w.Header().Set("Content-Type", "application/json")
	if !payload.Healthy && !running {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func (c *Component) buildHealthPayload(running bool) HealthPayload {
	payload := HealthPayload{
		Component: "semsource",
		Healthy:   running,
		Status:    "healthy",
		Message:   "SemSource source manifest is reachable",
		Timestamp: time.Now(),
	}
	if !running {
		payload.Status = "error"
		payload.Message = "SemSource source manifest is not started"
		return payload
	}

	status, ok := c.currentStatusPayload()
	if !ok {
		payload.Status = "starting"
		payload.Message = "SemSource source manifest is starting"
		return payload
	}

	payload.Namespace = status.Namespace
	payload.Phase = status.Phase
	payload.TotalEntities = status.TotalEntities
	payload.Message = fmt.Sprintf("SemSource ingestion phase: %s", status.Phase)
	payload.SubStatuses = []HealthSubStatus{
		{
			Component: "Ingestion",
			Healthy:   status.Phase != PhaseDegraded,
			Message:   fmt.Sprintf("phase=%s total_entities=%d", status.Phase, status.TotalEntities),
		},
		{
			Component: "Sources",
			Healthy:   true,
			Message:   fmt.Sprintf("%d sources reporting", len(status.Sources)),
		},
	}

	if status.Phase == PhaseDegraded {
		payload.Healthy = false
		payload.Status = "degraded"
		payload.Message = "SemSource ingestion is degraded"
	}
	for _, source := range status.Sources {
		if source.Phase == SourcePhaseErrored || source.ErrorCount > 0 || source.LastError != nil {
			payload.Healthy = false
			payload.Status = "degraded"
			payload.Message = "SemSource source errors are present"
			payload.SubStatuses[1].Healthy = false
			payload.SubStatuses[1].Message = "one or more sources reported errors"
			break
		}
	}

	return payload
}

func (c *Component) currentStatusPayload() (*StatusPayload, bool) {
	c.statusMu.RLock()
	data := append([]byte(nil), c.statusData...)
	c.statusMu.RUnlock()
	if len(data) == 0 {
		return nil, false
	}

	var status StatusPayload
	if err := json.Unmarshal(data, &status); err != nil {
		c.logger.Warn("failed to decode status payload for health", "error", err)
		return nil, false
	}
	return &status, true
}

// handlePredicates serves the predicate schema.
func (c *Component) handlePredicates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !c.requireRunning(w) {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(c.predicatesData)
}

// handleSummary serves a combined status and predicate schema response.
func (c *Component) handleSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !c.requireRunning(w) {
		return
	}
	summary := c.buildSummary()
	data, err := json.Marshal(summary)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(data)
}

// parseDurationOrDefault parses a duration string with a fallback default.
func parseDurationOrDefault(s string, def time.Duration) time.Duration {
	if s == "" {
		return def
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return def
	}
	return d
}

// RequestSubjects returns every NATS request/reply subject this component
// serves. It is derived from the same constants Start subscribes with, so the
// list cannot drift from the subscriptions.
//
// It exists so the subject-ownership guard can compare SemSource's claims
// against the substrate's query surface without copying subject literals. A
// subject served by both SemSource and the substrate is a race, not a
// load-balanced pair: the requester takes whichever reply arrives first and
// discards the other, and the two payloads are different shapes.
func RequestSubjects() []string {
	return []string{querySubject, summaryQuerySubject, statusQuerySubject, predicatesQuerySubject}
}
