// Package codecontext is the fusion gateway component: it answers fused
// code_context / doc_context queries over NATS request/reply and HTTP/JSON by
// driving the deterministic fusion engine (source/fusion) against the graph
// (graph.query.* via natsgraph). It is lens-parameterized — one factory, run as
// a "code" instance and a "docs" instance — so the same component serves both
// domains. See docs/adr/0004 (fusion gateway).
package codecontext

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/c360studio/semengine/component"
	semgraph "github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/fusion"
	"github.com/c360studio/semengine/pkg/fusion/fusionnats"
	"github.com/c360studio/semengine/pkg/fusion/fusionvocab"
	"github.com/c360studio/semengine/storage"
	"github.com/c360studio/semengine/storage/objectstore"
	"github.com/c360studio/semengine/storage/storeregistry"
	"github.com/c360studio/semvocab/catalog/cco"

	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/graph/indexlookup"
	"github.com/c360studio/semsource/source/fusion/lens/code"
	"github.com/c360studio/semsource/source/fusion/lens/docs"
)

// codeScopeDomains and docScopeDomains are the entity-ID domain segments each
// lens covers; the lens packages own the lists (their handles follow them too).
var (
	codeScopeDomains = code.Domains
	docScopeDomains  = docs.Domains
)

// maxBodyBytes bounds an HTTP request body (queries are small JSON).
const maxBodyBytes = 1 << 20

// requestTimeout caps the whole fuse (many bounded graph round-trips), so a
// slow or wedged query cannot run unbounded and a caller disconnect cancels it.
const requestTimeout = 30 * time.Second

// The verbatim-body ObjectStore the producers offload to and this gateway
// dereferences (ADR-0006 §5 / semstreams#399). The instance + bucket are shared
// with the producers in graph.BodyStore{Instance,Bucket} so the addressing
// cannot silently drift between producer and resolver.

// verbs are the query verbs exposed over both NATS and HTTP. "context" is the
// primary fused query; the rest preset a default facet set.
var verbs = []string{"context", "callers", "callees", "impact", "file", "search"}

// Component implements the code-context fusion gateway. It holds a fusion engine
// over the graph and a lens kind ("code" or "docs"); a fresh lens is built per
// request (the code lens is worktree-scoped for source hydration).
type Component struct {
	platform      string
	sourceSystems []string
	name          string
	lensKind      string // "code" | "docs"
	// searchDisabled: the composition runs no search index, so the search
	// verb refuses as not_enabled (Config.SemanticEnabled).
	searchDisabled bool
	subjectRoot    string // NATS subject root, e.g. "code.v1."
	// org is the deployment's single global org (= the required top-level
	// namespace), sourced from platform identity. It forms the first segment of
	// the per-lens default retrieval scope; empty means no default scope (ask
	// #16 / ADR-071).
	org   string
	graph fusion.RetrievalClient
	// engine is written once in Start (buildEngine) BEFORE running is set, and
	// read lock-free thereafter — the running-gate ordering (running is set under
	// mu after buildEngine returns; serve only runs once running/subscribed)
	// publishes it safely. Guarded by that ordering, not by mu; keep it that way.
	engine *fusion.Engine
	// exactEngine fuses the exact-seed verbs (context/callers/callees/impact)
	// of the code lens through the exactSeedClient decorator (D4); for the docs
	// lens it aliases engine (doc titles are prose — byte-exact filtering is a
	// code-symbol policy). Same write-once publication contract as engine.
	exactEngine *fusion.Engine
	// searchEngine fuses the search verb of the code lens: the folded engine
	// plus Go literal seeds (go-literal-search D3), so no other verb, file
	// included, looks a literal up. Nil means engine serves search. Same
	// write-once publication contract as engine.
	searchEngine *fusion.Engine
	client       *natsclient.Client
	// index answers the unlinked-mentions check's byName lookups (the NATS
	// client in production); entityHead replaces its ENTITY_STATES head read
	// in tests.
	index      indexlookup.Requester
	entityHead func(context.Context) (uint64, error)
	// storeRegistry is the shared {StorageInstance → store} resolver (ADR-063),
	// injected via deps. When set, body hydration resolves offloaded bodies
	// through it (lazily, per query); nil in standalone/tests, where buildEngine
	// falls back to its own objectstore attach.
	storeRegistry *storeregistry.Registry
	// metrics is the app Prometheus registry (nil in standalone/tests). Wired into
	// each fusion engine so its body-hydration-failure counter
	// (fusion_body_hydration_failures_total, gh#616) is scraped: an offloaded body
	// that fails to hydrate returns an empty node rather than an error, which was
	// silent before beta.158 exposed this counter (the failure mode behind #600).
	metrics *metric.MetricsRegistry
	logger  *slog.Logger
	// marshalHTTPResponse is a test seam for the otherwise-infallible concrete
	// fusion.Response encoding path. Production leaves it nil and uses
	// json.Marshal.
	marshalHTTPResponse func(reply) ([]byte, error)

	mu        sync.RWMutex
	running   bool
	startTime time.Time
	subs      []*natsclient.Subscription
}

// NewComponent creates a new code-context component. It builds the fusion
// retrieval client (graph.query.* over NATS) now; the ObjectStore-backed body
// resolver and engine are built in Start, where a context exists to attach the
// store.
func NewComponent(rawConfig json.RawMessage, deps component.Dependencies) (component.Discoverable, error) {
	config := DefaultConfig()
	if err := json.Unmarshal(rawConfig, &config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	name := "code-context"
	if config.Lens == "docs" {
		name = "doc-context"
	}
	var graph fusion.RetrievalClient
	if deps.NATSClient != nil {
		g, err := fusionnats.New(deps.NATSClient, 0)
		if err != nil {
			return nil, fmt.Errorf("create fusionnats client: %w", err)
		}
		graph = retrievalClient(g, config, deps)
	}
	return &Component{
		name:           name,
		lensKind:       config.Lens,
		searchDisabled: !config.semanticEnabled(),
		subjectRoot:    config.Lens + ".v1.",
		org:            deps.Platform.Org,
		platform:       deps.Platform.Platform,
		sourceSystems:  append([]string(nil), config.SourceSystems...),
		graph:          graph,
		client:         deps.NATSClient,
		index:          requester(deps.NATSClient),
		storeRegistry:  deps.StoreRegistry,
		metrics:        deps.MetricsRegistry,
		logger:         deps.GetLogger(),
	}, nil
}

// requester is client as an indexlookup.Requester, or nil for a nil client,
// so a missing client is never a non-nil interface.
func requester(client *natsclient.Client) indexlookup.Requester {
	if client == nil {
		return nil
	}
	return client
}

// Initialize prepares the component (no-op; setup happens in Start).
func (c *Component) Initialize() error { return nil }

// Start builds the ObjectStore-backed fusion engine and subscribes the NATS
// request handlers. Body hydration derefs the lens's StorageReference handle
// through a BodyResolver over the "objectstore" store (ADR-062 increment 4);
// a store attach failure is fatal to Start — a gateway that cannot return
// bodies is misconfigured, not degraded.
func (c *Component) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return fmt.Errorf("component already running")
	}
	c.mu.Unlock()

	if err := c.buildEngine(ctx); err != nil {
		return err
	}

	if c.client != nil {
		for _, verb := range verbs {
			if err := c.subscribeVerb(ctx, verb); err != nil {
				return err
			}
		}
	}

	c.mu.Lock()
	c.running = true
	c.startTime = time.Now()
	c.mu.Unlock()
	return nil
}

// buildEngine constructs the lens-driven fusion engine over the verbatim-body
// resolver. A pre-set engine (unit tests inject one) is left as-is. A nil NATS
// client is a hard error: a gateway with no graph client cannot answer, and
// letting Start set running=true without an engine would let a request nil-deref
// Fuse — so Start fails fast rather than run half-built.
func (c *Component) buildEngine(ctx context.Context) error {
	if c.engine != nil {
		if c.exactEngine == nil {
			c.exactEngine = c.engine // test-injected engine serves every verb
		}
		return nil
	}
	if c.client == nil {
		return fmt.Errorf("code-context requires a NATS client")
	}
	resolver, err := c.bodyResolver(ctx)
	if err != nil {
		return err
	}
	logger := c.logger
	if logger == nil {
		logger = slog.Default()
	}
	return c.buildEngines(resolver, logger)
}

// buildEngines builds both engines over c.graph wrapped in the repository
// decorator (D2), so search and the exact-seed answer verbs alike filter by
// repository before the candidate limit.
func (c *Component) buildEngines(resolver *fusion.BodyResolver, logger *slog.Logger) error {
	// Attach the framework ranking signals (ADR-062 increment 5): ontology
	// specificity (BFO/CCO subclass depth on our stamped entity.ontology.class)
	// + predicate salience (vocabulary WithWeight). Without this the engine
	// ranks on resolve-order + lexical only, ignoring the ontology class we emit
	// on every entity. fusionvocab resolves both against the framework registries.
	opts := []fusion.Option{
		fusion.WithSignals(fusionvocab.New(cco.Parents)),
		fusion.WithMetrics(c.metrics),
	}
	// Both engines read relations through the link visibility filter, so a doc
	// link with a stale end is hidden from every verb (doc-code-links D5), and
	// through the source-language rule for signature and receiver edges (#718 D3).
	scoped := repositoryClient{RetrievalClient: linkVisibilityClient{signatureClient{c.graph}}, lens: c.lensKind}
	return c.setEngines(seedClients(scoped, c.lensKind, indexLiteralLookup(c.index)), resolver, logger, opts...)
}

// setEngines builds one engine per seed client; a nil search or exact client
// leaves that verb set on the folded engine.
func (c *Component) setEngines(s seeds, resolver *fusion.BodyResolver, logger *slog.Logger, opts ...fusion.Option) error {
	engine, err := fusion.NewEngine(s.folded, resolver, logger, opts...)
	if err != nil {
		return fmt.Errorf("create fusion engine: %w", err)
	}
	c.engine, c.searchEngine, c.exactEngine = engine, engine, engine
	if s.search != nil {
		if c.searchEngine, err = fusion.NewEngine(s.search, resolver, logger, opts...); err != nil {
			return fmt.Errorf("create search fusion engine: %w", err)
		}
	}
	if s.exact != nil {
		if c.exactEngine, err = fusion.NewEngine(s.exact, resolver, logger, opts...); err != nil {
			return fmt.Errorf("create exact fusion engine: %w", err)
		}
	}
	return nil
}

// seedClients wraps the graph client for the shared engine and, for the code
// lens, the exact engine; exact is nil for docs, whose engine serves every verb.
// Code answers demand byte-exact symbol seeds (D4); search keeps the folded
// recall of the shared engine — discovery is where case-insensitivity is a
// feature, not a leak. Both follow a full handle to its one entity (D5).
//
// Only code search also seeds Go symbols by the literals they hold
// (go-literal-search D3): file keeps the folded client without them, and the
// exact client never has them, so a literal is no file, context or impact seed.
func seedClients(g fusion.RetrievalClient, lensKind string, literals literalLookup) seeds {
	if lensKind == "docs" {
		return seeds{folded: handleSeedClient{g, docs.IsHandle}}
	}
	return seeds{
		folded: handleSeedClient{g, code.IsHandle},
		search: handleSeedClient{literalSeedClient{RetrievalClient: g, lookup: literals}, code.IsHandle},
		exact:  handleSeedClient{exactSeedClient{RetrievalClient: g}, code.IsHandle},
	}
}

// seeds holds the retrieval client behind each engine; search and exact are
// nil for the docs lens, whose folded engine serves every verb.
type seeds struct{ folded, search, exact fusion.RetrievalClient }

// bodyResolver builds the verbatim-body resolver for hydration. It prefers the
// shared StoreRegistry (ADR-063), resolved lazily per query, so it dereferences
// bodies offloaded to ANY registered instance (e.g. "objectstore") without this
// gateway opening its own store connection. When no registry is wired
// (standalone/tests), it falls back to attaching its own objectstore over the
// shared CONTENT bucket. Either way a missing store is fatal to Start — a gateway
// that cannot return bodies is misconfigured, not degraded.
func (c *Component) bodyResolver(ctx context.Context) (*fusion.BodyResolver, error) {
	if c.storeRegistry != nil {
		return fusion.NewBodyResolver(c.storeRegistry), nil
	}
	store, err := objectstore.NewStoreWithConfig(ctx, c.client, objectstore.Config{
		BucketName:   graph.BodyStoreBucket,
		InstanceName: graph.BodyStoreInstance,
	})
	if err != nil {
		return nil, fmt.Errorf("attach body store %q: %w", graph.BodyStoreInstance, err)
	}
	return fusion.NewBodyResolver(fusion.MapStoreResolver{graph.BodyStoreInstance: storage.Store(store)}), nil
}

// subscribeVerb wires one NATS request/reply subject to the shared query path.
func (c *Component) subscribeVerb(ctx context.Context, verb string) error {
	subject := c.subjectRoot + verb
	sub, err := c.client.SubscribeForRequests(ctx, subject, func(reqCtx context.Context, body []byte) ([]byte, error) {
		return c.serve(reqCtx, verb, body)
	})
	if err != nil {
		return fmt.Errorf("subscribe %s: %w", subject, err)
	}
	c.mu.Lock()
	c.subs = append(c.subs, sub)
	c.mu.Unlock()
	c.logger.Info("listening for code-context queries", "subject", subject)
	return nil
}

// serve decodes a request, fuses it through the configured lens, and returns the
// marshaled response. The response always carries the readiness envelope, so a
// "not ready" answer (graph still seeding) is distinct from "not found". The
// engine populates the Paths/Impact facets on the response itself when the
// request Wants them (beta.123, semstreams#409) — no local extension.
func (c *Component) serve(ctx context.Context, verb string, body []byte) ([]byte, error) {
	var req request
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, fmt.Errorf("decode request: %w", err)
		}
	}
	if err := req.checkPage(verb); err != nil {
		return nil, errs.ClassifiedCode(errs.ErrorInvalid, codeInvalidRequest, err)
	}
	resp, err := c.fuse(ctx, verb, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(resp)
}

// fuse applies the product defaults and runs the shared SemStreams engine. It
// returns the typed response so the HTTP adapter can keep dependency and local
// serialization failures in separate stages; NATS serve still marshals the same
// response bytes as before. A validated dependents page adds each seed's direct
// dependents to the reply (D3).
func (c *Component) fuse(ctx context.Context, verb string, r request) (reply, error) {
	if err := c.checkRepository(r.gatewayRequest); err != nil {
		return reply{}, err
	}
	if verb == "search" && c.searchDisabled {
		// Without a search index the lexical seed has no responder, which the
		// substrate reports as a transient outage; a caller would retry a
		// verb this composition can never answer.
		return reply{}, errs.ClassifiedCode(errs.ErrorInvalid, semgraph.ErrorCodeNotEnabled,
			errors.New("search is not enabled in this composition"))
	}
	req := r.gatewayRequest
	lens := c.lensFor()
	if len(req.Want) == 0 {
		req.Want = defaultWants(verb)
	}
	// Domain-scope NL seed resolution to this lens's own domain so a smaller
	// domain (e.g. docs) is not diluted by a larger co-resident one (e.g. code)
	// over the shared embedding index (ask #16 / ADR-071). Respect a
	// caller-provided scope; default only when none was set. A repository
	// narrows the default to its own system's prefixes (#529, D2).
	if len(req.Scope) == 0 {
		req.Scope = c.defaultScope()
		if system := req.repository(); system != "" {
			req.Scope = c.scopeFor([]string{system})
		}
		if c.org != "" && c.platform != "" && len(req.Scope) == 0 {
			return reply{}, fmt.Errorf("no boot sources configured for %s retrieval", c.lensKind)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	ctx = withRepository(ctx, req.repository())
	resp, err := c.engineFor(verb).Fuse(ctx, req.Request, lens)
	if err != nil {
		return reply{}, err
	}
	if c.lensKind == "docs" {
		resp.Nodes = dropNavigationalNodes(resp.Nodes)
	}
	filterGraph(resp.Graph)
	out := reply{Response: resp}
	if r.page != nil {
		out.Dependents = listDependents(ctx, signatureClient{c.graph}, lens, resp, *r.page)
	}
	if c.lensKind == "docs" && (len(req.Want) == 0 || slices.Contains(req.Want, fusion.WantRelations)) {
		if out.UnlinkedMentions, err = listUnlinkedMentions(ctx, linkVisibilityClient{c.graph}, c.nameIndex(), c.authorityPrefix(), resp); err != nil {
			return reply{}, err
		}
	}
	// The request's own deadline or cancellation during the enrichments ends
	// the answer, as it would during the fuse: a list a read could not
	// finish for that reason is no answer.
	if err := ctx.Err(); err != nil {
		return reply{}, err
	}
	return out, nil
}

// dropNavigationalNodes removes parent-document nodes that carry no body from a
// docs answer.
//
// Since passage chunking, a document's bodies live on its passages and the parent
// is a navigational node: identity, path, provenance, edges, no text. It is still
// embedded from its title — a producer cannot opt an entity out of embedding
// (graph-embedding's text_suffixes include ".title" and its indexingEligible is
// lenient by design, ADR-054 Phase 1) — so a query phrased like a document's title
// can score the empty parent above the passage that actually answers it. The
// caller's first citation then contains nothing.
//
// Demotion alone does not close this. Marking the parent entity.role.navigational
// at -2.0 took it from 5 of 11 doc answers leading with an empty node down to 3;
// title similarity still outweighs the penalty for some queries. Ranking a node
// that cannot be read 8th instead of 1st is an improvement, not a fix — a node
// with no body is not evidence at any position.
//
// Filtering on the DECLARED kind, not on emptiness: the producer says which
// entities are documents and which are passages, so a body-less passage (a real
// fault) still surfaces instead of being quietly swallowed. And never to empty:
// if nothing has a body, the original set is returned so an honest thin answer is
// not turned into a silent nothing.
//
// An UNDECLARED kind is covered too, which the original rule missed. A docs
// answer is scoped over {org}.semsource.web AND {org}.semsource.config, so Go
// module dependency entities compete on every doc query — and they carry a name,
// an ontology class and edges, but no kind and no body. One was measured leading
// a docs answer outright: `github.com/containerd/platforms` ranked first for a
// question about which port a container publishes, so the caller's first citation
// was empty (results/SUMMARY-instrument-diagnosis.md).
//
// The distinction that matters is DECLARED-but-empty versus NOT-DECLARED. A
// passage with no body is a producer fault and must stay visible. An entity that
// never claimed to be evidence at all, and has no body, is not evidence at any
// position — the same argument that justified this filter over demotion.
func dropNavigationalNodes(nodes []fusion.Node) []fusion.Node {
	kept := make([]fusion.Node, 0, len(nodes))
	for _, n := range nodes {
		if n.Body == "" && (n.Kind == "document" || n.Kind == "") {
			continue
		}
		kept = append(kept, n)
	}
	if len(kept) == 0 {
		return nodes
	}
	return kept
}

// engineFor selects the engine per verb (D4): the answer verbs — context,
// callers, callees, impact — go through exact symbol seeding; search and file
// keep folded recall, and search alone adds Go literal seeds. The nil fallback covers directly-constructed test
// components that inject engine without exactEngine.
func (c *Component) engineFor(verb string) *fusion.Engine {
	switch verb {
	case "context", "callers", "callees", "impact":
		if c.exactEngine != nil {
			return c.exactEngine
		}
	case "search":
		if c.searchEngine != nil {
			return c.searchEngine
		}
	}
	return c.engine
}

// lensFor builds a fresh lens for the configured domain. Both lenses are
// stateless: bodies are hydrated from ObjectStore handles (ADR-062), not a
// worktree, so the query no longer carries a repo. Each formats an entity of
// the other domain, reached through a doc link, with the other lens's locator
// (doc-code-links D6).
func (c *Component) lensFor() fusion.Lens {
	if c.lensKind == "docs" {
		return crossDomainLens{Lens: docs.New(), other: code.New(), foreign: isCodeEntity}
	}
	return crossDomainLens{Lens: code.New(), other: docs.New(), foreign: isDocEntity}
}

// nameIndex is graph-index as the unlinked-mentions check asks it: byName
// over NATS, fenced at the ENTITY_STATES head. Without a NATS client (tests
// that inject neither) the check reports each list incomplete.
func (c *Component) nameIndex() nameIndex {
	head := c.entityHead
	if head == nil && c.client != nil {
		head = func(ctx context.Context) (uint64, error) { return indexlookup.EntityStatesHead(ctx, c.client) }
	}
	return nameIndex{index: c.index, head: head}
}

// authorityPrefix is "<org>.<platform>." when both are known, else "".
func (c *Component) authorityPrefix() string {
	if c.org == "" || c.platform == "" {
		return ""
	}
	return c.org + "." + c.platform + "."
}

// defaultScope enumerates source×taxonomy prefixes before semantic ranking.
func (c *Component) defaultScope() []string {
	return c.scopeFor(c.sourceSystems)
}

// scopeFor enumerates the lens's taxonomy prefixes of the given systems.
func (c *Component) scopeFor(systems []string) []string {
	if c.org == "" || c.platform == "" {
		return nil
	}
	domains := codeScopeDomains
	if c.lensKind == "docs" {
		domains = docScopeDomains
	}
	scope := make([]string, 0, len(systems)*len(domains))
	for _, system := range systems {
		for _, domain := range domains {
			scope = append(scope, c.org+"."+c.platform+"."+system+"."+domain)
		}
	}
	return scope
}

// defaultWants returns the facet set for a verb when the caller did not specify
// Want. "context" returns nil so the engine applies its own default.
func defaultWants(verb string) []fusion.Want {
	switch verb {
	case "callers", "callees":
		return []fusion.Want{fusion.WantBody, fusion.WantRelations}
	case "impact":
		// Relations ride along so the response NAMES direct dependents (the
		// lens's reverse roles: caller, extended_by, implemented_by,
		// referenced_by, embedded_by — engine-capped per role) instead of
		// returning bare closure counts (D5). They also carry mentioned_in,
		// the passages naming the seed, which is no dependent: impact and
		// dependents never count it (doc-code-links D6).
		return []fusion.Want{fusion.WantBody, fusion.WantImpact, fusion.WantRelations}
	case "file", "search":
		return []fusion.Want{fusion.WantBody}
	default:
		return nil
	}
}

// RegisterHTTPHandlers mounts POST /<prefix>/{verb} on the ServiceManager's
// shared mux. The instance name yields the prefix (code-context → /code-context/,
// doc-context → /doc-context/).
func (c *Component) RegisterHTTPHandlers(prefix string, mux *http.ServeMux) {
	if prefix != "" && prefix[len(prefix)-1] != '/' {
		prefix += "/"
	}
	for _, verb := range verbs {
		v := verb
		path := prefix + v
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			c.handleHTTP(w, r, v)
		})
		c.logger.Info("registered HTTP handler", "path", path)
	}
}

// handleHTTP serves one verb over HTTP/JSON. The body is bounded; internal error
// detail is logged, not echoed across the external boundary.
func (c *Component) handleHTTP(w http.ResponseWriter, r *http.Request, verb string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeFusionHTTPError(w, methodNotAllowedError())
		return
	}
	if !c.requireRunning(w) {
		return
	}
	body, err := readBody(w, r)
	if err != nil {
		if errors.Is(r.Context().Err(), context.Canceled) {
			return
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeFusionHTTPError(w, requestTooLargeError())
			return
		}
		writeFusionHTTPError(w, invalidJSONError())
		return
	}
	var req request
	if err := json.Unmarshal(body, &req); err != nil {
		writeFusionHTTPError(w, invalidJSONError())
		return
	}
	if strings.TrimSpace(req.Query) == "" {
		writeFusionHTTPError(w, invalidRequestError())
		return
	}
	if err := req.checkPage(verb); err != nil {
		writeFusionHTTPError(w, invalidDependentsPageError())
		return
	}
	resp, err := c.fuse(r.Context(), verb, req)
	if err != nil {
		if errors.Is(r.Context().Err(), context.Canceled) {
			return
		}
		if refusal, ok := asRepositoryError(err); ok {
			public := invalidRequestError()
			public.message = refusal.Error()
			writeFusionHTTPError(w, public)
			return
		}
		public := classifyFusionHTTPError(errorOriginDependency, err)
		c.logger.Warn("fusion HTTP request failed",
			"component", c.name,
			"route", r.URL.Path,
			"verb", verb,
			"code", public.code,
			"class", public.class,
			"origin", errorOriginDependency,
		)
		writeFusionHTTPError(w, public)
		return
	}
	var data []byte
	if c.marshalHTTPResponse != nil {
		data, err = c.marshalHTTPResponse(resp)
	} else {
		data, err = json.Marshal(resp)
	}
	if err != nil {
		public := classifyFusionHTTPError(errorOriginLocal, err)
		c.logger.Error("fusion HTTP response assembly failed",
			"component", c.name,
			"route", r.URL.Path,
			"verb", verb,
			"code", public.code,
			"class", public.class,
			"origin", errorOriginLocal,
		)
		writeFusionHTTPError(w, public)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

// readBody reads the request body, rejecting (not truncating) anything over the
// limit via MaxBytesReader.
func readBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	defer func() { _ = r.Body.Close() }()
	return io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
}

// requireRunning writes a 503 and returns false if Start has not completed.
func (c *Component) requireRunning(w http.ResponseWriter) bool {
	c.mu.RLock()
	started := c.running
	c.mu.RUnlock()
	if !started {
		writeFusionHTTPError(w, componentNotReadyError())
		return false
	}
	return true
}

// Stop unsubscribes the NATS handlers. The subscription slice is cleaned up
// unconditionally so a partial Start failure does not leak, and it is safe to
// call more than once.
func (c *Component) Stop(ctx context.Context) error {
	c.mu.RLock()
	subs := append([]*natsclient.Subscription(nil), c.subs...)
	c.mu.RUnlock()
	var result error
	for _, sub := range subs {
		if sub != nil {
			result = errors.Join(result, sub.Drain(ctx))
		}
	}
	if result != nil {
		return result
	}
	c.mu.Lock()
	c.subs = nil
	c.running = false
	c.mu.Unlock()
	return nil
}

// InputPorts implements component.Discoverable (none — driven by request/reply).
func (c *Component) InputPorts() []component.Port { return []component.Port{} }

// OutputPorts implements component.Discoverable (none — request/reply + HTTP).
func (c *Component) OutputPorts() []component.Port { return []component.Port{} }

// ConfigSchema implements component.Discoverable.
func (c *Component) ConfigSchema() component.ConfigSchema { return codeContextSchema }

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
func (c *Component) DataFlow() component.FlowMetrics { return component.FlowMetrics{} }
