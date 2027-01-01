package mcpgateway

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/natsclient"

	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/internal/graphstatus"
)

const serverVersion = "0.1.0"

// Component is the semsource MCP gateway. It serves a Streamable-HTTP MCP
// endpoint whose tools translate into NATS request/reply against source-manifest.
type Component struct {
	name   string
	config Config
	// allowedRoots is the filesystem-root allowlist for path-based add_source
	// (ADR-0007 §3); empty refuses them all. It comes from the configuration
	// file at every boot and is not part of Config, which the config bucket
	// retains past an edit of the file (#505).
	allowedRoots []string
	// authority is this deployment's, the one short IDs leave out.
	authority entityid.Authority
	client    *natsclient.Client
	// graphStatus reads ADR-083 readiness envelopes from GRAPH_STATUS, which
	// replaced the removed graph.index/embedding.query.status subjects.
	graphStatus *graphstatus.Reader
	apiToken    string
	server      *mcp.Server
	logger      *slog.Logger
	// requestFn is a test seam replacing the NATS request/reply. Production
	// leaves it nil.
	requestFn func(ctx context.Context, subject string, data []byte) ([]byte, error)

	mu        sync.RWMutex
	running   bool
	startTime time.Time
}

var (
	_ component.Discoverable       = (*Component)(nil)
	_ component.LifecycleComponent = (*Component)(nil)
)

// NewComponent builds the MCP gateway, reading the bearer token from
// SEMSOURCE_API_TOKEN (kept out of the config KV). allowedRoots is the
// allowlist add_source enforces.
func NewComponent(rawConfig json.RawMessage, deps component.Dependencies, allowedRoots []string) (component.Discoverable, error) {
	cfg := DefaultConfig()
	if len(rawConfig) > 0 {
		if err := json.Unmarshal(rawConfig, &cfg); err != nil {
			return nil, fmt.Errorf("unmarshal config: %w", err)
		}
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	c := &Component{
		name:         "mcp-gateway",
		config:       cfg,
		allowedRoots: allowedRoots,
		authority:    entityid.Authority{Org: deps.Platform.Org, Platform: deps.Platform.Platform},
		client:       deps.NATSClient,
		graphStatus:  graphstatus.New(deps.NATSClient),
		apiToken:     os.Getenv("SEMSOURCE_API_TOKEN"),
		logger:       deps.GetLogger(),
	}
	c.server = c.buildServer()
	return c, nil
}

// buildServer constructs the MCP server and registers the registration tools.
// The SDK derives each tool's input schema from its typed argument struct.
func (c *Component) buildServer() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "semsource", Version: serverVersion}, nil)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "add_source",
		Description: "Register a source (repo/git/docs/config/url) for semsource to index. Path-based sources must be under an allowlisted root. Persists desired configuration and returns handles; ingestion activates after application restart. Source-removal projection and positive reactivation are unavailable. Repo/git sources materialize declared git submodule trees on clone and report per-path submodule state on source_status; per-submodule identity expansion currently applies to boot-configured sources only.",
	}, c.addSource)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "remove_source",
		Description: "Disable a source in desired configuration by its handle (instance name). Ingestion stops after application restart; the running source set and graph history remain unchanged. Automatic source-removal projection is unavailable. Unknown or already-disabled handles return NOT_FOUND.",
	}, c.removeSource)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "source_status",
		Description: "Report semsource graph readiness: the source-manifest ingest phase + per-source counts, the graph-index structural readiness (index), and the graph-embedding semantic readiness (embedding), plus a note. Readiness is honest (semstreams ADR-066): status.phase 'ready' means every configured source finished its initial seed, and index/embedding 'ready' mean caught up to the latest committed write. Gate structural queries (byName / code_context / code_impact) on phase ready AND index.ready; code_search reliability tracks embedding.ready. A miss is a genuine absence only once both gates hold. status.discovery.restart_required means a restart would admit or retire discovered branches or submodules (listed per source under pending). Freshness is per repository on its git-source entry: head_commit is the commit built and handed to publication (delivery and indexing can still be in flight), last_fetch_at the last successful fetch of a URL source, and a failing poll shows in last_error (WATCH_FAILED). Doc links of watch-off sources have landed once doc_links.state is reconciled.",
	}, c.sourceStatus)

	// Fused query tools (ADR-0004 read side over MCP). Readiness is honest
	// (ADR-066 + the seeded-phase gate): a miss is a genuine absence only once
	// status.phase is ready AND the relevant source_status signal is ready.
	mcp.AddTool(s, &mcp.Tool{
		Name:        "code_context",
		Description: "Fused code answer for a symbol: the resolved definition, its verbatim source body, and its callers/callees; `mentioned_in` names doc passages citing it. Each node names its `repository`; pass `repository` to start only from one. A miss while index.ready is false (source_status) means the structural index is catching up — retry once ready. Tier 1: `provenance` (embedding|lexical) names the seeds; `similarity` is a rank score ≤2/61 when merged, else the word score; `merge.honoured` says if it merged.",
	}, c.codeContext)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "code_impact",
		InputSchema: impactInputSchema(),
		Description: "Reverse-dependency closure of a symbol: what breaks if you change it. No body: pass a handle to code_context. Each node names its `repository`; `repository` limits where the lookup starts, never which dependents are named. Symbol lookup is byte-exact on the name (a miss suggests near matches). Returns closure counts (impact.nodes/files; truncated = lower bound) and, per resolved node handle, a page of its direct dependents in `dependents`: production before tests, each with role, path, line, handle, repository and test. Follow next_offset for the rest; complete true means the list is whole: every read succeeded and the index records every use of that language and kind; otherwise some may be missing, and note says what a read left out and names uses the index does not link. Go omits interface and promoted method calls and most local-receiver calls; locals from an in-repo function's result resolve, and in same-package tests also from typed parameter fields. Go implemented_by is partial too (declared methods only). A miss while index.ready is false (source_status) means the index is catching up.",
	}, c.codeImpact)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "code_search",
		Description: "Semantic / natural-language search over indexed code (e.g. 'where is the retry-with-backoff logic'), reliable once embedding.ready is true (source_status). Also finds Go, TypeScript, JavaScript and Svelte symbols holding a string literal exactly equal to the query, and Go structs by a struct tag key (e.g. `graph.query.entity`, `/graph/triples`, `json:\"index_interval\"`; no substring or case folding). Returns headings (name, path, lines, handle); `bodies` adds bodies, or pass a handle to code_context. Each node names its `repository`; pass `repository` to start only from one. Tier 1: `provenance` (embedding|lexical) names the seeds; `similarity` is a rank score ≤2/61 when merged, else the word score; `merge.honoured` says if it merged.",
	}, c.codeSearch)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "doc_context",
		Description: "Fused doc context (READMEs/ADRs/prose) for a query: the intended design, not just code. Returns headings (name, path, handle); `bodies` adds bodies, or pass a handle as query. With bodies, a passage's relations name the code it `mentions`; `unlinked_mentions` lists its mentions that link to no code. Each node names its `repository`; pass `repository` to start only from one. Tier 1: `provenance` (embedding|lexical) names the seeds; `similarity` is a rank score ≤2/61 when merged, else the word score; `merge.honoured` says if it merged.",
	}, c.docContext)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "code_changes",
		Description: "Symbol changes between two versions of a source: added / removed / changed / unchanged (counts), with before/after bodies for changed symbols. A version is a source's `version` setting, not a git tag or commit; a miss names those to try. A rename shows as removed + added.",
	}, c.codeChanges)

	// Substrate graph-query tool — a second family (ADR-0004 revision). NOT
	// fusion-backed: it carries the substrate's own values and no
	// contract_version. Ungated, because graph.query.searchGraph is a word
	// search that does not wait for clustering (its groups answer not_ready
	// without it); whether the answer is community-backed is disclosed in the
	// result rather than expressed by withholding the tool.
	//
	// A graph_summary tool over graph.query.summary was built and cut: this
	// roster has no tool that accepts an entity type or a predicate, so a graph
	// overview would hand an agent a vocabulary it cannot spend — and invite
	// graph-shaped phrasing at tools that want natural language. Upstream's
	// summarize_graph works because its roster has query_by_type; ours does not.
	mcp.AddTool(s, &mcp.Tool{
		Name:        "graph_search",
		Description: "Corpus-wide word search across ALL entity types (code, docs, config, commits) — use it for open questions like 'how does readiness gating work'; use code_search instead to find code symbols by meaning. A substrate graph query, not a fusion answer. Matches are id/type/repository/label/relevance plus allowlisted value properties (versions, kinds). Of up to 100 fetched matches: select up to 25 matches in rank order, initially taking up to 12 per type. Fill remaining slots with the highest-ranked skipped matches regardless of type. Show the selected matches in original rank order. A question about versions or dependencies then also lists up to 12 dependencies it names, after the ranked rows and without relevance; `dependency_matches` says how many matched. To list what a project itself declares, pass `dependencies_of` and no `query`: matching projects in every repository, each with its manifest, direct dependencies, and counts of what is not listed. The answer text and community counts describe the fetched set, which can exceed the displayed list. Follow up with a deterministic tool on IDs of interest. Every search result carries a `retrieval` block disclosing whether matches are community-backed (clustering on) or word hits only; the answer text is a template, never LLM-synthesized. `hints` lists what the question asked beyond its words and whether it was applied; an applied entity reference or path walk comes back as `entity` / `path`. At tier 1, when merge.honoured, word and embedding hits merge: relevance is a rank score ≤2/61, not the word scale, with word_rank/vector_rank; honoured false = word hits and scores",
	}, c.graphSearch)
	return s
}

// Initialize is a no-op (setup happens in NewComponent).
func (c *Component) Initialize() error { return nil }

// Start marks the gateway running. The Streamable-HTTP handler serves per-request
// sessions, so there is no long-lived loop to launch.
func (c *Component) Start(_ context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running {
		return fmt.Errorf("component already running")
	}
	c.running = true
	c.startTime = time.Now()
	c.logger.Info("mcp-gateway started")
	return nil
}

// Stop marks the gateway stopped.
func (c *Component) Stop(_ context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running {
		c.running = false
		c.logger.Info("mcp-gateway stopped")
	}
	return nil
}

// RegisterHTTPHandlers mounts the Streamable-HTTP MCP endpoint (behind the bearer
// auth seam) on the ServiceManager's shared mux. The endpoint path is the
// component prefix + MCPPath (e.g. /mcp-gateway/mcp).
func (c *Component) RegisterHTTPHandlers(prefix string, mux *http.ServeMux) {
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return c.server }, nil)
	path := joinPath(prefix, c.config.MCPPath)
	mux.Handle(path, c.authMiddleware(handler))
	c.logger.Info("registered MCP endpoint", "path", path, "auth", c.apiToken != "")
}

// authMiddleware enforces the optional bearer token (ADR-0007 §6). Permissive
// when no token is configured.
func (c *Component) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r, c.apiToken) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// request performs a NATS request/reply with the configured timeout.
// RequestClassified (not plain Request) so ADR-060 handler-error replies
// (X-Error-Class/X-Error-Code + {message, detail} body) surface as Go errors
// and therefore as MCP isError results — with plain Request an infrastructure
// failure arrived as a SUCCESSFUL tool answer, detectable only by the missing
// contract_version (audit 2026-07-19, honest-readiness-and-errors).
func (c *Component) request(ctx context.Context, subject string, data []byte) ([]byte, error) {
	if c.requestFn != nil {
		return c.requestFn(ctx, subject, data)
	}
	if c.client == nil {
		return nil, fmt.Errorf("no NATS client")
	}
	return c.client.RequestClassified(ctx, subject, data, c.timeout())
}

func (c *Component) timeout() time.Duration {
	if c.config.RequestTimeoutMs > 0 {
		return time.Duration(c.config.RequestTimeoutMs) * time.Millisecond
	}
	return 10 * time.Second
}

// authorized enforces the optional bearer-token seam; empty token = permissive.
// Constant-time compare.
func authorized(r *http.Request, token string) bool {
	if token == "" {
		return true
	}
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return false
	}
	got := strings.TrimPrefix(h, "Bearer ")
	return subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}

// joinPath combines the instance prefix and the MCP path into a clean route.
func joinPath(prefix, mcpPath string) string {
	p := "/" + strings.Trim(prefix, "/") + "/" + strings.Trim(mcpPath, "/")
	return strings.ReplaceAll(p, "//", "/")
}

// --- Discoverable ---------------------------------------------------------

// InputPorts implements component.Discoverable (none — request/reply + HTTP).
func (c *Component) InputPorts() []component.Port { return []component.Port{} }

// OutputPorts implements component.Discoverable (none — request/reply + HTTP).
func (c *Component) OutputPorts() []component.Port { return []component.Port{} }

// ConfigSchema implements component.Discoverable.
func (c *Component) ConfigSchema() component.ConfigSchema { return mcpGatewaySchema }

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
