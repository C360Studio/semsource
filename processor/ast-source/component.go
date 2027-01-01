package astsource

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/c360studio/semsource/internal/sourceauthority"
	"github.com/c360studio/semsource/internal/workerjoin"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/retry"
	"github.com/c360studio/semengine/storage"
	"github.com/c360studio/semengine/types"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/graph/prefixlist"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/buildoutput"
	"github.com/c360studio/semsource/internal/degraded"
	"github.com/c360studio/semsource/internal/entitypub"
	"github.com/c360studio/semsource/internal/gitboundary"
	"github.com/c360studio/semsource/internal/inroot"
	"github.com/c360studio/semsource/internal/linkvis"
	"github.com/c360studio/semsource/internal/seedloss"
	"github.com/c360studio/semsource/internal/seedsup"
	"github.com/c360studio/semsource/internal/sourcestatus"
	semsourceast "github.com/c360studio/semsource/source/ast"
	"github.com/c360studio/semsource/source/ast/golang"
	"github.com/c360studio/semsource/source/ontology"
	"github.com/c360studio/semsource/workspace"
)

// lifecycleTriggerTimeout bounds the background NATS round trip triggering a
// staleness lifecycle pass. Fire-and-forget from the watch/reindex loop's
// perspective — a missing or slow responder degrades staleness marking, it
// never blocks or fails ingestion.
const lifecycleTriggerTimeout = 30 * time.Second

// lifecycleResyncInterval bounds how long an idle watch path goes without a
// staleness pass. A sweep runs one only after boot or a change (#438); this
// heals what the change test misses (a pass that ran before the graph saw
// the sweep's writes, a nested boundary's delete) at a cost the dogfood
// host measured as idle-cheap (index_interval: 30m). While watching, the
// recovery pass also runs at this interval whatever index_interval is (#458).
const lifecycleResyncInterval = 30 * time.Minute

// astSourceSchema defines the configuration schema for the ast-source component.
var astSourceSchema = component.GenerateConfigSchema(reflect.TypeOf(Config{}))

// pathWatcher manages watching and parsing for a single resolved path.
type pathWatcher struct {
	config       WatchPathConfig
	root         string // Resolved absolute path
	scopedSystem string // Pre-computed version-scoped system slug (entityid.ScopedSystemSlug result)
	owner        string // graph.LifecycleOwner key this root stamps on its entities and sweeps with
	watcher      *semsourceast.Watcher
	parsers      map[string]semsourceast.FileParser // language → parser instance
	routes       map[string]string                  // file extension → language (see routing.go)
	excludes     map[string]bool                    // set of excluded directory names

	// parseMu serializes ParseFile across this path's parsers. Parser instances
	// carry per-file state (the tree-sitter parser, and the language import-binding
	// map used for cross-file reference resolution) that is unsafe to interleave.
	// The fsnotify watcher and the periodic-reindex goroutine — both on by default —
	// otherwise drive the same parser instance concurrently.
	parseMu sync.Mutex

	// walkFileDone, when set by a test, runs after each file parseDirectory
	// parses, outside parseMu, where a watch parse may run between files
	// (go-test-implementers task 2.2a).
	walkFileDone func(path string)

	// foldMu guards foldedIDs: the IDs the last seed or sweep minted that the
	// collision fold did not publish, so a watch-path caller never targets one.
	foldMu    sync.Mutex
	foldedIDs map[string]bool

	// folded holds the root-relative paths the last full pass dropped whole
	// because their file entity folded onto an earlier file's (idguard.go).
	// Written by the seed and the periodic reindex, read by the watch
	// goroutine, which parses one file and so cannot see the survivor itself.
	//
	// shortcut: only full passes write it, so a fold whose second file is
	// first created between passes publishes via watch (a hybrid until
	// reseed); on reindex, a newcomer that walks before the published file
	// takes the shared ID (counted on id_collisions, still a hybrid until
	// reseed); and a survivor's deletion releases its fold only at the next
	// reindex, never when index_interval is off; upgrade to a file-entity-ID
	// owner map maintained by watch events if either shows up in the field.
	foldedMu sync.Mutex
	folded   map[string]bool

	// filesMu guards files and serializes every folder and repo publish
	// (fileset.go), so the watch goroutine and the reindex never interleave
	// container publishes built from different sets.
	filesMu sync.Mutex
	files   map[string]string // root-relative path → file entity ID
	// pendingContainers holds the changed paths of a container publish the
	// publisher refused, retried by the next one (fileset.go).
	pendingContainers []string
	// detached holds the root-relative paths a full pass stopped reaching
	// while they stay on disk, stat'ed by each sweep (syncDetached, #445).
	detached map[string]bool

	// lifecycleCurrent is set once a periodic sweep has announced this path
	// to the staleness pass, and cleared by anything that could give the pass
	// something new to find: a sweep that saw a change, a watch event, or a
	// failed trigger. False at boot, so the first sweep always runs the pass
	// and a delete made while semsource was down is still marked (design D2).
	// An idle sweep leaves it set and runs no pass (#438).
	lifecycleCurrent atomic.Bool
	// parseFailed holds the paths the last full walk saw but could not parse.
	// They are not in files, yet may carry entities from an earlier parse, so
	// a sweep compares them too: a broken file deleted on disk is a change.
	// Written only by the seed and the periodic sweep, which run in sequence.
	parseFailed map[string]bool
	// lastLifecyclePass is when the last successful pass for this path was
	// sent (UnixNano; 0 before the first), so a sweep can resync after
	// lifecycleResyncInterval without seeing a change.
	lastLifecyclePass atomic.Int64
	// sweepPassInFlight is set while a pass the periodic sweep sent awaits its
	// reply, so a sweep that ticks meanwhile sends no second request for the
	// root and leaves the due state for the first sweep after the reply (#446).
	sweepPassInFlight atomic.Bool
	// editPassWaiting is set while a worker waits for the publisher to settle
	// before an edit's staleness pass; editPassDirty records an edit that
	// worker has not yet waited for (triggerLifecycleAfterSettle).
	editPassWaiting atomic.Bool
	editPassDirty   atomic.Bool

	// relinkOwed is set by the peer registry when another path's first view
	// installs after this path's last registry read, on a frozen source only
	// (one-shot-relationship-links D1). seedInputs, seedHashes and seedFailed
	// are what a frozen seed resolved against: the walk's input record, each
	// parsed file's content hash, and the files that failed to parse (D2).
	// Written by the seed, read by the re-link worker, which runs after it.
	relinkOwed atomic.Bool
	seedInputs *golang.InputRecord
	seedHashes map[string]string
	seedFailed map[string]bool
	// seedCheckInputs are the module files the seed's type check loaded with
	// (checkInputs), which a re-link must also find unchanged.
	seedCheckInputs map[string]string
	// seedResolution is the seed's type check, which a guarded re-link
	// applies again with its own peers instead of running the go command.
	seedResolution *golang.Resolution

	// goDecls is the root's Go declarations as the last full pass and the
	// watch parses since left them, so a watch re-check of one package can
	// still target the rest of the root (go-type-checked-uses-trial D6).
	goDeclsMu sync.Mutex
	goDecls   golang.DeclIndex
}

// Component implements the ast-source processor.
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

	// bodyStore holds verbatim code bodies offloaded at ingest so the fusion
	// code lens can hydrate them by handle, location-independently (ADR-062 /
	// ADR-0006 §5). nil when unavailable — bodies are then simply not offloaded.
	bodyStore storage.Store
	// bodyStoreDown is set when the body store failed to attach, so every
	// body-bearing publish is missing its handles and is not reconciled.
	bodyStoreDown bool

	// Per-path watchers
	watchers []*pathWatcher

	// Lifecycle management
	running   bool
	startTime time.Time
	mu        sync.RWMutex

	// Metrics - aggregated across all watchers
	// statusPublishFailing is edge-triggered (ADR-0011): status reporting IS the
	// readiness surface, so a failure must be visible at the default level
	// without logging once per interval while it persists.
	statusPublishFailing degraded.Condition
	// pathsUnavailable: a source that cannot reach its configured paths seeds
	// nothing, silently, for the whole retry window.
	pathsUnavailable degraded.Condition
	// lifecycleFailing: staleness marking has stopped working.
	lifecycleFailing degraded.Condition

	// bodyPuts records body keys this process stored or found stored. Bodies are
	// content-addressed, so a repeat key is byte-identical and its Put is waste.
	bodyPuts sync.Map

	// seed supervises the asynchronous initial seed (internal/seedsup).
	seed seedsup.Supervisor

	// phase is the lifecycle phase the periodic reporter publishes. Held as an
	// atomic because the reporter goroutine samples it while Start mutates it.
	phase atomic.Value

	entitiesIndexed atomic.Int64
	parseFailures   atomic.Int64
	errors          atomic.Int64

	// reindexError is the latest failure of the last completed periodic
	// reindex, nil when none of its folders failed (#452).
	reindexError atomic.Pointer[seedsup.Error]

	// boundariesSkipped counts nested git working trees (submodules, foreign
	// repos) the walk refused to enter. Non-zero is informational, not an
	// error: those trees belong to their own source scope.
	boundariesSkipped atomic.Int64

	// idCollisions counts declarations dropped because an earlier one in the
	// same pass already holds their entity ID (dropDuplicateIDs). Non-zero
	// means a parser identity bug, not lost input.
	idCollisions atomic.Int64

	// Pre-publish seed liveness (async-source-seed 5.7 residual): a large seed
	// spends minutes parsing and offloading bodies before anything publishes,
	// and a frozen publish count alone cannot separate that from a hang. These
	// advance during those windows; seedMetrics mirrors them on /metrics.
	filesParsed     atomic.Int64
	bodiesOffloaded atomic.Int64
	seedMetrics     *entitypub.SeedMetrics

	// Asset-guard withholding (asset-ingestion-guards / #175): minified files
	// indexed without symbol extraction, and cap-breach counts. Aggregated
	// into one seed-end summary; a skipped minified file's symbol count is
	// unknowable by design (it is never parsed), so symbols are counted for
	// cap breaches only.
	// vendoredTwinFiles counts X.js files withheld beside an X.min.js twin;
	// they are not minified, so minifiedFiles does not claim them.
	minifiedFiles     atomic.Int64
	vendoredTwinFiles atomic.Int64
	cappedFiles       atomic.Int64
	cappedSymbols     atomic.Int64

	lastActivityMu sync.RWMutex
	lastActivity   time.Time

	// distinct tracks distinct entity IDs for honest status counts
	// (publish counters inflate under periodic reindex — audit 2026-07-19).
	distinct *entitypub.DistinctTracker

	// Cancel functions for background goroutines
	cancelFuncs []context.CancelFunc
	workers     workerjoin.Group

	// Content hashes for change detection during periodic reindex
	fileHashes   map[string]string // fileHashKey(watch root, relative path) → parseFingerprint (content hash + call targets)
	fileHashesMu sync.RWMutex
	// publishLocks holds one mutex per fileHashKey: publishAndRecord enqueues
	// a file and records its fingerprint under it.
	publishLocks sync.Map

	// sentContainers gates the reindex's folder and repo republishes (#401).
	sentContainers containerSums

	// lifecycleTrigger sends one staleness lifecycle request; nil sends it
	// over NATS (graph.PublishLifecycleTrigger).
	lifecycleTrigger func(ctx context.Context, req graph.LifecycleRunRequest) error
	// now is the lifecycle resync clock; nil means time.Now.
	now func() time.Time

	// seedDone is set once a frozen seed has finished its last path, so the
	// re-link worker may run; relinkCtx is that seed's context, which Stop
	// cancels; relinkRunning coalesces re-link requests into one worker
	// (one-shot-relationship-links D1).
	seedDone      atomic.Bool
	relinkCtx     context.Context
	relinkRunning atomic.Bool
	// afterSeed, set by a test, runs when runSeed has done everything after
	// the seed; relinkIdle runs each time the re-link worker returns. Both nil
	// in production.
	afterSeed  func()
	relinkIdle func()

	// linkFacts records a frozen seed's link statements, which must be
	// visible in the graph before it asks for the links-only pass
	// (one-shot-relationship-links D4); nil unless frozen. Set by Start
	// before the seed runs. linkLister lists the graph for that check (nil
	// means natsClient); linkWait replaces the wait's clock and timer in tests.
	linkFacts  *linkvis.Facts
	linkLister prefixlist.Client
	linkWait   func(*linkvis.Waiter)

	// peers is the registry of Go declaration views this source publishes to
	// and resolves cross-repository calls from (go-cross-repository-call-edges
	// D2); nil disables both.
	peers *peerRegistry
	// peersClosed refuses this component's installs between its Stop and a
	// later Start, so a pass finishing after Stop cannot re-register. Guarded
	// by peers.mu, not c.mu.
	peersClosed bool
}

func (c *Component) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// lifecycleDue reports whether this sweep runs the path's staleness pass:
// the first sweep after boot, after a change or a failed trigger, or once
// the last successful pass is lifecycleResyncInterval old. It marks the
// path current either way.
func (c *Component) lifecycleDue(pw *pathWatcher) bool {
	current := pw.lifecycleCurrent.Swap(true)
	last := pw.lastLifecyclePass.Load()
	resync := last != 0 && c.clock().Sub(time.Unix(0, last)) >= lifecycleResyncInterval
	return !current || resync
}

// NewComponent creates a new ast-source processor component.
func NewComponent(rawConfig json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
	// Start from defaults, then overlay user config.
	config := DefaultConfig()
	decoder := json.NewDecoder(bytes.NewReader(rawConfig))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			err = fmt.Errorf("multiple JSON values")
		}
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	authority, err := sourceauthority.Resolve(deps.Platform, "")
	if err != nil {
		return nil, err
	}
	for _, path := range config.WatchPaths {
		if _, err := sourceauthority.Resolve(deps.Platform, path.Org); err != nil {
			return nil, err
		}
	}

	pubOpts := []entitypub.Option{
		// Publish-boundary telemetry, keyed by instance so one stalled source
		// cannot hide behind healthy siblings. Registry is nil in tests.
		entitypub.WithMetrics(deps.MetricsRegistry, config.InstanceName),
	}
	if deps.NATSClient != nil {
		// Every ast-source publish carries the entity's complete semsource
		// set (TestWatchPublishCarriesTheSeedGroupSet); folders, the repo and
		// body-offload faults are marked SkipReconcile (#336).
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
		authority:   authority,
		name:        "ast-source",
		config:      config,
		publisher:   pub,
		seedMetrics: entitypub.NewSeedMetrics(deps.MetricsRegistry, config.InstanceName),
		distinct:    entitypub.NewDistinctTracker(),
		natsClient:  deps.NATSClient,
		logger:      deps.GetLogger(),
		platform:    deps.Platform,
		fileHashes:  make(map[string]string),
		peers:       processPeers,
	}

	return c, nil
}

// initializeWatchers sets up pathWatcher instances for each configured watch path.
// Safe to call multiple times (e.g., during retry); resets watchers on each call.
func (c *Component) initializeWatchers() error {
	c.watchers = nil

	resolved, err := ResolveWatchPaths(c.config.WatchPaths)
	if err != nil {
		return err
	}
	if err := refuseSharedSystems(resolved); err != nil {
		// Retrying cannot change what the glob matched into one system.
		return retry.NonRetryable(err)
	}

	for _, rp := range resolved {
		// Check that the path is ready — not just that it exists.
		// A git clone creates the directory before populating it.
		if err := workspace.IsRepoReady(rp.AbsPath); err != nil {
			return fmt.Errorf("resolve path %q: %w", rp.AbsPath, err)
		}

		// Compute the scoped system slug once per watch path and pass it to the
		// parsers as their project. Every code-entity constructor slugs it again,
		// so published IDs carry entityid.CodeSystemSlug, which differs from this
		// value at the length cap (#645); a scope matched against those IDs uses
		// CodeSystemSlug. An empty Version produces the bare SystemSlug of
		// project, preserving existing IDs byte-for-byte for clean projects.
		scopedSystem := entityid.ScopedSystemSlug(rp.Config.Project, rp.Config.Version)

		pw := &pathWatcher{
			config:       rp.Config,
			root:         rp.AbsPath,
			scopedSystem: scopedSystem,
			owner:        graph.LifecycleOwner(c.ownerInstance(), rp.AbsPath),
			parsers:      make(map[string]semsourceast.FileParser),
			excludes:     make(map[string]bool),
		}

		// Seed the floor FIRST, then add configured excludes. Additive, never
		// substituted: a config that names one directory must not silently
		// re-enable node_modules. The shipped default config names none at all,
		// which is how ingesting a JS project's dependency tree became the
		// default behaviour.
		for _, exc := range handler.DefaultExcludedDirNames() {
			pw.excludes[exc] = true
		}
		for _, exc := range rp.Config.Excludes {
			pw.excludes[exc] = true
		}

		languages := rp.Config.Languages
		if len(languages) == 0 {
			languages = []string{"go"}
		}

		for _, lang := range languages {
			// Pass scopedSystem as the project so all entity IDs produced by the
			// parser use the consistent, version-scoped system segment.
			parser, err := semsourceast.DefaultRegistry.CreateParser(lang, c.authority, scopedSystem, rp.AbsPath)
			if err != nil {
				return fmt.Errorf("create parser for %s: %w", lang, err)
			}
			c.admitLookups(pw, parser)
			pw.parsers[lang] = parser
		}

		// Resolve extension → language once, here, rather than per file: the
		// answer depends only on the declared language set, and computing it
		// once is what makes it impossible for two files with the same
		// extension to be routed differently within one watch path.
		pw.routes = routeExtensions(languages, semsourceast.DefaultRegistry.GetExtensionsForParser)

		c.watchers = append(c.watchers, pw)
	}

	if len(c.watchers) == 0 {
		return fmt.Errorf("no valid watch paths configured")
	}
	return nil
}

// Initialize prepares the component (no-op; preparation happens in NewComponent).
func (c *Component) Initialize() error {
	return nil
}

// statusReportInterval is how often a source republishes its status. It applies
// during the initial seed as well as the watch phase, so "is this moving?" is
// answerable on a fixed cadence regardless of corpus size — a per-entity or
// per-file signal would scale its own cost with the corpus and emit nothing at
// all in the pathological case where no entities are moving.
const statusReportInterval = 30 * time.Second

// Start begins AST indexing: initial pass, file watchers, and periodic reindex.
// Watch paths may not exist yet (e.g., when a git clone is in progress), so
// watcher initialization is retried with exponential backoff.
func (c *Component) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return fmt.Errorf("component already running")
	}
	c.mu.Unlock()
	if c.peers != nil {
		c.peers.open(c)
	}

	runCtx := context.WithoutCancel(ctx)
	c.publisher.Start(runCtx)
	c.initBodyStore(ctx)
	c.linkFacts = nil
	if c.frozen() {
		c.linkFacts = &linkvis.Facts{}
	}
	c.seedDone.Store(false)

	c.seedLoss.Begin(c.publisher.Lost())
	c.publishStatusReport(ctx, "ingesting")

	c.startProgressReporting(runCtx)

	// Everything from here is unbounded — the path retry alone is ~30 attempts —
	// so it runs in a supervised goroutine and Start returns. Holding the
	// lifecycle hook across it blocks the framework's component-start barrier,
	// which in turn prevents the HTTP status and metrics listeners from binding
	// at all (semstreams#867): the surfaces stay dark for the whole seed, which
	// is exactly when an operator needs them.
	c.markRunning()
	c.seed.Start(runCtx, c.logger, c.runSeed)
	return nil
}

// seed performs the initial index and everything sequenced after it. It runs in
// its own goroutine; failures surface through the source's error count and a
// WARN rather than as a Start error, because there is no longer a Start to fail.
func (c *Component) runSeed(ctx context.Context) error {
	// Initialize watchers with retry — paths may not exist yet if a git
	// clone is still in progress (repo expansion pattern).
	err := retry.Do(ctx, retry.Persistent(), func() error {
		initErr := c.initializeWatchers()
		if retry.IsNonRetryable(initErr) {
			return initErr // a refused configuration, not a path still on its way
		}
		if initErr != nil {
			// Bounded by retry.Persistent (~30 attempts), but a source that never
			// reaches its paths seeds nothing at all — surface it once rather than
			// leaving the whole wait at Debug, where it was invisible.
			c.pathsUnavailable.Enter(c.logger,
				"source paths are not available yet — seeding cannot start", "error", initErr)
			return initErr
		}
		c.pathsUnavailable.Clear(c.logger, "source paths became available")
		return nil
	})
	if err != nil {
		return fmt.Errorf("initialize watchers: %w", err)
	}

	for _, pw := range c.watchers {
		c.logger.Info("Initializing path watcher",
			"path", pw.root,
			"org", pw.config.Org,
			"project", pw.config.Project,
			"languages", pw.config.Languages)
	}

	c.logger.Info("Starting initial code index", "paths", len(c.watchers))

	totalFiles := 0
	for _, pw := range c.watchers {
		n, err := c.seedPath(ctx, pw)
		if err != nil {
			return err
		}
		totalFiles += n
	}

	c.logger.Info("Initial index complete",
		"paths", len(c.watchers),
		"files", totalFiles,
		"entities", c.entitiesIndexed.Load(),
		"parse_failures", c.parseFailures.Load())

	c.logGuardSummary()

	c.publishStatusReport(ctx, "watching")
	c.reportWhenSettled(ctx)
	c.awaitLinkVisibility(ctx)
	if c.frozen() {
		// Paths whose read missed another path's first view during the seed
		// were marked meanwhile; they re-link now (one-shot-relationship-links D1).
		c.relinkCtx = ctx
		c.seedDone.Store(true)
		c.relinkMissedPeers()
	}

	// Collect cancel funcs locally, then assign under lock to avoid races with Stop.
	// The status reporter is already running (started before the seed).
	var cancels []context.CancelFunc

	if c.config.WatchEnabled {
		for _, pw := range c.watchers {
			cancel, err := c.startWatcher(ctx, pw)
			if err != nil {
				c.logger.Warn("Failed to start file watcher",
					"path", pw.root,
					"error", err)
				continue
			}
			cancels = append(cancels, cancel)
		}
	}

	if c.config.IndexInterval != "" {
		cancel := c.startPeriodicIndex(ctx)
		cancels = append(cancels, cancel)
	}
	if c.config.WatchEnabled {
		cancels = append(cancels, c.startLifecycleRecovery(ctx))
	}

	c.mu.Lock()
	c.cancelFuncs = append(c.cancelFuncs, cancels...)
	c.mu.Unlock()

	if c.afterSeed != nil {
		c.afterSeed()
	}
	return nil
}

// seedPath runs the initial index of one watch path and returns how many files
// it parsed.
func (c *Component) seedPath(ctx context.Context, pw *pathWatcher) (int, error) {
	results, peers, err := c.walkPass(ctx, pw)
	if err != nil {
		return 0, fmt.Errorf("initial index failed for %s: %w", pw.root, err)
	}
	if c.frozen() {
		// What a re-link must find unchanged (one-shot-relationship-links D2).
		pw.seedInputs = peers.inputs
		pw.seedHashes = make(map[string]string, len(results))
		for _, r := range results {
			pw.seedHashes[r.Path] = r.Hash
		}
		pw.seedFailed = maps.Clone(pw.parseFailed)
		pw.seedCheckInputs = checkInputs(pw.root, results)
	}

	res := c.typeCheck(ctx, pw, results, moduleLoads(pw.root, results), peers, nil)
	if c.frozen() {
		pw.seedResolution = res
	}
	pw.setGoDecls(results)
	pw.withholdFoldedTargets(results)
	fps := fingerprints(results)

	// One entity per ID across the whole watch path, before anything reads
	// the results: path sanitizing folds a/b.ts and a-b.ts onto one segment.
	pw.setFolded(c.dropDuplicateIDs(results, nil))

	// Resolve cross-file type references now that the whole watch path is
	// parsed. Languages whose names map deterministically onto paths (Go,
	// Java, Python) resolve inside the parser; C++ cannot, because nothing
	// ties `class Foo` to a file without a preprocessor and include paths.
	// Doing it here — over the complete result set — keeps it deterministic
	// and independent of walk order.
	for _, parser := range pw.parsers {
		if r, ok := parser.(typeRefResolver); ok {
			r.ResolveTypeRefs(results)
		}
	}

	// Publish repo and folder hierarchy entities before file/symbol entities.
	// BuildHierarchy sets each file's parent edge; the containers come from
	// the file set. Nothing is known to have changed on the first pass of a
	// process, so nothing reconciles (the restart gap, semengine#730).
	semsourceast.BuildHierarchy(results, c.authority, pw.scopedSystem)
	pw.filesMu.Lock()
	if changed := pw.replaceFiles(results); len(results) > 0 {
		c.publishContainers(ctx, pw, changed, true, false, false)
	}
	pw.filesMu.Unlock()

	accepted := true
	for _, result := range results {
		// A cancelled seed stops at the next file rather than publishing on.
		if err := ctx.Err(); err != nil {
			return 0, fmt.Errorf("initial index of %s: %w", pw.root, err)
		}
		if err := c.publishAndRecord(ctx, pw, result, fps[result], false); err != nil {
			c.logger.Warn("Failed to publish parse result",
				"path", result.Path,
				"error", err)
			c.incrementErrors()
			accepted = false
		}
	}
	c.installView(ctx, pw, results, accepted, peers)
	return len(results), nil
}

// markRunning marks the component live. "Running" means started, NOT seeded —
// those are now genuinely different states, and `phase` is what distinguishes
// them (ingesting vs watching).
func (c *Component) markRunning() {
	c.mu.Lock()
	c.running = true
	c.startTime = time.Now()
	c.mu.Unlock()
}

// startWatcher starts the file system watcher for a specific path.
// Returns the cancel func for the watcher goroutine.
func (c *Component) startWatcher(ctx context.Context, pw *pathWatcher) (context.CancelFunc, error) {
	excludes := make([]string, 0, len(pw.excludes))
	for exc := range pw.excludes {
		excludes = append(excludes, exc)
	}

	debounceDelay := 100 * time.Millisecond
	if c.config.CoalesceMs > 0 {
		debounceDelay = time.Duration(c.config.CoalesceMs) * time.Millisecond
	}

	watcherConfig := semsourceast.WatcherConfig{
		RepoRoot:       pw.root,
		Authority:      c.authority,
		Project:        pw.config.Project,
		DebounceDelay:  debounceDelay,
		Logger:         c.logger,
		FileExtensions: pw.config.GetFileExtensions(),
		ExcludeDirs:    excludes,
	}

	watcher, err := semsourceast.NewWatcherWithParser(watcherConfig, &multiParser{c: c, pw: pw})
	if err != nil {
		return nil, fmt.Errorf("failed to create watcher: %w", err)
	}
	pw.watcher = watcher

	if err := watcher.Start(ctx); err != nil {
		return nil, fmt.Errorf("failed to start watcher: %w", err)
	}

	watchCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))

	c.workers.Go(func() {
		for {
			select {
			case <-watchCtx.Done():
				return
			case event, ok := <-watcher.Events():
				if !ok {
					return
				}
				c.handleWatchEvent(watchCtx, pw, event)
			}
		}
	})

	c.logger.Info("File watcher started",
		"path", pw.root,
		"extensions", pw.config.GetFileExtensions())
	return cancel, nil
}

// multiParser implements semsourceast.FileParser for multi-language support within a path.
type multiParser struct {
	c  *Component
	pw *pathWatcher
}

func (p *multiParser) ParseFile(ctx context.Context, filePath string) (*semsourceast.ParseResult, error) {
	return p.c.parseFileWithWatcher(ctx, p.pw, filePath)
}

// handleWatchEvent processes a file watcher event.
func (c *Component) handleWatchEvent(ctx context.Context, pw *pathWatcher, event semsourceast.WatchEvent) {
	c.updateLastActivity()

	switch event.Operation {
	case semsourceast.OpCreate, semsourceast.OpModify:
		// A file that comes back clears its stale marker on the next sweep's
		// pass. The event already added it to the file set, so a file restored
		// with the content it had before (the same hash) shows that sweep no
		// change and nothing else would run the pass.
		pw.lifecycleCurrent.Store(false)
		if event.Result != nil && !c.refuseFoldedFile(pw, event.Result) {
			// The watch result never passes through BuildHierarchy, so the
			// file's parent edge is set here to match the full index. A new
			// path republishes its ancestors with complete sets (#347).
			if fe := event.Result.FileEntity; fe != nil {
				fe.ContainedBy = semsourceast.FileParentID(event.Result.Path, c.authority, pw.scopedSystem)
				c.watchContainers(ctx, pw, func() []string {
					if pw.addFile(event.Result.Path, fe.ID) {
						return []string{event.Result.Path}
					}
					return nil
				})
			}

			// The edited file's package is re-checked as a whole, and every
			// sibling whose edges changed republishes after it (D6).
			siblings := c.recheckPackage(ctx, pw, event.Result)
			pw.dropFoldedTargets(event.Result)
			if err := c.publishAndRecord(ctx, pw, event.Result, parseFingerprint(event.Result), true); err != nil {
				c.logger.Warn("Failed to publish parse result",
					"path", event.Path,
					"error", err)
				c.incrementErrors()
			} else {
				// A symbol the edit removed or restored is judged by the
				// file's new contains set, which no sweep may come to read
				// (#458 D2).
				c.publishSiblings(ctx, pw, siblings)
				c.triggerLifecycleAfterSettle(ctx, pw)
			}
		}
	case semsourceast.OpDelete:
		c.logger.Debug("File deleted", "path", event.Path)
		c.watchContainers(ctx, pw, func() []string { return pw.removeFiles(event.Path) })
		// The package loses the file: its siblings re-check without it (D6).
		if strings.EqualFold(filepath.Ext(event.Path), ".go") {
			pw.updateGoDecls(nil, event.Path)
			c.publishSiblings(ctx, pw, c.recheckDir(ctx, pw, filepath.Dir(filepath.ToSlash(event.Path)), nil, event.Path))
		}
		if c.deleteTriggersLifecycleRun() {
			req := lifecycleRunRequestFor(pw, graph.LifecycleReasonFileDeleted)
			req.Deleted = []string{filepath.ToSlash(event.Path)}
			c.workers.Go(func() { c.sendLifecycleRequest(ctx, pw, req) })
		}
	}

	if event.Error != nil {
		c.logger.Warn("Watch event error",
			"path", event.Path,
			"error", event.Error)
		c.incrementErrors()
		// A Go file that no longer parses leaves its package uncheckable:
		// the siblings re-check, without it, and fall back to hand (D6).
		if event.Result == nil && strings.EqualFold(filepath.Ext(event.Path), ".go") {
			c.publishSiblings(ctx, pw, c.recheckDir(ctx, pw, filepath.Dir(filepath.ToSlash(event.Path)), nil, event.Path))
		}
	}
}

// startPeriodicIndex starts periodic full reindex.
// Returns the cancel func for the reindex goroutine, or nil if the interval is invalid.
func (c *Component) startPeriodicIndex(ctx context.Context) context.CancelFunc {
	interval, err := time.ParseDuration(c.config.IndexInterval)
	if err != nil {
		c.logger.Warn("Invalid index interval, skipping periodic index", "error", err)
		return nil
	}

	indexCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))

	c.workers.Go(func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-indexCtx.Done():
				return
			case <-ticker.C:
				c.performFullIndex(indexCtx)
			}
		}
	})

	c.logger.Info("Periodic index started", "interval", interval)
	return cancel
}

// watchFailed is the status code of a folder that cannot be reindexed, the
// producer side of source-manifest's WatchFailed.
const watchFailed = "WATCH_FAILED"

// reindexFailure describes a failed reindex of a configured folder for the
// status surface: the path as configured and a fixed cause. The raw error,
// which names paths inside the folder, goes to the log only.
func reindexFailure(configured string, err error) *seedsup.Error {
	cause := "it could not be read"
	switch {
	case errors.Is(err, fs.ErrNotExist):
		cause = "it, or something in it, does not exist any more"
	case errors.Is(err, fs.ErrPermission):
		cause = "permission denied while reading it"
	}
	return &seedsup.Error{
		Code:      watchFailed,
		Message:   fmt.Sprintf("code folder %s cannot be reindexed: %s", configured, cause),
		Timestamp: time.Now().UTC(),
	}
}

// lastError reports a folder that cannot be reindexed, otherwise the seed's
// error.
func (c *Component) lastError() *seedsup.Error {
	if err := c.reindexError.Load(); err != nil {
		return err
	}
	return c.seed.LastError()
}

// performFullIndex performs a full reindex of all watched paths.
// Files whose content hash hasn't changed since the last index are skipped.
// A folder that fails shows in last_error until a pass in which none fails.
func (c *Component) performFullIndex(ctx context.Context) {
	c.logger.Debug("Starting periodic reindex")

	totalFiles := 0
	published := 0
	var failure *seedsup.Error
	for _, pw := range c.watchers {
		scanned, pub, err := c.reindexPath(ctx, pw)
		if ctx.Err() != nil {
			// Stopped mid-sweep: a shutdown, neither a failed reindex nor a
			// clean one. A stop during the last file's publish returns no error.
			return
		}
		if err != nil {
			c.logger.Error("Periodic reindex failed",
				"path", pw.root,
				"error", err)
			c.incrementErrors()
			failure = reindexFailure(pw.config.Path, err)
			continue
		}
		totalFiles += scanned
		published += pub

		// The first sweep after boot announces scope to the staleness
		// lifecycle pass, so a delete that happened while semsource was down
		// (no fsnotify event ever fired) is still detected (design D2:
		// graph-derived, restart-proof). Later sweeps announce it only when
		// something changed since, a trigger failed, or the last successful
		// pass is lifecycleResyncInterval old (#438).
		//
		// shortcut: a pass that runs before this sweep's buffered entitypub
		// writes land converges within lifecycleResyncInterval rather than on
		// the next sweep; upgrade if that lag is observed to matter, or when
		// the pass can read the publisher's settled state.
		//
		// A sweep that ticks while its last pass awaits a reply skips the due
		// check, so a change or failure it would consume is still due after.
		if !pw.sweepPassInFlight.Load() && c.lifecycleDue(pw) {
			pw.sweepPassInFlight.Store(true)
			c.workers.Go(func() {
				defer pw.sweepPassInFlight.Store(false)
				c.sendLifecycleRun(ctx, pw, graph.LifecycleReasonPathMissing)
			})
		}
	}

	c.reindexError.Store(failure)

	c.logger.Debug("Periodic reindex complete",
		"files_scanned", totalFiles,
		"files_published", published,
		"files_skipped", totalFiles-published)
}

// reindexPath reparses one watch path and republishes what changed. It
// returns how many files it scanned and how many it republished.
func (c *Component) reindexPath(ctx context.Context, pw *pathWatcher) (scanned, published int, err error) {
	return c.reindexPathGuarded(ctx, pw, nil)
}

// reindexPathGuarded is reindexPath with guard, when set, judging the walk
// before anything is published or the view replaced: an error from it ends the
// pass with nothing changed (one-shot-relationship-links D2).
func (c *Component) reindexPathGuarded(ctx context.Context, pw *pathWatcher, guard func([]*semsourceast.ParseResult, passPeers) error) (scanned, published int, err error) {
	prevFailed := pw.parseFailed
	results, peers, err := c.walkPass(ctx, pw)
	if err != nil {
		return 0, 0, err
	}
	if guard != nil {
		if err := guard(results, peers); err != nil {
			pw.parseFailed = prevFailed
			return 0, 0, err
		}
	}
	if guard != nil && pw.seedResolution != nil {
		c.reapplySeedCheck(pw, results, peers)
	} else {
		c.typeCheck(ctx, pw, results, moduleLoads(pw.root, results), peers, nil)
	}
	failedChanged := !maps.Equal(prevFailed, pw.parseFailed)
	pw.setGoDecls(results)

	// Decide what changed before deduplicating: the dedup needs it to
	// know whose drops are already counted.
	pw.withholdFoldedTargets(results)
	fps := fingerprints(results)
	unchanged := make(map[*semsourceast.ParseResult]bool, len(results))
	for _, result := range results {
		if fp := fps[result]; fp != "" {
			if old, ok := c.getFileHash(pw, result.Path); ok && old == fp {
				unchanged[result] = true
			}
		}
	}

	// The same cross-file dedup as the seed, so the hierarchy below never
	// re-adds a folded file the seed dropped (its folder or the repo would
	// gain a contains edge to the survivor's file entity). Quiet for
	// unchanged files: the seed or an earlier reindex counted their drops,
	// and this pass republishes nothing for them. A changed file counts
	// again, as it does on the per-file path. An unchanged file dropped
	// whole for the first time is a NEW fold (a newcomer walked first and
	// took the shared ID), so it counts too.
	released := pw.setFolded(c.dropDuplicateIDs(results, func(r *semsourceast.ParseResult, wholeFile bool) bool {
		return unchanged[r] && (!wholeFile || pw.isFolded(r.Path))
	}))

	// Re-publish hierarchy entities on reindex (idempotent — deterministic
	// IDs); the containers whose set changed since the last pass reconcile.
	semsourceast.BuildHierarchy(results, c.authority, pw.scopedSystem)
	pw.filesMu.Lock()
	setChanged := pw.replaceFiles(results)
	dropped := pw.droppedPaths(setChanged)
	c.publishContainers(ctx, pw, setChanged, true, true, true)
	pw.filesMu.Unlock()
	detachedGone := pw.syncDetached(dropped)

	accepted := true
	for _, result := range results {
		if err := ctx.Err(); err != nil {
			return scanned, published, err
		}
		scanned++

		// A file the fold no longer covers (its survivor is gone) was
		// never published under its own entities, whatever its hash says.
		if unchanged[result] && !released[result.Path] {
			continue
		}
		// Changed means this process recorded a different fingerprint (its
		// content or its resolved call targets): a new or released file has
		// nothing stale this process can know about.
		fp := fps[result]
		old, known := c.getFileHash(pw, result.Path)
		changed := known && fp != "" && old != fp

		if err := c.publishAndRecord(ctx, pw, result, fp, changed); err != nil {
			c.logger.Warn("Failed to publish parse result during reindex",
				"path", result.Path,
				"error", err)
			c.incrementErrors()
			accepted = false
		}
		published++
	}
	c.installView(ctx, pw, results, accepted, peers)

	// A path added or gone since the last pass (a delete no watch event saw,
	// with watch off or while it was down, including of a file that no longer
	// parses), a delete of a file the walk no longer reaches (#445), or a
	// republished file is news to the staleness pass.
	if len(setChanged) > 0 || failedChanged || detachedGone || published > 0 {
		pw.lifecycleCurrent.Store(false)
	}
	return scanned, published, nil
}

// deleteTriggersLifecycleRun reports whether an OpDelete event should
// announce scope to the staleness lifecycle pass. False only when watching
// is disabled — a frozen source (D5) never goes stale, so its vanished paths
// must never be marked. The fast-path watcher goroutine only runs when
// WatchEnabled is true anyway, so this is belt-and-suspenders, but it keeps
// the invariant directly unit-testable without a live fsnotify pipeline.
func (c *Component) deleteTriggersLifecycleRun() bool {
	return c.config.WatchEnabled
}

// lifecycleRunRequestFor builds the staleness lifecycle trigger request for
// one watch path. Pure (no I/O) so the scope-wiring is unit-testable without
// a NATS connection.
func lifecycleRunRequestFor(pw *pathWatcher, reason string) graph.LifecycleRunRequest {
	// Systems names the published segment, not pw.scopedSystem: they differ
	// at the length cap (#645).
	return graph.LifecycleRunRequest{
		Org:      pw.config.Org,
		Systems:  []string{entityid.CodeSystemSlug(pw.config.Project, pw.config.Version)},
		RootPath: pw.root,
		Reason:   reason,
		// Only this root's entities answer to its stat; a shared project
		// does not make another root's artifacts this root's to judge (#286).
		Owner: pw.owner,
	}
}

// triggerLifecycleRun announces this watch path's scope to the staleness
// lifecycle pass (processor/supersession), fired in the background so the
// watch/reindex loop is never blocked on a full graph pass. Callers gate
// whether to call this at all (the fast path only when WatchEnabled; the
// periodic sweep only ever runs when IndexInterval is set) — this method
// itself does not re-derive scope-eligibility, since "watch:false with an
// explicit index_interval" is a legitimate tracked source (D5), not a frozen
// one, and the two call sites have different preconditions.
func (c *Component) triggerLifecycleRun(ctx context.Context, pw *pathWatcher, reason string) {
	c.workers.Go(func() { c.sendLifecycleRun(ctx, pw, reason) })
}

// triggerLifecycleAfterSettle runs the staleness pass for a watch path once
// every entity the publisher has accepted, this edit's included, is published
// or has failed terminally (#458 D2, review round 2 finding 2). One waiter per
// path waits as long as publication takes, until the watch ends; an edit that
// arrives meanwhile marks the path dirty and the waiter waits again after its
// send, so each edit is followed by a pass that starts after it settled.
// Settling reports publication, not graph-ingest's apply; the recovery pass
// bounds that.
func (c *Component) triggerLifecycleAfterSettle(ctx context.Context, pw *pathWatcher) {
	pw.editPassDirty.Store(true)
	if !pw.editPassWaiting.CompareAndSwap(false, true) {
		return
	}
	c.workers.Go(func() {
		for {
			pw.editPassDirty.Store(false)
			// WaitSettled answers an idle publisher before it looks at ctx: a
			// watch that ended meanwhile sends nothing.
			if c.publisher.WaitSettled(ctx) != nil || ctx.Err() != nil {
				pw.editPassWaiting.Store(false)
				return
			}
			c.sendLifecycleRun(ctx, pw, graph.LifecycleReasonPathMissing)
			if pw.editPassDirty.Load() {
				continue
			}
			pw.editPassWaiting.Store(false)
			// An edit that found the waiter still set before the line above
			// has marked the path dirty: take the waiter back for it.
			if !pw.editPassDirty.Load() || !pw.editPassWaiting.CompareAndSwap(false, true) {
				return
			}
		}
	})
}

// startLifecycleRecovery runs the staleness pass for every watch path each
// lifecycleResyncInterval while watching, whatever index_interval is (#458
// D2): an edit whose pass read containment graph-ingest had not yet applied
// is re-judged within that interval even when no sweep runs. Every tick runs
// the pass; a due check that skipped one could stretch the bound past it.
func (c *Component) startLifecycleRecovery(ctx context.Context) context.CancelFunc {
	recoveryCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	c.workers.Go(func() {
		ticker := time.NewTicker(lifecycleResyncInterval)
		defer ticker.Stop()
		c.runLifecycleRecovery(recoveryCtx, ticker.C)
	})
	return cancel
}

// runLifecycleRecovery triggers a pass for every watch path on each tick until
// ctx ends.
func (c *Component) runLifecycleRecovery(ctx context.Context, ticks <-chan time.Time) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			for _, pw := range c.watchers {
				c.triggerLifecycleRun(ctx, pw, graph.LifecycleReasonPathMissing)
			}
		}
	}
}

// sendLifecycleRun sends one staleness request for pw and records whether it
// was accepted, so a refused one is retried by the next sweep.
func (c *Component) sendLifecycleRun(ctx context.Context, pw *pathWatcher, reason string) {
	c.sendLifecycleRequest(ctx, pw, lifecycleRunRequestFor(pw, reason))
}

// sendLifecycleRequest sends req for pw and records whether it was accepted.
func (c *Component) sendLifecycleRequest(ctx context.Context, pw *pathWatcher, req graph.LifecycleRunRequest) {
	send := c.lifecycleTrigger
	if send == nil {
		send = func(ctx context.Context, req graph.LifecycleRunRequest) error {
			_, err := graph.PublishLifecycleTrigger(ctx, c.natsClient, req)
			return err
		}
	}
	sentAt := c.clock()
	runCtx, cancel := context.WithTimeout(ctx, lifecycleTriggerTimeout)
	defer cancel()
	if err := send(runCtx, req); err != nil {
		// The request was refused or unanswered, so no pass is queued
		// and the next sweep retries. A pass that fails after being
		// accepted is not seen here; the resync retries it.
		pw.lifecycleCurrent.Store(false)
		// "degraded" is in the original message: when this fails, staleness
		// marking stops and retracted entities linger. Edge-triggered (ADR-0011).
		c.lifecycleFailing.Enter(c.logger,
			"staleness lifecycle trigger is failing — retractions may linger",
			"path", pw.root, "reason", req.Reason, "error", err)
	} else {
		pw.lastLifecyclePass.Store(sentAt.UnixNano())
		c.lifecycleFailing.Clear(c.logger, "staleness lifecycle trigger recovered")
	}
}

// parseDirectory parses all source files in a directory using the path's configured parsers.
func (c *Component) parseDirectory(ctx context.Context, pw *pathWatcher) ([]*semsourceast.ParseResult, error) {
	results, _, err := c.walkPass(ctx, pw)
	return results, err
}

// walkPass is parseDirectory that also returns what the pass resolved
// cross-repository calls with, read once before its walk (D2, R2-A).
func (c *Component) walkPass(ctx context.Context, pw *pathWatcher) ([]*semsourceast.ParseResult, passPeers, error) {
	var results []*semsourceast.ParseResult
	failed := map[string]bool{}
	peers := c.passPeers(pw)
	// This seed or sweep walk owns its scope: the parses it starts share one
	// discovery per module, and a watch parse never sees it
	// (go-test-implementers D5).
	ctx = semsourceast.WithWalkScope(ctx)
	if c.frozen() {
		// A frozen path records what its parses resolve against, so a re-link
		// can be compared with its seed (one-shot-relationship-links D2).
		peers.inputs = golang.WalkInputs(semsourceast.WalkScopeFrom(ctx), pw.parsers["go"])
	}

	skipped, err := inroot.Walk(pw.root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		if info.IsDir() {
			base := filepath.Base(path)
			if pw.excludes[base] || strings.HasPrefix(base, ".") {
				return filepath.SkipDir
			}
			if path != pw.root && buildoutput.IsCargoTarget(path) {
				return filepath.SkipDir
			}
			if path != pw.root && gitboundary.IsBoundary(path) {
				c.boundariesSkipped.Add(1)
				return filepath.SkipDir
			}
			return nil
		}

		result, err := c.parseFile(ctx, pw, path, peers)
		if pw.walkFileDone != nil {
			pw.walkFileDone(path)
		}
		if err != nil && ctx.Err() != nil {
			return ctx.Err() // a canceled parse ends the walk
		}
		if err != nil {
			c.logger.Warn("Failed to parse file",
				"path", path,
				"error", err)
			c.incrementParseFailures()
			failed[path] = true
			return nil
		}

		if result != nil {
			results = append(results, result)
		}
		return nil
	})

	if err != nil {
		return nil, peers, fmt.Errorf("walk directory: %w", err)
	}
	inroot.Report(c.logger, pw.root, skipped)

	pw.parseFailed = failed
	if peers.inputs != nil {
		peers.inputs.Add("passroot", fmt.Sprintf("%t|%s", peers.err != nil, peers.root))
	}
	return results, peers, nil
}

// parseFileWithWatcher parses a single file using the appropriate parser from
// the pathWatcher, resolving cross-repository calls from a fresh registry read.
func (c *Component) parseFileWithWatcher(ctx context.Context, pw *pathWatcher, filePath string) (*semsourceast.ParseResult, error) {
	var peers passPeers
	if lang := pw.routes[strings.ToLower(filepath.Ext(filePath))]; lang == "go" || lang == "java" {
		peers = c.passPeers(pw)
	}
	return c.parseFile(ctx, pw, filePath, peers)
}

// parseFile is parseFileWithWatcher with what the caller's pass resolves with.
func (c *Component) parseFile(ctx context.Context, pw *pathWatcher, filePath string, peers passPeers) (*semsourceast.ParseResult, error) {
	ext := strings.ToLower(filepath.Ext(filePath))

	// Routed through the precomputed table rather than by scanning pw.parsers.
	// That scan ranged a map, so once two declared languages claimed one
	// extension — which C and C++ both do, on ".h" — the parser that read a
	// given file was chosen by Go's randomized map order. The same header could
	// then be parsed as a different language from one run to the next, changing
	// the {domain} segment of every entity ID it produced.
	lang, ok := pw.routes[ext]
	if !ok {
		return nil, nil // Unsupported file type — skip silently
	}
	parser, ok := pw.parsers[lang]
	if !ok {
		return nil, nil
	}

	// Serialize: parser instances hold per-file state (tree-sitter + import
	// bindings) that the watcher and reindex goroutines must not interleave.
	// Held only across one file, so reindex releases between files and watch
	// events still make progress.
	// Asset guard (asset-ingestion-guards / #175): a minified asset is indexed
	// as its file entity only, without ever running tree-sitter. Sits after
	// route resolution so watch events and periodic reindex are covered
	// identically, and before parseMu so a 3.5MB bundle never holds the lock.
	if res := c.minifiedFileResult(pw, filePath, lang); res != nil {
		c.filesParsed.Add(1)
		c.seedMetrics.IncFilesParsed()
		return res, nil
	}

	pw.parseMu.Lock()
	pv, hasPeers := parser.(peerViewer)
	if hasPeers {
		pv.SetPeers(peers.lookup, peers.root)
	}
	jv, hasJavaPeers := parser.(javaPeerViewer)
	if hasJavaPeers {
		jv.SetPeers(peers.java)
	}
	res, err := parser.ParseFile(ctx, filePath)
	if hasPeers {
		pv.SetPeers(nil, "") // a long-lived parser holds no other path's views between parses
	}
	if hasJavaPeers {
		jv.SetPeers(nil)
	}
	pw.parseMu.Unlock()
	if err == nil && res != nil {
		// The loud backstop behind detection: strip symbols past the cap.
		res = c.enforceSymbolCap(res)
		if dropped := res.LiteralsDropped(); dropped > 0 {
			c.logger.Debug("literals left out for size or the per-symbol cap", "file", filePath, "dropped", dropped)
		}
		// Liveness during the pre-publish parse window: the publish count is
		// flat while a watch path parses, and this is what proves the seed is
		// working rather than wedged (async-source-seed 5.7).
		c.filesParsed.Add(1)
		c.seedMetrics.IncFilesParsed()
	}
	return res, err
}

// publishParseResult converts a ParseResult's entities to EntityPayload messages and publishes them.
// reconcile is true only when this process knows the file's content changed
// (a watch edit, or a reindex whose hash differs from the one it recorded):
// only then can a republish have dropped predicates worth a reconcile's round
// trips (#336 owner ruling, task 5.2). The first pass after a start passes
// false, so a file edited while semsource was down keeps its dropped
// predicates until its next edit; the upstream complete-set intent
// (semengine#730) closes that.
//
// It reports how many entities it enqueued, and deferred when a requested
// reconcile was skipped for an entity whose body could not be stored: the
// caller keeps that reconciliation owed (publishAndRecord).
func (c *Component) publishParseResult(ctx context.Context, result *semsourceast.ParseResult, pw *pathWatcher, reconcile bool) (published int, deferred bool, err error) {
	// Watch and reindex arrive here one file at a time; the initial index has
	// already deduplicated across the watch path, so this is a no-op for it.
	c.dropDuplicateIDs([]*semsourceast.ParseResult{result}, nil)
	bodies := c.bodiesForResult(ctx, result, pw.root)
	for _, entity := range result.Entities {
		if err := ctx.Err(); err != nil {
			return published, deferred, err
		}
		// Stamp raw source identity + version (ADR-0008 #2) so the entity's triple
		// builder emits code.artifact.project / code.artifact.version. These come
		// from the watch-path config; the parser only sees the folded system slug.
		entity.Project = pw.config.Project
		entity.Version = pw.config.Version
		state := entity.EntityState()
		// Zero value for a container / body-less entity: nil triples (append is a
		// no-op) and a nil StorageRef.
		body := bodies[state.ID]
		state.Triples = append(state.Triples, body.triples...)
		state.Triples = append(state.Triples, graph.LifecycleOwnerTriple(state.ID, pw.owner, state.UpdatedAt))
		payload, err := payloadFromASTState(state, body.ref)
		if err != nil {
			return published, deferred, fmt.Errorf("invalid AST entity state %s: %w", state.ID, err)
		}
		payload.SkipReconcile = !reconcile || body.faulted
		if err := c.publishEntity(ctx, payload); err != nil {
			return published, deferred, fmt.Errorf("publish entity %s: %w", state.ID, err)
		}
		published++
		deferred = deferred || (reconcile && body.faulted)
		c.entitiesIndexed.Add(1)
		c.distinct.Observe(state.ID)
		c.updateLastActivity()
	}
	return published, deferred, nil
}

// payloadFromASTState builds a Graphable payload from an AST entity state. ref is
// the entity's verbatim-body StorageReference (nil for entities with no offloaded
// body — containers, or when no body store is wired); when set it points at the
// same CONTENT blob as the code.body.* handle triples so graph-embedding embeds
// the body via the shared StoreRegistry (ADR-063).
func payloadFromASTState(state *semsourceast.EntityState, ref *message.StorageReference) (*graph.EntityPayload, error) {
	payload := &graph.EntityPayload{
		ID:                  state.ID,
		TripleData:          ontology.StampClass(state.ID, state.Triples, state.UpdatedAt),
		UpdatedAt:           state.UpdatedAt,
		Storage:             ref,
		IndexingProfileHint: state.IndexingProfile,
	}
	if err := entitypub.ValidatePayload(payload); err != nil {
		return nil, err
	}
	return payload, nil
}

// ownerInstance is the instance part of this source's lifecycle owner keys.
func (c *Component) ownerInstance() string {
	if c.config.InstanceName != "" {
		return c.config.InstanceName
	}
	return "ast-source"
}

// publishEntity enqueues an EntityPayload for buffered publishing via the entity publisher.
func (c *Component) publishEntity(ctx context.Context, payload *graph.EntityPayload) error {
	c.linkFacts.Record(payload.ID, payload.TripleData)
	return c.publisher.Send(ctx, payload)
}

// frozen reports a source indexed once: no watcher and no periodic sweep
// (entity-staleness D5), so nothing after the seed asks for a lifecycle pass.
func (c *Component) frozen() bool {
	return !c.config.WatchEnabled && c.config.IndexInterval == ""
}

// awaitLinkVisibility ends a frozen seed's recording and, once the publisher
// has settled it, waits for its link statements to be visible in the graph,
// then asks for one links-only pass (one-shot-relationship-links D4).
func (c *Component) awaitLinkVisibility(ctx context.Context) {
	facts := c.linkFacts
	if facts == nil {
		return
	}
	facts.Seal()
	send := c.lifecycleTrigger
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

// incrementErrors safely increments the error counter.
func (c *Component) incrementErrors() {
	c.errors.Add(1)
}

// incrementParseFailures safely increments the parse failure counter.
func (c *Component) incrementParseFailures() {
	c.parseFailures.Add(1)
}

// fileHashKey keys a file's hash by its watch root as well as its
// root-relative path: two watch paths can hold the same relative name, and
// sharing one entry made each walk see the other's file as changed (#438).
func fileHashKey(pw *pathWatcher, path string) string {
	return pw.root + "\x00" + path
}

// setFileHash records a file's parseFingerprint for one watch path.
func (c *Component) setFileHash(pw *pathWatcher, path, hash string) {
	c.fileHashesMu.Lock()
	c.fileHashes[fileHashKey(pw, path)] = hash
	c.fileHashesMu.Unlock()
}

// getFileHash returns the recorded parseFingerprint for a file of one watch path.
func (c *Component) getFileHash(pw *pathWatcher, path string) (string, bool) {
	c.fileHashesMu.RLock()
	defer c.fileHashesMu.RUnlock()
	hash, ok := c.fileHashes[fileHashKey(pw, path)]
	return hash, ok
}

// startProgressReporting starts the periodic status reporter BEFORE the initial
// index, not after it, so the seed is observable while it runs. The cancel is
// registered immediately: the initial index can return an error, and a reporter
// registered only on the success path would leak on that return.
func (c *Component) startProgressReporting(ctx context.Context) {
	cancel := c.startStatusReporter(ctx)
	c.mu.Lock()
	c.cancelFuncs = append(c.cancelFuncs, cancel)
	c.mu.Unlock()
}

// setPhase records the phase the periodic reporter should publish. The reporter
// samples this rather than taking a fixed phase, so ONE reporter covers both the
// seed and the watch window (ingest-observability D2).
func (c *Component) setPhase(phase string) { c.phase.Store(phase) }

// currentPhase returns the phase to report, defaulting to the seeding phase:
// the reporter starts before the initial index completes.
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
		SourceType:   "ast",
		Phase:        phase,
		// doc-links-status D2: a source indexed once reports its links
		// request; a watched source reports nothing.
		DocLinks: c.linkFacts.State(),
		// Distinct entities, invariant under periodic republication; raw
		// delivery is the separately named delivery figures below
		// (honest-readiness-and-errors D5).
		EntityCount: c.distinct.Count(),
		// Delivery figures: acceptance is not arrival. OfferedTotal is what
		// this source handed to the publisher; DeliveredTotal is what the
		// publisher confirmed onto the stream; LostTotal is the difference
		// that never arrived (overflow drops + terminal failures).
		// Offered includes what the publisher refused on overflow: a drop is a
		// loss of an entity this source had, not a non-event. Counting only
		// accepted hand-offs would put drops in LostTotal but not here, and
		// the figures would not reconcile.
		OfferedTotal:   c.entitiesIndexed.Load() + c.publisher.Dropped(),
		DeliveredTotal: c.publisher.Published(),
		LostTotal:      c.publisher.Lost(),
		SeedLost:       c.seedLoss.LostSince(c.publisher.Lost()),
		// Pre-publish liveness (5.7): these advance while DeliveredTotal is flat
		// during parse and body offload, so a plateau reads as work, not a hang.
		FilesParsed:     c.filesParsed.Load(),
		BodiesOffloaded: c.bodiesOffloaded.Load(),
		// Nested git trees the walk refused to enter (submodules, foreign
		// repos) — informational: those trees are other sources' scope.
		BoundariesSkipped: c.boundariesSkipped.Load(),
		IDCollisions:      c.idCollisions.Load(),
		// Delivery truth: parse failures and publisher losses (overflow drops +
		// terminal publish failures) surface here — a healthy-looking status must
		// imply entities actually reached the substrate (no-silent-entity-loss).
		ErrorCount: c.errors.Load() + c.parseFailures.Load() + c.publisher.Lost(),
		TypeCounts: c.distinct.TypeCounts(),
		// A publisher retrying against a refusing transport reports no drops, no
		// failures, and no errors while being functionally stalled. Surfacing the
		// condition is what separates "slow" from "stalled" without reading logs.
		Backpressure: c.publisher.InBackpressure(),
		LastError:    c.lastError(),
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
		// Status reporting IS the readiness surface: if it fails silently the
		// component looks stalled to every consumer while being healthy, or vice
		// versa. Reported on the transition into failure so a persistent outage
		// costs one line, not one per interval.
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
		ticker := time.NewTicker(statusReportInterval)
		defer ticker.Stop()
		for {
			select {
			case <-rCtx.Done():
				return
			case <-ticker.C:
				// Sample the CURRENT phase. Before this, the reporter was started
				// only after the initial index and hardcoded "watching", so a seed
				// published status exactly twice — at its edges — with the counts
				// frozen in between. That is what made a stalled seed
				// indistinguishable from a slow one.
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
	if c.peers != nil {
		c.peers.close(c) // its paths stop serving other sources at once (D2)
	}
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
	// The seed builds the watchers. One that has not joined may still be
	// writing them, so they are left for a retry Stop; the publisher below
	// is stopped regardless.
	if !c.seed.Running() {
		for _, pw := range c.watchers {
			if pw.watcher != nil {
				if err := pw.watcher.Stop(ctx); err != nil {
					result = errors.Join(result, fmt.Errorf("stop file watcher: %w", err))
				}
			}
		}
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

// InputPorts returns configured input port definitions.
// ast-source has no input ports — it generates data from the file system.
func (c *Component) InputPorts() []component.Port {
	return []component.Port{}
}

// OutputPorts returns configured output port definitions.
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
	return astSourceSchema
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
		ErrorCount: int(c.errors.Load() + c.parseFailures.Load() + c.publisher.Lost()),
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
