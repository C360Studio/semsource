package objectstoresource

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
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/c360studio/semengine/component"
	gtypes "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/graph/prefixlist"
	"github.com/c360studio/semsource/handler"
	dochandler "github.com/c360studio/semsource/handler/doc"
	"github.com/c360studio/semsource/handler/objectstore"
	"github.com/c360studio/semsource/internal/degraded"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/seedloss"
	"github.com/c360studio/semsource/internal/seedsup"
	"github.com/c360studio/semsource/internal/sourcestatus"
	source "github.com/c360studio/semsource/source/vocabulary"
	"github.com/c360studio/semsource/storage/filestore"
	"github.com/c360studio/semsource/storage/s3store"
)

// objectStoreSourceSchema defines the configuration schema for the component.
var objectStoreSourceSchema = component.GenerateConfigSchema(reflect.TypeOf(Config{}))

// lifecycleTriggerTimeout bounds one request/reply round trip to the staleness
// lifecycle pass. Generous: it is fired off a background goroutine, never a
// caller's synchronous path, and a full pass may enumerate many entities.
const lifecycleTriggerTimeout = 30 * time.Second

// reconcileBudget bounds the start-up listing of this source's documents, as
// supersession bounds its own (DefaultMaxEntities). A truncated listing cannot
// tell which documents are gone, so it reconciles nothing.
const reconcileBudget = 200000

// sourceCfg is a minimal handler.SourceConfig adapter for the object-store
// handler. The bucket and prefix ride in the URL, which is what the existing
// SourceConfig interface already carries for sources that are not filesystem
// paths.
type sourceCfg struct {
	url          string
	watchEnabled bool
}

func (s *sourceCfg) GetType() string             { return objectstore.SourceType }
func (s *sourceCfg) GetPath() string             { return "" }
func (s *sourceCfg) GetPaths() []string          { return nil }
func (s *sourceCfg) GetURL() string              { return s.url }
func (s *sourceCfg) GetBranch() string           { return "" }
func (s *sourceCfg) IsWatchEnabled() bool        { return s.watchEnabled }
func (s *sourceCfg) GetKeyframeMode() string     { return "" }
func (s *sourceCfg) GetKeyframeInterval() string { return "" }
func (s *sourceCfg) GetSceneThreshold() float64  { return 0 }

// Component implements the objectstore-source processor.
//
// Enumeration, change detection, and skip accounting live in
// handler/objectstore; this component owns the lifecycle, publication, status,
// and retraction around them.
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

	handler   *objectstore.Handler
	sourceCfg *sourceCfg
	// system is the entity-ID system segment these documents carry, resolved
	// once: the bucket does not change, and the retraction path must scope by
	// exactly the slug the ingest path published under.
	system string

	// Lifecycle
	running   bool
	startTime time.Time
	mu        sync.RWMutex

	// seed supervises the asynchronous initial ingest (internal/seedsup):
	// Start must return promptly or the framework's component-start barrier
	// keeps the HTTP and metrics listeners from binding (semstreams#867).
	seed seedsup.Supervisor

	// phase is the lifecycle phase the periodic reporter publishes; atomic
	// because the reporter goroutine samples it while Start mutates it.
	phase atomic.Value
	// statusPublishFailing is edge-triggered (ADR-0011): status reporting IS
	// the readiness surface, so a failure must be visible at the default level
	// without logging once per interval while it persists.
	statusPublishFailing degraded.Condition
	// bucketUnreachable: a source that cannot list its prefix ingests nothing,
	// and without this it does so silently for the whole retry window.
	bucketUnreachable degraded.Condition
	// lifecycleFailing: staleness marking has stopped working.
	lifecycleFailing degraded.Condition
	// graphReadFailing: the start-up read of this source's documents fails,
	// so no retraction is sent yet (#449). Kept apart from lifecycleFailing so
	// each fault is reported, and cleared, on its own.
	graphReadFailing degraded.Condition
	// confirmPending: an accepted request's pass has not marked every gone
	// key's document yet, so the set is being sent again (#496).
	confirmPending degraded.Condition

	// Metrics
	entitiesPublished atomic.Int64
	ingestErrors      atomic.Int64
	lastActivityMu    sync.RWMutex
	lastActivity      time.Time

	// skipped holds the skip counts of the LAST COMPLETED PASS, not a running
	// total. A skip repeats every pass by nature — an unsupported extension
	// stays unsupported — so a lifetime counter would climb forever while
	// describing the same few objects.
	skippedMu sync.RWMutex
	skipped   map[string]int64

	// distinct tracks distinct entity IDs for honest status counts
	// (publish counters inflate under periodic reindex).
	distinct *entitypub.DistinctTracker

	// Background goroutine cancellation
	cancelFuncs []context.CancelFunc
	workers     workerjoin.Group

	// Retraction seams (#449). Nil means the live path: the NATS client lists
	// documents and carries the lifecycle trigger, and time.After paces retries.
	docLister     prefixlist.Client
	sendLifecycle func(context.Context, graph.LifecycleRunRequest) error
	after         func(time.Duration) <-chan time.Time
	// idle, when set, is called each time the retraction sender waits with
	// nothing owed and no timer armed: tests use it to see a check settle.
	idle func()
	// reconcileLimit replaces reconcileBudget when positive.
	reconcileLimit int
}

// NewComponent creates a new objectstore-source processor component.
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

	// Credentials are read here, from the environment, and nowhere else.
	store, err := s3store.New(config.StoreConfig())
	if err != nil {
		return nil, fmt.Errorf("create object store: %w", err)
	}

	pubOpts := []entitypub.Option{
		// Publish-boundary telemetry, keyed by instance so one stalled source
		// cannot hide behind healthy siblings. Registry is nil in tests.
		entitypub.WithMetrics(deps.MetricsRegistry, config.InstanceName),
	}
	if deps.NATSClient != nil {
		// Every object's publish carries each entity's complete semsource set
		// (a passage body-store failure aborts the whole object, never a
		// partial publish); only a modified object reconciles (#336).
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

	docOpts := []dochandler.Option{dochandler.WithProject(config.Project)}
	if config.BodyStoreRoot != "" {
		bodies, storeErr := filestore.New(config.BodyStoreRoot, true)
		if storeErr != nil {
			return nil, fmt.Errorf("create body store: %w", storeErr)
		}
		docOpts = append(docOpts, dochandler.WithBodyStore(bodies, config.InstanceName))
	}

	h := objectstore.New(store, dochandler.New(docOpts...), authority,
		objectstore.WithProject(config.Project),
		objectstore.WithVersion(config.Version),
		objectstore.WithPollInterval(config.PollInterval()))

	c := &Component{
		authority:  authority,
		name:       "objectstore-source",
		config:     config,
		publisher:  pub,
		distinct:   entitypub.NewDistinctTracker(),
		natsClient: deps.NATSClient,
		logger:     deps.GetLogger(),
		platform:   deps.Platform,
		handler:    h,
		system:     h.System(config.Bucket),
		sourceCfg: &sourceCfg{
			url:          objectstore.SourceURL(config.Bucket, config.Prefix),
			watchEnabled: config.WatchEnabled,
		},
	}
	return c, nil
}

// Initialize prepares the component (no-op; preparation happens in
// NewComponent).
func (c *Component) Initialize() error {
	return nil
}

// Start performs the initial ingest of the configured prefix, then keeps
// re-listing it if watching is enabled.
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
	// return an error, and a reporter registered only on the success path
	// would leak on that return.
	progressCancel := c.startStatusReporter(runCtx)
	c.mu.Lock()
	c.cancelFuncs = append(c.cancelFuncs, progressCancel)
	c.mu.Unlock()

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
// failure surfaces through last_error and a WARN, because there is no longer a
// Start to fail.
func (c *Component) runSeed(ctx context.Context) error {
	c.logger.Info("Starting objectstore-source initial ingest",
		"bucket", c.config.Bucket,
		"prefix", c.config.Prefix,
		"org", c.config.Org)

	if err := c.ingestOnce(ctx); err != nil {
		return fmt.Errorf("initial object-store ingest failed: %w", err)
	}

	c.logger.Info("Objectstore-source initial ingest complete",
		"entities_published", c.entitiesPublished.Load(),
		"tracked_objects", c.handler.Tracked())

	// Started after the first completed pass, watching or not: the start-up
	// reconcile compares the graph against that pass's listing.
	retractCancel := c.startRetractions(ctx)
	c.mu.Lock()
	c.cancelFuncs = append(c.cancelFuncs, retractCancel)
	c.mu.Unlock()

	if !c.config.WatchEnabled {
		c.publishStatusReport(ctx, "ready")
		c.reportWhenSettled(ctx)
		return nil
	}

	c.publishStatusReport(ctx, "watching")
	c.reportWhenSettled(ctx)

	cancel := c.startPolling(ctx)
	if cancel != nil {
		c.mu.Lock()
		c.cancelFuncs = append(c.cancelFuncs, cancel)
		c.mu.Unlock()
	}
	return nil
}

// ingestOnce runs one enumeration pass and publishes what it produced.
//
// A pass that could not complete its listing returns an error and changes
// nothing: no entity is published and, crucially, nothing is retracted. That
// is the whole retraction-safety contract — a transient listing failure and a
// legitimately emptied prefix look identical from the outside, and only one of
// them is an answer.
func (c *Component) ingestOnce(ctx context.Context) error {
	result, err := c.handler.IngestEntityStates(ctx, c.sourceCfg)
	if err != nil {
		c.ingestErrors.Add(1)
		c.bucketUnreachable.Enter(c.logger,
			"object-store listing is failing — nothing is being ingested and nothing will be retracted",
			"bucket", c.config.Bucket, "prefix", c.config.Prefix, "error", err)
		return err
	}
	c.bucketUnreachable.Clear(c.logger, "object-store listing recovered")

	c.recordSkips(result)

	for i, ingested := range result.Ingested {
		// A cancelled pass stops at the next object rather than publishing on.
		// The handler recorded every object's token; invalidating the ones
		// not published makes the next pass on this handler fetch them again.
		if err := ctx.Err(); err != nil {
			for _, rest := range result.Ingested[i:] {
				c.handler.Invalidate(rest.Key)
			}
			return fmt.Errorf("object-store ingest: %w", err)
		}
		// A key first seen by this pass publishes without reconcile: this
		// process has not seen its content change (#336, D4). A modify is a
		// key this handler already published — an interrupted edit it
		// invalidated — so a statement the edit dropped needs the reconcile.
		reconcile := ingested.Operation == handler.OperationModify
		if !c.publishDocument(ctx, ingested.Key, ingested.States, reconcile) {
			c.handler.Invalidate(ingested.Key)
		}
	}
	// Removals need nothing here: the completed pass already moved them to
	// the tracker's gone set, which the retraction sender announces (#449).
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("object-store ingest: %w", err)
	}
	return nil
}

// publishDocument publishes one object's entity states.
//
// A document with no valid states publishes nothing and is counted as an
// error: this source emits canonical typed state, so state that will not
// convert is a contract failure, not a reason to fall back to something else.
//
// reconcile is true only when this process saw the object's content change,
// so a republish can have dropped statements worth a reconcile (#336, D4).
//
// It reports whether the publisher admitted every valid state. When it did
// not — a Send refused or the context ended — the caller invalidates the key
// so change detection fetches the object again. Invalid state is not retried:
// the same bytes would produce it again.
func (c *Component) publishDocument(ctx context.Context, key string, states []*handler.EntityState, reconcile bool) bool {
	if len(states) == 0 {
		c.ingestErrors.Add(1)
		c.logger.Warn("Objectstore-source produced no entity states for an object",
			"bucket", c.config.Bucket, "key", key)
		return true
	}
	admitted := true

	owner := c.owner()
	for _, state := range states {
		// A cancelled pass stops at the next entity rather than publishing on.
		if err := ctx.Err(); err != nil {
			return false
		}
		if state != nil {
			state.Triples = append(state.Triples, graph.LifecycleOwnerTriple(state.ID, owner, state.UpdatedAt))
		}
		payload, err := entitypub.PayloadFromState(state)
		if err != nil {
			stateID := ""
			if state != nil {
				stateID = state.ID
			}
			c.logger.Warn("Invalid object-store entity state",
				"key", key, "id", stateID, "error", err)
			c.ingestErrors.Add(1)
			continue
		}
		payload.SkipReconcile = !reconcile
		if err := c.publishEntity(ctx, payload); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
				return false
			}
			c.logger.Warn("Failed to publish object-store entity",
				"key", key, "id", state.ID, "error", err)
			c.ingestErrors.Add(1)
			admitted = false
			continue
		}
		c.entitiesPublished.Add(1)
		c.distinct.Observe(state.ID)
		c.updateLastActivity()
	}
	return admitted
}

// owner is this source's lifecycle owner key: one bucket, one owner.
func (c *Component) owner() string {
	instance := c.config.InstanceName
	if instance == "" {
		instance = "objectstore-source"
	}
	return graph.LifecycleOwner(instance, c.config.Bucket)
}

// retractionRequest builds the lifecycle request naming every key the
// tracker holds as gone.
//
// The absent set, not a filesystem root: object keys are not files, and the
// pass's stat check has nothing to stat. Supersession groups by the path
// predicate, so naming the key reaches the document AND its passages — which
// is why this rides the existing pass rather than marking entities here.
//
// The pass treats every owned path the set does not name as present, so the
// set is always the whole of what is gone, never one poll's removals (#449).
// An empty set is sent as a non-nil empty slice: "nothing is gone", which
// clears the marker of an object that came back.
//
// shortcut: the request carries every gone key, and the graph keeps deleted
// objects' documents, so the set grows with the bucket's deletion history;
// past about 10,000 keys of 80 bytes it exceeds NATS's default 1 MiB payload
// and every trigger is refused. Upgrade with a change-only request mode (#891).
//
// Pure, so what goes on the wire is directly assertable.
func (c *Component) retractionRequest(gone []string) graph.LifecycleRunRequest {
	absent := make([]string, 0, len(gone))
	absent = append(absent, gone...)

	return graph.LifecycleRunRequest{
		Org:     c.config.Org,
		Systems: []string{c.system},
		Absent:  absent,
		Reason:  graph.LifecycleReasonFileDeleted,
		// Only this bucket's documents answer to its listing (#286).
		Owner: c.owner(),
	}
}

// startRetractions starts the retraction sender and returns its cancel func.
func (c *Component) startRetractions(ctx context.Context) context.CancelFunc {
	sendCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c.workers.Go(func() { c.runRetractions(sendCtx) })
	return cancel
}

// runRetractions is the one sender of this source's staleness requests
// (#449). It first reconciles the gone set against the graph, and until that
// succeeds sends nothing: a request naming only what this process saw removed
// would clear the markers of objects removed before it started. Then it sends
// the whole gone set once, and again each time a pass changes it. One request
// is in flight at a time; a refused or failed one stays owed and is retried
// after one poll interval on the sender's own timer, so a source that does not
// watch still retries.
//
// Accepted means queued, not marked: the pass can fail later, or its listing
// can miss the document (semengine#821). So after an accepted request naming
// any key the sender checks the graph (#496): while a gone key's document
// lacks a staleness marker it sends the set again, waiting one poll interval
// before the first check and doubling up to confirmCap intervals, since
// absent-set requests never merge in the staleness queue. A change restarts
// the wait at one interval.
func (c *Component) runRetractions(ctx context.Context) {
	after := c.after
	if after == nil {
		after = time.After
	}
	interval := c.config.PollInterval()
	changed := c.handler.GoneChanged()
	reconciled := false
	owed := true // the start-up request, sent even when nothing is gone
	var timer <-chan time.Time
	confirming := false // timer is a confirmation check, not a retry
	wait := interval
	for {
		if owed && timer == nil {
			if !reconciled {
				reconciled = c.reconcileGone(ctx)
			}
			sent := false
			if reconciled {
				// A change after this drain and before the snapshot is in the
				// snapshot; one after it leaves a signal, so the set is sent again.
				select {
				case <-changed:
					wait = interval
				default:
				}
				var named int
				sent, named = c.sendGone(ctx)
				owed = !sent
				confirming = sent && named > 0
				if sent && named == 0 {
					c.confirmPending.Clear(c.logger, "nothing is gone")
				}
			}
			switch {
			case owed:
				timer = after(interval)
			case confirming:
				timer = after(wait)
			}
		}
		if timer == nil && !owed && c.idle != nil {
			c.idle()
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
			owed = true
			wait = interval
			if confirming {
				timer, confirming = nil, false // the new set is sent now
			}
		case <-timer:
			timer = nil
			if !confirming {
				continue // a retry: owed is still set
			}
			confirming = false
			confirmed, err := c.goneMarked(ctx)
			if err == nil && confirmed {
				c.confirmPending.Clear(c.logger, "every gone object's document is marked stale")
				continue
			}
			if ctx.Err() != nil {
				return
			}
			wait = min(2*wait, confirmCap*interval)
			if err != nil {
				// No evidence either way: check again, send nothing.
				c.graphReadFailing.Enter(c.logger,
					"object-store documents could not be read from the graph to confirm a retraction — checking again later",
					"bucket", c.config.Bucket, "error", err)
				confirming = true
				timer = after(wait)
				continue
			}
			c.confirmPending.Enter(c.logger,
				"a deleted object's document is not marked stale after an accepted request — sending it again",
				"bucket", c.config.Bucket)
			owed = true
		}
	}
}

// confirmCap bounds the wait between confirmation checks, in poll intervals.
const confirmCap = 16

// listDocuments lists this source's documents in the graph, failing on a
// truncated listing.
func (c *Component) listDocuments(ctx context.Context) ([]gtypes.EntityState, error) {
	var client prefixlist.Client = c.docLister
	if client == nil {
		if c.natsClient == nil {
			return nil, errors.New("no NATS client")
		}
		client = c.natsClient
	}
	budget := reconcileBudget
	if c.reconcileLimit > 0 {
		budget = c.reconcileLimit
	}
	pattern := strings.Join([]string{c.authority.Org, c.authority.Platform, c.system, "web", "doc", "*"}, ".")
	// Each page carries its own timeout (prefixlist.PageTimeout); a whole-listing
	// bound would fail every attempt on a large bucket.
	states, truncated, err := prefixlist.All(ctx, client, gtypes.PrefixQueryRequest{Pattern: pattern}, pattern,
		func(id string) (bool, error) { return semtypes.MatchEntityIDPattern(pattern, id) }, budget)
	if err == nil && truncated {
		err = fmt.Errorf("listing truncated at %d documents", budget)
	}
	return states, err
}

// reconcileGone lists this source's documents in the graph and merges every
// one the latest completed listing lacks into the gone set. It reports whether
// that succeeded; a failed or truncated listing merges nothing.
func (c *Component) reconcileGone(ctx context.Context) bool {
	states, err := c.listDocuments(ctx)
	if err == nil {
		err = c.handler.Reconcile(ownedPaths(states, c.owner(), false))
	}
	if err != nil {
		if ctx.Err() == nil {
			c.graphReadFailing.Enter(c.logger,
				"object-store documents could not be read from the graph — no retraction is sent until they can",
				"bucket", c.config.Bucket, "error", err)
		}
		return false
	}
	c.graphReadFailing.Clear(c.logger, "object-store documents read from the graph")
	return true
}

// goneMarked reports whether every key in the gone set has no owned document
// in the graph or one carrying a staleness marker. It only reads: merging the
// listing into the tracker here would race a pass that has published a new
// object's document but not yet recorded its listing.
//
// shortcut: only documents are checked, so a passage a part-failed pass left
// unmarked beside its marked document stays live (owner, #496 Q2: disclose);
// upgrade by listing web.* if missed passages are seen in practice.
func (c *Component) goneMarked(ctx context.Context) (bool, error) {
	gone := c.handler.Gone()
	if len(gone) == 0 {
		return true, nil
	}
	states, err := c.listDocuments(ctx)
	if err != nil {
		return false, err
	}
	c.graphReadFailing.Clear(c.logger, "object-store documents read from the graph")
	unmarked := make(map[string]bool)
	for _, path := range ownedPaths(states, c.owner(), true) {
		unmarked[path] = true
	}
	for _, key := range gone {
		if unmarked[key] {
			return false, nil
		}
	}
	return true, nil
}

// ownedPaths returns the object keys of the documents owner produced; with
// unmarkedOnly, only those without a staleness marker.
func ownedPaths(states []gtypes.EntityState, owner string, unmarkedOnly bool) []string {
	var paths []string
	for _, state := range states {
		var path string
		owned, marked := false, false
		for _, t := range state.Triples {
			switch t.Predicate {
			case source.EntityLifecycleOwner:
				owned = t.Object == owner
			case source.DocFilePath:
				path, _ = t.Object.(string)
			case source.EntityLifecycleStale:
				marked = true
			}
		}
		if owned && path != "" && !(unmarkedOnly && marked) {
			paths = append(paths, path)
		}
	}
	return paths
}

// sendGone sends the current gone set and reports whether it was accepted
// and how many keys it named.
func (c *Component) sendGone(ctx context.Context) (bool, int) {
	req := c.retractionRequest(c.handler.Gone())
	if len(req.Absent) > 0 {
		c.logger.Info("Objectstore-source retracting removed objects",
			"bucket", c.config.Bucket, "keys", len(req.Absent))
	}
	send := c.sendLifecycle
	if send == nil {
		send = c.publishLifecycle
	}
	if err := send(ctx, req); err != nil {
		if ctx.Err() != nil {
			return false, 0
		}
		// Edge-triggered (ADR-0011): while this fails, staleness marking
		// stops and retracted documents linger as live facts.
		c.lifecycleFailing.Enter(c.logger,
			"staleness lifecycle trigger is failing — retractions may linger",
			"bucket", c.config.Bucket, "error", err)
		return false, 0
	}
	c.lifecycleFailing.Clear(c.logger, "staleness lifecycle trigger recovered")
	return true, len(req.Absent)
}

// publishLifecycle is the live trigger: accepted means queued.
func (c *Component) publishLifecycle(ctx context.Context, req graph.LifecycleRunRequest) error {
	runCtx, cancel := context.WithTimeout(ctx, lifecycleTriggerTimeout)
	defer cancel()
	_, err := graph.PublishLifecycleTrigger(runCtx, c.natsClient, req)
	return err
}

// startPolling starts the watch goroutine and returns its cancel func, or nil
// when watching is off or could not start.
func (c *Component) startPolling(ctx context.Context) context.CancelFunc {
	pollCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))

	changeCh, err := c.handler.Watch(pollCtx, c.sourceCfg)
	if err != nil {
		c.logger.Warn("Failed to start object-store watcher, skipping watch",
			"bucket", c.config.Bucket, "error", err)
		cancel()
		return nil
	}
	if changeCh == nil {
		cancel()
		return nil
	}

	c.logger.Info("Objectstore-source polling started",
		"bucket", c.config.Bucket,
		"prefix", c.config.Prefix,
		"poll_interval", c.config.PollInterval())

	// Events drained at stop are never published: invalidate their keys so
	// the next pass fetches them again. A drained removal needs nothing — the
	// pass already moved the key to the gone set.
	c.workers.JoinOnStop(func(joinCtx context.Context) error {
		for {
			select {
			case <-joinCtx.Done():
				return joinCtx.Err()
			case event, ok := <-changeCh:
				if !ok {
					return nil
				}
				if event.Operation != handler.OperationDelete {
					c.handler.Invalidate(event.Path)
				}
			}
		}
	})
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

// handleChangeEvent processes one typed change event from the watch channel.
func (c *Component) handleChangeEvent(ctx context.Context, event handler.ChangeEvent) {
	c.logger.Debug("Objectstore-source change event received",
		"key", event.Path,
		"operation", event.Operation,
		"entity_states", len(event.EntityStates))

	if event.Operation == handler.OperationDelete {
		// The pass that emitted this already moved the key to the gone set,
		// and the retraction sender announces the whole set (#449).
		return
	}

	if len(event.EntityStates) == 0 {
		// A non-delete event with no typed state is a contract violation: it
		// publishes nothing and is counted, rather than falling back to a
		// normalizer pass this source does not use.
		c.ingestErrors.Add(1)
		c.logger.Warn("Objectstore-source change event missing required EntityStates",
			"key", event.Path, "operation", event.Operation)
		return
	}
	// A modify is a token this process recorded and then saw move; a create
	// is a key it never saw, whose earlier content it cannot know.
	if !c.publishDocument(ctx, event.Path, event.EntityStates, event.Operation == handler.OperationModify) {
		c.handler.Invalidate(event.Path)
	}
}

// publishEntity enqueues an EntityPayload for buffered publishing.
func (c *Component) publishEntity(ctx context.Context, payload *graph.EntityPayload) error {
	return c.publisher.Send(ctx, payload)
}

// recordSkips replaces the skip counts with this pass's.
func (c *Component) recordSkips(result *objectstore.Result) {
	counts := result.SkipCounts()

	c.skippedMu.Lock()
	c.skipped = counts
	c.skippedMu.Unlock()
}

// skipCounts returns a copy of the last completed pass's skip counts.
func (c *Component) skipCounts() map[string]int64 {
	c.skippedMu.RLock()
	defer c.skippedMu.RUnlock()

	if len(c.skipped) == 0 {
		return nil
	}
	out := make(map[string]int64, len(c.skipped))
	for reason, count := range c.skipped {
		out[reason] = count
	}
	return out
}

// updateLastActivity safely updates the last activity timestamp.
func (c *Component) updateLastActivity() {
	c.lastActivityMu.Lock()
	c.lastActivity = time.Now()
	c.lastActivityMu.Unlock()
}

func (c *Component) getLastActivity() time.Time {
	c.lastActivityMu.RLock()
	defer c.lastActivityMu.RUnlock()
	return c.lastActivity
}

func (c *Component) setPhase(phase string) { c.phase.Store(phase) }

// currentPhase returns the phase to report, defaulting to the seeding phase
// because the reporter starts before the initial ingest completes.
func (c *Component) currentPhase() string {
	if p, ok := c.phase.Load().(string); ok && p != "" {
		return p
	}
	return "ingesting"
}

// buildStatusReport assembles this source's status report. It is pure — no I/O
// and no phase mutation — so the field wiring is directly assertable.
func (c *Component) buildStatusReport(phase string) sourcestatus.Report {
	return sourcestatus.Report{
		InstanceName: c.config.InstanceName,
		SourceType:   objectstore.SourceType,
		Phase:        phase,
		EntityCount:  c.distinct.Count(),
		// Delivery figures: acceptance is not arrival. Offered includes what
		// the publisher refused on overflow — a drop is the loss of an entity
		// this source had, so it belongs on both sides of the arithmetic.
		OfferedTotal:   c.entitiesPublished.Load() + c.publisher.Dropped(),
		DeliveredTotal: c.publisher.Published(),
		LostTotal:      c.publisher.Lost(),
		SeedLost:       c.seedLoss.LostSince(c.publisher.Lost()),
		ErrorCount:     c.ingestErrors.Load() + c.publisher.Lost(),
		TypeCounts:     c.distinct.TypeCounts(),
		// The count an operator needs to tell "there is no such document"
		// apart from "that document was never parsed".
		ObjectsSkipped: c.skipCounts(),
		// Publisher distress: retrying against a refusing transport reports no
		// drops and no errors while being functionally stalled (#188).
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
	// Publishing a phase IS the transition, so the reporter's sampled phase
	// can never diverge from the last one published.
	c.setPhase(phase)
	report := c.buildStatusReport(phase)
	data, err := json.Marshal(report)
	if err != nil {
		c.logger.Warn("failed to marshal status report", "error", err)
		return
	}
	if err := c.natsClient.Publish(ctx, "semsource.internal.status", data); err != nil {
		c.statusPublishFailing.Enter(c.logger,
			"status reporting is failing — readiness will go stale", "error", err)
		return
	}
	c.statusPublishFailing.Clear(c.logger, "status reporting recovered")
}

// startStatusReporter periodically re-publishes status so source-manifest
// always has fresh data. Returns a cancel func that stops the goroutine.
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
				// Sample the CURRENT phase: one reporter covers the seed and
				// the watch window, so a long seed is observable while it runs
				// instead of only at its two edges.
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

// InputPorts returns an empty slice — this source generates data from a bucket.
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
	return objectStoreSourceSchema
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
