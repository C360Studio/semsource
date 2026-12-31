package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	// Register language parsers and vocabulary in the semstreams registries.
	_ "github.com/c360studio/semsource/source/ast"

	// Register net/http/pprof handlers on http.DefaultServeMux; served only when
	// --pprof-port is set (service.MaybeStartPProf). Import does not arm it.
	_ "net/http/pprof"

	"github.com/c360studio/semengine/component"
	semconfig "github.com/c360studio/semengine/config"
	graphgateway "github.com/c360studio/semengine/gateway/graph-gateway"
	"github.com/c360studio/semengine/graph/entitytext"
	"github.com/c360studio/semengine/graph/inference"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/model"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
	graphclustering "github.com/c360studio/semengine/processor/graph-clustering"
	graphindex "github.com/c360studio/semengine/processor/graph-index"
	graphingest "github.com/c360studio/semengine/processor/graph-ingest"
	graphlexical "github.com/c360studio/semengine/processor/graph-lexical"
	graphquery "github.com/c360studio/semengine/processor/graph-query"
	"github.com/c360studio/semengine/service"
	"github.com/c360studio/semengine/storage/objectstore"
	"github.com/c360studio/semengine/types"
	"github.com/c360studio/semsource/cli"
	"github.com/c360studio/semsource/config"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/entitypub"
	semgovernance "github.com/c360studio/semsource/internal/governance"
	"github.com/c360studio/semsource/internal/sourcespawn"
	astsource "github.com/c360studio/semsource/processor/ast-source"
	audiosource "github.com/c360studio/semsource/processor/audio-source"
	cfgfilesource "github.com/c360studio/semsource/processor/cfgfile-source"
	codecontext "github.com/c360studio/semsource/processor/code-context"
	docsource "github.com/c360studio/semsource/processor/doc-source"
	gitsource "github.com/c360studio/semsource/processor/git-source"
	imagesource "github.com/c360studio/semsource/processor/image-source"
	mcpgateway "github.com/c360studio/semsource/processor/mcp-gateway"
	objectstoresource "github.com/c360studio/semsource/processor/objectstore-source"
	sourcemanifest "github.com/c360studio/semsource/processor/source-manifest"
	"github.com/c360studio/semsource/processor/supersession"
	urlsource "github.com/c360studio/semsource/processor/url-source"
	videosource "github.com/c360studio/semsource/processor/video-source"
	"github.com/c360studio/semsource/storage/filestore"
)

// runFlags holds the parsed `semsource run` command-line flags.
type runFlags struct {
	configPath          string
	logLevel            string
	natsURL             string
	natsDisconnectGrace time.Duration
	pprofPort           int
}

// parseRunFlags parses the `semsource run` flag set.
func parseRunFlags(args []string) (*runFlags, error) {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	configPath := fs.String("config", "semsource.json", "path to semsource JSON config file")
	logLevel := fs.String("log-level", "info", "log level: debug, info, warn, error")
	natsURL := fs.String("nats-url", "", "NATS server URL (overrides NATS_URL env and config)")
	natsDisconnectGrace := fs.Duration("nats-disconnect-grace", resolveNATSDisconnectGrace(),
		"shut down if NATS is disconnected continuously beyond this duration; 0 disables the watchdog")
	pprofPort := fs.Int("pprof-port", 0,
		"if >0, serve net/http/pprof (/debug/pprof) on this port for profiling")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	return &runFlags{
		configPath:          *configPath,
		logLevel:            *logLevel,
		natsURL:             *natsURL,
		natsDisconnectGrace: *natsDisconnectGrace,
		pprofPort:           *pprofPort,
	}, nil
}

// runCmd is the semstreams-native entry point for semsource.
//
// Wire-up sequence:
//  1. Parse flags, load semsource config
//  2. Connect to NATS, ensure streams exist
//  3. Build semstreams config.Config (platform identity + component map)
//  4. Create component registry, register all factories
//  5. Create ServiceManager, configure, start
//  6. Block on SIGINT/SIGTERM, then shut down cleanly
func runCmd(args []string) (runErr error) {
	flags, err := parseRunFlags(args)
	if err != nil {
		return err
	}

	logger := buildLogger(flags.logLevel)
	slog.SetDefault(logger)

	// Arm pprof early (before NATS) so a slow/wedged boot stays profilable. No-op
	// unless --pprof-port > 0. Handlers come from the blank net/http/pprof import.
	service.MaybeStartPProf(flags.pprofPort > 0, flags.pprofPort, logger)

	ctx := context.Background()

	semsourceCfg, expandResult, err := loadAndExpandConfig(ctx, flags.configPath)
	if err != nil {
		return err
	}

	info, _ := debug.ReadBuildInfo()
	version, commit := buildIdentity(info)
	logger.Info("semsource starting",
		"version", version,
		"commit", commit,
		"namespace", semsourceCfg.Namespace,
		"sources", len(semsourceCfg.Sources),
		"branch_watchers", len(expandResult.Watchers),
	)

	signalCtx, signalCancel := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer signalCancel()

	// Hand the natsclient an "exit if the broker stays gone" policy: when
	// the connection has been continuously down for the configured grace,
	// trigger graceful shutdown so the supervisor can restart us with a
	// fresh state instead of letting downstream components hot-loop.
	onConnectionLost := func(err error) {
		logger.Error("NATS broker unreachable beyond grace period — initiating shutdown",
			"grace", flags.natsDisconnectGrace,
			"error", err,
		)
		signalCancel()
	}
	nc, ssCfg, err := setupNATS(ctx, flags.natsURL, semsourceCfg, logger,
		flags.natsDisconnectGrace, onConnectionLost)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		runErr = errors.Join(runErr, nc.Close(closeCtx))
	}()

	// Fail-fast projection-intent validation; the contract itself is consumed
	// where mutations are sent (supersession's typed client), not here.
	if _, err := semgovernance.BootstrapStandalone(logger); err != nil {
		return err
	}

	configMgr, err := startConfigManager(ctx, ssCfg, nc, logger)
	if err != nil {
		return err
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		runErr = errors.Join(runErr, configMgr.Stop(stopCtx))
	}()

	watches, err := settleSources(ctx, semsourceCfg, expandResult, ssCfg.Components, configMgr, logger)
	if err != nil {
		return err
	}

	registry, err := prepareComponentRegistry(ctx, semsourceCfg, configMgr, nc, watches...)
	if err != nil {
		return err
	}

	payloadReg, err := buildPayloadRegistry()
	if err != nil {
		return err
	}

	manager, err := createServiceManager(nc, registry, payloadReg, configMgr, logger)
	if err != nil {
		return err
	}

	return serveUntilSignal(signalCtx, manager, logger)
}

const (
	// stopBudget bounds StopAll, which stops components one after another.
	stopBudget = 30 * time.Second
	// stopFlushCutoff is when every entity publisher's stop flush ends,
	// measured from the start of the stop; the rest of stopBudget is left to
	// the components stopped after the publishers.
	stopFlushCutoff = 20 * time.Second
)

// serveUntilSignal starts all services, then blocks until signalCtx is
// cancelled (shutdown signal or broker-loss watchdog) and drains the manager.
// Discovery happened at boot (admitDiscovered); nothing is admitted here. The
// caller's deferred cleanups (config manager + NATS) run after this returns.
func serveUntilSignal(signalCtx context.Context, manager *service.Manager, logger *slog.Logger) error {
	if err := manager.StartAll(signalCtx); err != nil {
		return fmt.Errorf("start services: %w", err)
	}

	logger.Info("semsource running — waiting for shutdown signal")
	<-signalCtx.Done()
	logger.Info("shutdown signal received")

	// The signal is cancelled; the runtime stays live while shutdown uses bounded
	// authority (semengine ADR-113 caller-owned lifecycle contract). Background is
	// allowed only here, at the process composition root.
	stopCtx, cancelStop := context.WithTimeout(context.Background(), stopBudget)
	defer cancelStop()
	// Every publisher's flush ends at this one instant, so the bound cannot
	// compound across components stopped in sequence (#481).
	stopCtx = entitypub.WithFlushCutoff(stopCtx, time.Now().Add(stopFlushCutoff))
	if err := manager.StopAll(stopCtx); err != nil {
		logger.Error("error stopping services", "error", err)
		return fmt.Errorf("stop services: %w", err)
	}

	logger.Info("semsource stopped")
	return nil
}

// setupNATS connects to NATS and ensures JetStream streams exist. The
// connection-loss watchdog (grace + callback) is wired into the natsclient
// so the caller is signalled once the broker has been continuously absent
// for the configured grace.
func setupNATS(
	ctx context.Context,
	natsFlag string,
	cfg *config.Config,
	logger *slog.Logger,
	connectionLossGrace time.Duration,
	onConnectionLost func(error),
) (*natsclient.Client, *semconfig.Config, error) {
	natsAddr := resolveNATSURL(natsFlag, cfg)
	nc, err := connectNATS(ctx, natsAddr, logger, connectionLossGrace, onConnectionLost)
	if err != nil {
		return nil, nil, err
	}

	if err := checkLegacyLifecycle(ctx, nc); err != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return nil, nil, errors.Join(err, nc.Close(closeCtx))
	}

	if err := checkLegacySemStreamsConfig(ctx, nc, cfg.Namespace, cfg.PlatformStem()); err != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return nil, nil, errors.Join(err, nc.Close(closeCtx))
	}

	ssCfg, err := buildSemstreamsConfig(cfg, cfg.Namespace)
	if err != nil {
		nc.Close(context.Background())
		return nil, nil, fmt.Errorf("build semstreams config: %w", err)
	}

	streamsManager := semconfig.NewStreamsManager(nc, logger)
	if err := streamsManager.EnsureStreams(ctx, ssCfg); err != nil {
		nc.Close(context.Background())
		return nil, nil, fmt.Errorf("ensure JetStream streams: %w", err)
	}
	logger.Info("JetStream streams ready")

	return nc, ssCfg, nil
}

// settleSources makes the configuration in effect hold the sources this boot
// runs, after retained arbitration and before the service manager snapshots
// it: discovered branches and submodules enter, sources admitted over HTTP or
// MCP that source_roots no longer admits are left out, and the remaining set
// is refused when two of its sources collide.
func settleSources(ctx context.Context, cfg *config.Config, expand *config.ExpandResult, file semconfig.ComponentConfigs, configMgr *semconfig.Manager, logger *slog.Logger) ([]sourcemanifest.DiscoveryWatch, error) {
	watches, err := admitDiscovered(ctx, cfg, expand, file, configMgr, logger)
	if err != nil {
		return nil, err
	}
	// After discovery, whose manifest write must still hold every retained
	// entry: what this leaves out is left out in memory only (#506).
	opts := sourcespawn.Options{Org: cfg.Namespace, WorkspaceDir: cfg.WorkspaceDir, MediaStoreDir: cfg.MediaStoreDir}
	if err := sourcemanifest.RecheckAdmitted(ctx, configMgr.GetConfig(), slices.Concat(expand.Declared, cfg.Sources), cfg.SourceRoots, opts, logger); err != nil {
		return nil, err
	}
	// Over the full set the service manager is about to spawn, before any
	// component starts (#349).
	if err := checkBootCollisions(ctx, configMgr.GetConfig().Get().Components); err != nil {
		logger.Error("source set refused", "error", err)
		return nil, err
	}
	return watches, nil
}

// loadAndExpandConfig loads the semsource config and expands "repo" meta-sources
// into their component sources (git, ast, docs, config).
func loadAndExpandConfig(ctx context.Context, path string) (*config.Config, *config.ExpandResult, error) {
	cfg, err := config.LoadConfig(path)
	if err != nil {
		return nil, nil, fmt.Errorf("load config %q: %w", path, err)
	}
	opts := sourcespawn.Options{Org: cfg.Namespace, WorkspaceDir: cfg.WorkspaceDir, MediaStoreDir: cfg.MediaStoreDir}
	// Before expansion, which can list a remote, fetch branches and update
	// worktrees: two git sources of one remote repository on different
	// branches are refused from their declarations alone (#911).
	if err := sourcespawn.CheckDeclaredBranches(cfg.Sources, opts); err != nil {
		return nil, nil, fmt.Errorf("config %q: %w", path, err)
	}
	result, err := config.ExpandRepoSources(ctx, cfg.Sources, cfg.WorkspaceDir)
	if err != nil {
		return nil, nil, fmt.Errorf("expand repo sources: %w", err)
	}
	cfg.Sources = result.Sources
	// Before NATS: two file sources that build one instance over different
	// roots collapse into one component in sourceComponents, so the boot check
	// over the component snapshot cannot see them (#349).
	if err := sourcespawn.CheckSourceCollisions(ctx, cfg.Sources, opts); err != nil {
		return nil, nil, fmt.Errorf("config %q: %w", path, err)
	}
	return cfg, result, nil
}

// componentWiring carries the run-time inputs semsource's own factories close
// over.
type componentWiring struct {
	Ingest       *sourcemanifest.IngestHandlerConfig
	ScopeSystems map[string][]string
	// ConfiguredVersions maps each ast-source project to its declared
	// versions, named on a version-diff miss.
	ConfiguredVersions map[string][]string
	// ModelRegistry is the boot-selected registry graph-embedding's tier 1
	// embedder resolves its endpoint from.
	ModelRegistry *model.Registry
	// APIToken, when set, holds every WebSocket output from starting (#504).
	APIToken string
}

// registerComponentFactories registers exactly the semstreams factories that
// buildSemstreamsConfig composes, then semsource's own (semengine#3: explicit
// per-package registration at the composition root, no aggregator). A config
// naming any other factory fails boot in requireRegisteredFactories.
func registerComponentFactories(registry *component.Registry, wiring ...componentWiring) error {
	var models *model.Registry
	var apiToken string
	if len(wiring) > 0 {
		models = wiring[0].ModelRegistry
		apiToken = wiring[0].APIToken
	}
	for name, register := range map[string]func(*component.Registry) error{
		"graph-embedding":  func(r *component.Registry) error { return registerGraphEmbedding(r, models) },
		"graph-ingest":     graphingest.Register,
		"graph-index":      graphindex.Register,
		"graph-lexical":    graphlexical.Register,
		"graph-query":      graphquery.Register,
		"graph-gateway":    graphgateway.Register,
		"graph-clustering": graphclustering.Register,
		"objectstore":      objectstore.Register,
		"websocket":        func(r *component.Registry) error { return registerWebSocketFactory(r, apiToken) },
	} {
		if err := register(registry); err != nil {
			return fmt.Errorf("register %s factory: %w", name, err)
		}
	}
	if err := registerSemsourceFactories(registry, wiring...); err != nil {
		return err
	}
	slog.Info("component factories registered", "count", len(registry.ListFactories()))
	return nil
}

// buildPayloadRegistry constructs the payload registry with the semstreams
// payloads the composed components carry (core message types, objectstore's
// stored message, graph-ingest's hierarchy container — which graph-ingest
// requires at construction), then layers semsource's own payload types on top.
// The result is plumbed through service.Dependencies.PayloadRegistry so every
// component receives the same registry via component.Dependencies.
func buildPayloadRegistry() (*payloadregistry.Registry, error) {
	reg := payloadregistry.New()
	if err := message.RegisterPayloads(reg); err != nil {
		return nil, fmt.Errorf("register message payloads: %w", err)
	}
	if err := objectstore.RegisterPayloads(reg); err != nil {
		return nil, fmt.Errorf("register objectstore payloads: %w", err)
	}
	if err := inference.RegisterPayloads(reg); err != nil {
		return nil, fmt.Errorf("register inference payloads: %w", err)
	}
	if err := graph.RegisterPayloads(reg); err != nil {
		return nil, fmt.Errorf("register graph payloads: %w", err)
	}
	if err := sourcemanifest.RegisterPayloads(reg); err != nil {
		return nil, fmt.Errorf("register source-manifest payloads: %w", err)
	}
	return reg, nil
}

// registerSemsourceFactories registers all semsource-specific component factories.
func registerSemsourceFactories(registry *component.Registry, wiring ...componentWiring) error {
	var ingest []sourcemanifest.IngestHandlerConfig
	var scopes, versions map[string][]string
	var sourceRoots []string
	if len(wiring) > 0 {
		scopes = wiring[0].ScopeSystems
		versions = wiring[0].ConfiguredVersions
		if wiring[0].Ingest != nil {
			ingest = append(ingest, *wiring[0].Ingest)
			sourceRoots = wiring[0].Ingest.AllowedRoots
		}
	}
	for name, fn := range map[string]func() error{
		"ast-source":     func() error { return astsource.Register(registry) },
		"git-source":     func() error { return gitsource.Register(registry) },
		"doc-source":     func() error { return docsource.Register(registry) },
		"cfgfile-source": func() error { return cfgfilesource.Register(registry) },
		"url-source":     func() error { return urlsource.Register(registry) },
		// No entry in buildPayloadRegistry: object-store artifacts become
		// ordinary document entities through the doc pipeline, so this source
		// introduces no payload type of its own.
		"objectstore-source": func() error { return objectstoresource.Register(registry) },
		"image-source":       func() error { return imagesource.Register(registry) },
		"video-source":       func() error { return videosource.Register(registry) },
		"audio-source":       func() error { return audiosource.Register(registry) },
		"filestore":          func() error { return filestore.Register(registry) },
		"source-manifest":    func() error { return sourcemanifest.Register(registry, ingest...) },
		"code-context":       func() error { return codecontext.Register(registry, scopes) },
		"mcp-gateway":        func() error { return mcpgateway.Register(registry, sourceRoots) },
		"supersession":       func() error { return supersession.Register(registry, versions) },
	} {
		if err := fn(); err != nil {
			return fmt.Errorf("register %s component: %w", name, err)
		}
	}
	return nil
}

// createServiceManager builds the ServiceManager with all configured services.
func createServiceManager(
	nc *natsclient.Client,
	registry *component.Registry,
	payloadReg *payloadregistry.Registry,
	configMgr *semconfig.Manager,
	logger *slog.Logger,
) (*service.Manager, error) {
	metricsRegistry := metric.NewMetricsRegistry()
	effective := configMgr.GetConfig().Get()
	platform := types.PlatformMeta{Org: effective.Platform.Org, Platform: effective.Platform.ID}

	serviceRegistry := service.NewServiceRegistry()
	if err := service.RegisterAll(serviceRegistry); err != nil {
		return nil, fmt.Errorf("register services: %w", err)
	}

	manager := service.NewServiceManager(serviceRegistry)
	manager.UseHTTPMiddleware(apiTokenGuard(os.Getenv(apiTokenEnv)))
	deps := &service.Dependencies{
		NATSClient:        nc,
		MetricsRegistry:   metricsRegistry,
		Logger:            logger,
		Platform:          platform,
		Manager:           configMgr,
		ComponentRegistry: registry,
		PayloadRegistry:   payloadReg,
	}

	// ConfigureFromServices constructs every enabled configured service
	// itself on beta.160 — the composition has ONE writer. A second
	// CreateService pass here would be a duplicate composition writer and
	// fails with DuplicateServiceError.
	if err := manager.ConfigureFromServices(effective.Services, deps); err != nil {
		return nil, fmt.Errorf("configure service manager: %w", err)
	}

	return manager, nil
}

// defaultNATSDisconnectGrace is the default window we tolerate a NATS broker
// outage before initiating a graceful shutdown. Long enough to ride through
// a typical broker restart or short network blip; short enough that the
// process supervisor can take over before logs and CPU spend get out of hand.
const defaultNATSDisconnectGrace = 2 * time.Minute

// resolveNATSDisconnectGrace returns the watchdog grace, falling back to the
// SEMSOURCE_NATS_DISCONNECT_GRACE env var, then defaultNATSDisconnectGrace.
// A zero or negative value disables the watchdog.
func resolveNATSDisconnectGrace() time.Duration {
	if v := os.Getenv("SEMSOURCE_NATS_DISCONNECT_GRACE"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return defaultNATSDisconnectGrace
}

// resolveNATSURL picks the NATS URL in priority order:
//  1. Explicit --nats-url flag
//  2. NATS_URL environment variable
//  3. EntityStore config (if present, reuse its URL)
//  4. Default localhost
func resolveNATSURL(flagValue string, cfg *config.Config) string {
	if flagValue != "" {
		return flagValue
	}
	if v := os.Getenv("NATS_URL"); v != "" {
		return v
	}
	if cfg.EntityStore != nil && cfg.EntityStore.NATSUrl != "" {
		return cfg.EntityStore.NATSUrl
	}
	return "nats://localhost:4222"
}

// connectNATS creates a natsclient.Client and establishes the connection.
// When connectionLossGrace is positive and onConnectionLost is non-nil, the
// natsclient fires the callback once the broker has been continuously
// unreachable for at least the grace duration.
func connectNATS(
	ctx context.Context,
	url string,
	logger *slog.Logger,
	connectionLossGrace time.Duration,
	onConnectionLost func(error),
) (*natsclient.Client, error) {
	logger.Info("connecting to NATS", "url", url)

	opts := []natsclient.ClientOption{
		natsclient.WithName("semsource"),
		natsclient.WithMaxReconnects(-1),
		natsclient.WithReconnectWait(2 * time.Second),
	}
	if connectionLossGrace > 0 && onConnectionLost != nil {
		opts = append(opts,
			natsclient.WithConnectionLossTimeout(connectionLossGrace),
			natsclient.WithConnectionLostCallback(onConnectionLost),
		)
	}

	nc, err := natsclient.NewClient(url, opts...)
	if err != nil {
		return nil, fmt.Errorf("create NATS client: %w", err)
	}

	if err := nc.Connect(ctx); err != nil {
		nc.Close(context.Background())
		return nil, wrapNATSConnError(err, url)
	}

	connCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := nc.WaitForConnection(connCtx); err != nil {
		nc.Close(context.Background())
		return nil, wrapNATSConnError(err, url)
	}

	logger.Info("connected to NATS", "url", url)
	return nc, nil
}

// wrapNATSConnError adds actionable guidance for common NATS connection failures.
func wrapNATSConnError(err error, url string) error {
	msg := err.Error()
	if strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "no servers available") ||
		strings.Contains(msg, "timeout") {
		return fmt.Errorf("NATS connection failed at %s: %w\n\n"+
			"SemSource needs a NATS server (JetStream + KV). Start one with:\n"+
			"  "+cli.NATSRunCommand+"\n"+
			"or, from the semsource repo:\n"+
			"  docker compose up -d nats\n"+
			"Then re-run, or set --nats-url / NATS_URL to an existing server.", url, err)
	}
	return fmt.Errorf("NATS connection failed: %w", err)
}

// compositionGeneration is the major position of the composition version. A
// retained store keeps its configuration until the file's version is newer,
// so a release that changes what buildSemstreamsConfig generates must bump
// this, or deployments keep running the previous wiring; the fingerprint test
// fails until it does. 2 was the beta.160 foundation cutover (typed ports,
// defaults-deferral, no ownership), 3 the SETUP 03A lifecycle baseline, 4 the
// alpha.5 move from graph-embedding to graph-lexical, 5 the removal of
// git_token from git-source configurations, which rewrites retained keys
// without the token (#272), 6 the opt-in tier 1 composition
// (graph.semantic_search, #234); tier 0 generates the same wiring as 5. 7 is
// a repo source's poll_interval reaching its git children (#540): the
// fingerprint fixture holds no repo source, so 7 records 6's fingerprints. 8 is
// the semengine alpha.18 pin: graph-ingest declares the buckets it writes itself
// and refuses the ports.outputs a generation 7 store retains (#772). 9 is
// source-manifest without the ports of its former GRAPH broadcasts (#468). 10 is
// mcp-gateway without allowed_roots, which it now takes from the file at every
// boot (#505). 11 generates the same wiring as 10: it clears retained sources
// added before their admitting route was recorded, which no boot could check
// against source_roots (#506).
const compositionGeneration = 11

// buildSemstreamsConfig constructs a semstreams config.Config from the semsource
// config: source components, the manifest, the full graph subsystem, the
// WebSocket output, and the fusion gateways.
func buildSemstreamsConfig(cfg *config.Config, org string) (*semconfig.Config, error) {
	components, err := sourceComponents(cfg, org)
	if err != nil {
		return nil, err
	}

	manifestCfg, err := manifestComponentConfig(cfg, org, len(components))
	if err != nil {
		return nil, err
	}
	components["source-manifest"] = manifestCfg

	// Graph subsystem + WebSocket output + the fusion gateways. The gateways
	// query graph.query.* / graph.index.query.*, which the graph subsystem here
	// serves; semsource owns the full set as a standalone external service.
	graphComponents, err := graphSubsystemComponents(cfg)
	if err != nil {
		return nil, err
	}
	for k, v := range graphComponents {
		components[k] = v
	}

	wsCfg, err := websocketComponentConfig(cfg)
	if err != nil {
		return nil, err
	}
	components["websocket-output"] = wsCfg

	// code-context / doc-context fusion gateways (ADR-0004). Two instances of
	// one factory; the map key is the instance name (→ HTTP prefix), the
	// Config.Lens selects the lens, and the NATS subject root differs by lens.
	for instance, lens := range map[string]string{"code-context": "code", "doc-context": "docs"} {
		gwCfg, err := codeContextComponentConfig(cfg, lens)
		if err != nil {
			return nil, err
		}
		components[instance] = gwCfg
	}

	// MCP gateway (ADR-0007 §1): source-registration tools over Streamable HTTP.
	mcpCfg, err := mcpGatewayComponentConfig(cfg)
	if err != nil {
		return nil, err
	}
	components["mcp-gateway"] = mcpCfg

	// supersession (ADR-0008): serves the version-diff query (graph.query.versionDiff,
	// behind the code_changes MCP tool) and the correspondence/lineage pass. It must
	// be in the default set — otherwise the query is unserved and code_changes times
	// out. The lineage/demotion pass itself runs only on a graph.supersession.run
	// request (#756), so spawning it adds no periodic background load.
	supersessionCfg, err := supersessionComponentConfig()
	if err != nil {
		return nil, err
	}
	components["supersession"] = supersessionCfg

	svcs, err := serviceConfigs(cfg)
	if err != nil {
		return nil, err
	}

	ssCfg := &semconfig.Config{
		// KV sync control: an equal-or-older version never replaces the
		// configuration a retained store already holds. The binary and the
		// operator each own one position, so either can make the file newest:
		// the generation for the generated wiring, config_revision for edits.
		Version: fmt.Sprintf("%d.%d.0", compositionGeneration, cfg.ConfigRevision),
		Platform: semconfig.PlatformConfig{
			Org:         org,
			ID:          cfg.PlatformStem(),
			Environment: "dev",
		},
		NATS: semconfig.NATSConfig{
			JetStream: semconfig.JetStreamConfig{Enabled: true},
		},
		Services:   svcs,
		Components: components,
		// Retained with the composition. Nothing at tier 0 resolves from it;
		// at tier 1 graph-embedding's embedder resolves the embedding endpoint
		// from the retained copy (prepareComponentRegistry).
		ModelRegistry: cfg.ModelRegistry,
	}

	// Declare the full GRAPH stream for the configured posture.
	ssCfg.Streams = graphStreamConfig(cfg)

	return ssCfg, nil
}

// sourceComponents translates semsource config sources into semstreams component configs.
func sourceComponents(cfg *config.Config, org string) (semconfig.ComponentConfigs, error) {
	components := make(semconfig.ComponentConfigs)
	opts := sourcespawn.Options{
		Org:           org,
		WorkspaceDir:  cfg.WorkspaceDir,
		MediaStoreDir: cfg.MediaStoreDir,
	}

	for i, src := range cfg.Sources {
		built, err := sourcespawn.Build(src, opts)
		if err != nil {
			if sourcespawn.CodeOf(err) == sourcespawn.CodeUnsupportedType {
				slog.Warn("source type not yet migrated to component — skipped",
					"index", i, "type", src.Type, "path", src.Path)
				continue
			}
			return nil, fmt.Errorf("source[%d] (%s): %w", i, src.Type, err)
		}
		for name, compCfg := range built {
			components[name] = compCfg
		}
	}

	return components, nil
}

// codeContextComponentConfig builds a code-context fusion-gateway component
// config for the given lens ("code" or "docs").
func codeContextComponentConfig(cfg *config.Config, lens string) (types.ComponentConfig, error) {
	cfgMap := map[string]any{"lens": lens}
	if !cfg.Graph.LexicalSearchEnabled() {
		cfgMap["semantic_enabled"] = false
	}
	raw, err := json.Marshal(cfgMap)
	if err != nil {
		return types.ComponentConfig{}, fmt.Errorf("marshal code-context config: %w", err)
	}
	return types.ComponentConfig{
		Name:    "code-context",
		Type:    types.ComponentTypeProcessor,
		Enabled: true,
		Config:  raw,
	}, nil
}

// supersessionComponentConfig builds the supersession component config with its
// defaults (on-demand trigger, no periodic pass). The empty JSON object unmarshals
// onto DefaultConfig, so the component serves graph.query.versionDiff and the
// graph.supersession.run trigger. The lineage pass runs only on that request:
// semsource.json has no field that reaches the component's interval (#756).
func supersessionComponentConfig() (types.ComponentConfig, error) {
	raw, err := json.Marshal(map[string]any{})
	if err != nil {
		return types.ComponentConfig{}, fmt.Errorf("marshal supersession config: %w", err)
	}
	return types.ComponentConfig{
		Name:    "supersession",
		Type:    types.ComponentTypeProcessor,
		Enabled: true,
		Config:  raw,
	}, nil
}

// mcpGatewayComponentConfig builds the mcp-gateway component config. The bearer
// token is NOT set here — the component reads SEMSOURCE_API_TOKEN from the
// environment so the secret never lands in the config KV. source_roots is not
// set here either: the factory receives it from the file at every boot
// (registerSemsourceFactories), so both add routes enforce one list (#505).
func mcpGatewayComponentConfig(cfg *config.Config) (types.ComponentConfig, error) {
	cfgMap := map[string]any{
		"namespace":     cfg.Namespace,
		"mcp_path":      "/mcp",
		"instance_name": "mcp-gateway",
	}
	if !cfg.Graph.LexicalSearchEnabled() {
		cfgMap["semantic_enabled"] = false
	}
	if cfg.Graph.SemanticSearchEnabled() {
		cfgMap["embedding_enabled"] = true
	}
	raw, err := json.Marshal(cfgMap)
	if err != nil {
		return types.ComponentConfig{}, fmt.Errorf("marshal mcp-gateway config: %w", err)
	}
	return types.ComponentConfig{
		Name:    "mcp-gateway",
		Type:    types.ComponentTypeProcessor,
		Enabled: true,
		Config:  raw,
	}, nil
}

// manifestComponentConfig builds the source-manifest component config.
func manifestComponentConfig(cfg *config.Config, org string, sourceCount int) (types.ComponentConfig, error) {
	manifestSources := make([]sourcemanifest.ManifestSource, 0, len(cfg.Sources))
	for _, src := range cfg.Sources {
		manifestSources = append(manifestSources, sourcemanifest.ManifestSourceFromEntry(src))
	}
	cfgMap := map[string]any{
		"namespace":             org,
		"sources":               manifestSources,
		"expected_source_count": sourceCount,
	}
	if !cfg.Graph.LexicalSearchEnabled() {
		cfgMap["semantic_enabled"] = false
	}
	// At tier 1 the semantic index is ready only once graph-embedding is too.
	if cfg.Graph.SemanticSearchEnabled() {
		cfgMap["embedding_enabled"] = true
	}
	raw, err := json.Marshal(cfgMap)
	if err != nil {
		return types.ComponentConfig{}, fmt.Errorf("marshal source-manifest config: %w", err)
	}
	return types.ComponentConfig{
		Name:    "source-manifest",
		Type:    types.ComponentTypeProcessor,
		Enabled: true,
		Config:  raw,
	}, nil
}

// graphTextSuffixes is the predicate-suffix list graph-lexical,
// graph-embedding, and graph-clustering read an entity's text from. A non-empty list replaces
// SemEngine's defaults, so it restates them and adds the code doc predicates
// (code.doc.signature, code.doc.comment): without them a code entity's text is
// its name alone. Clustering keywords use the same list so they and word
// search select the same values.
func graphTextSuffixes() []string {
	return append(entitytext.DefaultSuffixes(), ".signature", ".comment")
}

// graphSubsystemComponents returns the built-in semengine graph components:
// ingest, index, query, and gateway, plus graph-lexical unless
// graph.lexical_search is false, graph-embedding when graph.semantic_search is
// on, and graph-clustering when enabled.
func graphSubsystemComponents(cfg *config.Config) (semconfig.ComponentConfigs, error) {
	// Resolve graph config with defaults.
	coalesceMs := 200
	indexWorkers := 0 // 0 → semengine graph-index default (1)
	enableClustering := false

	if g := cfg.Graph; g != nil {
		if g.CoalesceMs > 0 {
			coalesceMs = g.CoalesceMs
		}
		if g.IndexWorkers > 0 {
			indexWorkers = g.IndexWorkers
		}
		enableClustering = g.EnableClustering
	}

	// At tier 0 embedding_enabled is left out: it reads false, so graph-query
	// refuses semantic and similar as not_enabled and searchGraph and
	// mergedSearch answer the word list alone. At tier 1 it merges the two.
	graphQueryConfig := map[string]any{
		"ports": graphquery.DefaultConfig().Ports,
	}
	semantic := cfg.Graph.SemanticSearchEnabled()
	if semantic {
		graphQueryConfig["embedding_enabled"] = true
	}

	graphIngestPorts := graphingest.DefaultConfig().Ports
	for i := range graphIngestPorts.Inputs {
		if graphIngestPorts.Inputs[i].Name == "entity_stream" {
			graphIngestPorts.Inputs[i].Config = component.JetStreamPort{
				StreamName:    "GRAPH",
				Subjects:      []string{"graph.ingest.entity"},
				DeliverPolicy: "all",
			}
		}
	}

	configs := map[string]struct {
		name      string
		compType  types.ComponentType
		configMap map[string]any
	}{
		"graph-ingest": {
			name:     "graph-ingest",
			compType: types.ComponentTypeProcessor,
			configMap: map[string]any{
				// Our entity_stream differs from graph-ingest's DefaultConfig
				// (entities arrive on the GRAPH stream's graph.ingest.entity
				// subject, not the default ENTITY stream). Starting from
				// graphingest.DefaultConfig().Ports preserves the canonical
				// mutations port definition without hand-copying.
				"ports": graphIngestPorts,
			},
		},
		"graph-index": {
			name:     "graph-index",
			compType: types.ComponentTypeProcessor,
			configMap: map[string]any{
				"coalesce_ms": coalesceMs,
				// workers=0 → graph-index applies its own default (1); raise via
				// graph.index_workers to parallelize bulk index builds.
				"workers": indexWorkers,
				// Ports come from graph-index's DefaultConfig; it declares
				// the entity watch and every index write itself.
			},
		},
		"graph-query": {
			name:     "graph-query",
			compType: types.ComponentTypeProcessor,
			// The ComponentManager path applies no defaults: the single
			// graph.query.* family request port is restated exactly as
			// graph-query's DefaultConfig declares it.
			configMap: graphQueryConfig,
		},
		"graph-gateway": {
			name:     "graph-gateway",
			compType: types.ComponentTypeGateway,
			configMap: map[string]any{
				// SemEngine graph-gateway serves HTTP on the shared ServiceManager
				// mux and requests only the required graph_queries output port.
				"ports": graphgateway.DefaultConfig().Ports,
			},
		},
		// objectstore backs location-independent verbatim content (code/text
		// bodies) addressed via message.StorageReference and dereferenced over
		// storage.objectstore.api (ADR-0006 / semstreams#376). Default ports
		// apply (write/api/events/stored); the producer + Lens.Hydrate→StorageRef
		// wiring lands once the upstream body/key convention is settled. Large
		// binaries (media) deliberately stay on the local filestore, not here.
		"objectstore": {
			name:     "objectstore",
			compType: types.ComponentTypeStorage,
			configMap: map[string]any{
				"bucket_name": "CONTENT",
			},
		},
	}

	if cfg.Graph.LexicalSearchEnabled() {
		configs["graph-lexical"] = struct {
			name      string
			compType  types.ComponentType
			configMap map[string]any
		}{
			name:     "graph-lexical",
			compType: types.ComponentTypeProcessor,
			// Ports come from graph-lexical's DefaultConfig (the
			// ENTITY_STATES watch); it reads offloaded bodies from the
			// shared object store itself.
			configMap: map[string]any{"text_suffixes": graphTextSuffixes()},
		}
	}

	// graph-embedding (tier 1, graph.semantic_search): vectors for the same
	// entity text the word index reads, so both lists rank the same values.
	// Ports come from its DefaultConfig (the ENTITY_STATES watch).
	if semantic {
		configs["graph-embedding"] = struct {
			name      string
			compType  types.ComponentType
			configMap map[string]any
		}{
			name:      "graph-embedding",
			compType:  types.ComponentTypeProcessor,
			configMap: map[string]any{"text_suffixes": graphTextSuffixes()},
		}
	}

	// graph-clustering (opt-in via graph.enable_clustering): entity-ID prefix
	// community grouping over ENTITY_STATES → COMMUNITY_INDEX (ADR-099).
	if enableClustering {
		clusteringConfig := map[string]any{
			"detection_interval": "30s",
			"text_suffixes":      graphTextSuffixes(),
			// Ports come from graph-clustering's DefaultConfig (entity watch).
		}
		configs["graph-clustering"] = struct {
			name      string
			compType  types.ComponentType
			configMap map[string]any
		}{
			name:      "graph-clustering",
			compType:  types.ComponentTypeProcessor,
			configMap: clusteringConfig,
		}
	}

	result := make(semconfig.ComponentConfigs, len(configs))
	for key, c := range configs {
		raw, err := json.Marshal(c.configMap)
		if err != nil {
			return nil, fmt.Errorf("marshal %s config: %w", key, err)
		}
		result[key] = types.ComponentConfig{
			Name:    c.name,
			Type:    c.compType,
			Enabled: true,
			Config:  raw,
		}
	}
	return result, nil
}

// graphStreamConfig builds the GRAPH stream for the configured posture (#395).
// Only storage and the byte bound vary; everything else is fixed.
func graphStreamConfig(cfg *config.Config) semconfig.StreamConfigs {
	// durable, the default, is file storage: a fact NATS accepted but
	// graph-ingest has not yet applied survives a NATS restart. entitypub
	// counts a fact published at the PubAck, so under memory storage a
	// restart would lose it with nothing reporting the loss. ephemeral is
	// the operator's explicit choice of memory storage.
	storage := "file"
	if cfg.GraphStream.Posture == config.GraphStreamEphemeral {
		storage = "memory"
	}
	maxBytes := int64(256 * 1024 * 1024)
	if cfg.GraphStream.MaxBytes != nil {
		maxBytes = *cfg.GraphStream.MaxBytes
	}
	sc := semconfig.StreamConfig{
		Subjects: []string{
			"graph.ingest.entity",
		},
		Storage:  storage,
		MaxBytes: maxBytes,
		MaxAge:   "1h",
		Replicas: 1,
		// workqueue, fixed: graph-ingest acknowledges an entity only after its
		// ENTITY_STATES write and redelivery stamp, and the acknowledgement
		// removes the message, so MaxBytes bounds the unconsumed backlog
		// rather than everything published within MaxAge (#160: a restart
		// within the hour republished into a full stream). Unlike interest
		// retention, workqueue keeps a message published before graph-ingest's
		// consumer binds. The cost is that no other consumer may read this
		// subject: the server refuses it at bind. No config field exists.
		Retention: "workqueue",
		// semengine requires an ordinary stream to declare its
		// discard policy — it was hardcoded to "old" before, so the policy was
		// never anyone's choice.
		//
		// "new" here, deliberately. GRAPH is the ingest TRANSPORT for
		// graph.ingest.entity (graph state itself lives in the ENTITY_STATES KV, so
		// ADR-0008's retention-first rule is not in play). At the ceiling,
		// "old" would silently evict published source facts before graph-ingest
		// consumed them — producer-side surfaces all report healthy while the
		// graph quietly loses entities, which is precisely the failure class
		// the no-silent-entity-loss work exists to eliminate. "new" refuses the
		// publish instead; entitypub retries the refusal within its delivery
		// budget, then fails it and counts the loss on the source's status, so
		// the pressure is visible rather than silent. MaxAge still expires
		// messages; with consumed ones removed, an expiry is always a message
		// graph-ingest never applied, which takes it stalling for MaxAge. The one
		// exception is the first hour after an upgrade from a release that also
		// captured the manifest, status and predicate broadcasts (#468): the
		// unread ones left behind expire too.
		Discard: semconfig.StreamDiscardNew,
	}

	return semconfig.StreamConfigs{"GRAPH": sc}
}

// websocketComponentConfig builds the WebSocket output component config.
func websocketComponentConfig(cfg *config.Config) (types.ComponentConfig, error) {
	bind := cfg.WebSocketBind
	if bind == "" {
		// Mirrors config.applyDefaults for callers holding a bare Config.
		bind = "0.0.0.0:7890"
	}
	wsHost, wsPortStr, err := net.SplitHostPort(bind)
	if err != nil {
		return types.ComponentConfig{}, fmt.Errorf("parse websocket bind %q: %w", bind, err)
	}
	wsPort, err := strconv.Atoi(wsPortStr)
	if err != nil {
		return types.ComponentConfig{}, fmt.Errorf("parse websocket port %q: %w", wsPortStr, err)
	}
	wsPath := cfg.WebSocketPath
	if wsPath == "" {
		// Mirrors config.applyDefaults for callers holding a bare Config.
		wsPath = "/ws"
	}
	raw, err := json.Marshal(map[string]any{
		"path": wsPath,
		"ports": map[string]any{
			"inputs": []component.PortDefinition{
				{
					Name:        "entity_watch",
					Description: "Applied entity state from ENTITY_STATES",
					Config:      component.KVWatchPort{Bucket: "ENTITY_STATES"},
				},
			},
			"outputs": []component.PortDefinition{
				{
					Name:        "websocket_server",
					Description: "WebSocket server for downstream consumers",
					Config:      component.NetworkPort{Protocol: "http", Host: wsHost, Port: wsPort},
				},
			},
		},
	})
	if err != nil {
		return types.ComponentConfig{}, fmt.Errorf("marshal websocket config: %w", err)
	}
	return types.ComponentConfig{
		Name:    "websocket",
		Type:    types.ComponentTypeOutput,
		Enabled: true,
		Config:  raw,
	}, nil
}

// serviceConfigs builds the semstreams service configurations.
func serviceConfigs(cfg *config.Config) (types.ServiceConfigs, error) {
	smCfgJSON, err := json.Marshal(map[string]any{"http_port": cfg.HTTPPort})
	if err != nil {
		return nil, fmt.Errorf("marshal service-manager config: %w", err)
	}

	metricsPort := 9091
	metricsPath := "/metrics"
	if m := cfg.Metrics; m != nil {
		if m.Port > 0 {
			metricsPort = m.Port
		}
		if m.Path != "" {
			metricsPath = m.Path
		}
	}
	metricsCfgJSON, err := json.Marshal(map[string]any{"port": metricsPort, "path": metricsPath})
	if err != nil {
		return nil, fmt.Errorf("marshal metrics config: %w", err)
	}

	return types.ServiceConfigs{
		"service-manager": types.ServiceConfig{
			Enabled: true,
			Config:  smCfgJSON,
		},
		"component-manager": types.ServiceConfig{
			Enabled: true,
			Config:  json.RawMessage(`{}`),
		},
		"metrics": types.ServiceConfig{
			Enabled: true,
			Config:  metricsCfgJSON,
		},
		"heartbeat": types.ServiceConfig{
			Enabled: true,
			Config:  json.RawMessage(`{}`),
		},
	}, nil
}

// ingestHandlerConfig supplies product-owned source management at factory construction.
func ingestHandlerConfig(cfg *config.Config, store *semconfig.Manager) sourcemanifest.IngestHandlerConfig {
	return sourcemanifest.IngestHandlerConfig{
		Namespace: cfg.Namespace, Store: store,
		Spawn:    sourcespawn.Options{Org: cfg.Namespace, WorkspaceDir: cfg.WorkspaceDir, MediaStoreDir: cfg.MediaStoreDir},
		APIToken: os.Getenv("SEMSOURCE_API_TOKEN"), AllowedRoots: cfg.SourceRoots,
	}
}
