package mcpgateway

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/c360studio/semsource/config"
	semsourcegraph "github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/internal/graphstatus"
	"github.com/c360studio/semsource/internal/sourceallow"
	sourcemanifest "github.com/c360studio/semsource/processor/source-manifest"
)

// AddSourceInput is the add_source tool's typed argument set. The SDK derives
// the tool's JSON Schema (with these descriptions) from the struct tags.
type AddSourceInput struct {
	Type      string   `json:"type" jsonschema:"source type: repo (fans out to git+ast+docs+config), git, docs, config, or url"`
	Path      string   `json:"path,omitempty" jsonschema:"absolute filesystem path on the server to index in place (a mounted repo/worktree); must be under an allowlisted root"`
	URL       string   `json:"url,omitempty" jsonschema:"remote URL (git remote or http url) — an alternative to path"`
	Branch    string   `json:"branch,omitempty" jsonschema:"git branch or ref to track"`
	Language  string   `json:"language,omitempty" jsonschema:"primary code language (go, typescript, javascript, java, python, svelte, rust, c, cpp)"`
	Languages []string `json:"languages,omitempty" jsonschema:"code languages to parse for repo/ast sources (wins over language when both set)"`
	Version   string   `json:"version,omitempty" jsonschema:"explicit source version (e.g. v1.9.0) — enables code_changes between versions of the same project; omit for version-independent ingestion"`
	Project   string   `json:"project,omitempty" jsonschema:"explicit project identity shared across versioned registrations of one dependency (versions correspond BY project); omit to derive from the path"`
	Watch     bool     `json:"watch,omitempty" jsonschema:"watch for live changes; omit for a one-shot snapshot (the default)"`
	Actor     string   `json:"actor,omitempty" jsonschema:"caller identity, recorded as provenance"`
}

// RemoveSourceInput is the remove_source tool's argument set.
type RemoveSourceInput struct {
	InstanceName string `json:"instance_name" jsonschema:"the source handle (component instance name) returned by add_source"`
	Actor        string `json:"actor,omitempty" jsonschema:"caller identity, recorded as provenance"`
}

// SourceStatusInput is empty: source_status takes no arguments.
type SourceStatusInput struct{}

// sourceEntryFromAddInput maps the tool's flat argument set onto a
// config.SourceEntry. The tool's single `path` is the ergonomic form for every
// type; docs/config/media sources validate on the plural Paths, so it is mapped
// here — without this, the advertised call add_source{type:docs,path:...} is an
// unconditional VALIDATION_FAILED (caught by the extended compose smoke; the
// #81 lifecycle round-trip was never actually runnable). A url source likewise
// validates on the plural URLs, so its single `url` is mapped here too (#464).
func sourceEntryFromAddInput(in AddSourceInput) config.SourceEntry {
	src := config.SourceEntry{
		Type:      in.Type,
		Path:      in.Path,
		URL:       in.URL,
		Branch:    in.Branch,
		Language:  in.Language,
		Languages: in.Languages,
		Version:   in.Version,
		Project:   in.Project,
		Watch:     in.Watch,
	}
	if src.Path != "" {
		switch src.Type {
		case "docs", "config", "image", "video", "audio":
			src.Paths = []string{src.Path}
			src.Path = ""
		}
	}
	if src.Type == "url" && src.URL != "" {
		src.URLs = []string{src.URL}
		src.URL = ""
	}
	return src
}

// addSource registers a source: it enforces the path allowlist at this external
// boundary, then forwards an AddRequest to source-manifest over NATS. Returns
// the AddReply JSON (handles + status_subject + ready_when) as tool text.
func (c *Component) addSource(ctx context.Context, _ *mcp.CallToolRequest, in AddSourceInput) (*mcp.CallToolResult, any, error) {
	if in.Type == "" {
		return nil, nil, fmt.Errorf("type is required")
	}
	src := sourceEntryFromAddInput(in)
	// Boundary guard: a path-based source must resolve under an allowlisted root.
	if err := sourceallow.Enforce(ctx, src, c.allowedRoots); err != nil {
		return nil, nil, err
	}

	req := sourcemanifest.AddRequest{Source: src, Provenance: sourcemanifest.Provenance{Actor: in.Actor, Route: sourcemanifest.RouteMCP}}
	data, err := json.Marshal(&req)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal add request: %w", err)
	}
	resp, err := c.request(ctx, "graph.ingest.add."+c.config.Namespace, data)
	if err != nil {
		return nil, nil, fmt.Errorf("registration request failed: %w", err)
	}

	// Surface a registration-level failure (e.g. INSTANCE_EXISTS) as a tool error
	// so the agent sees it; otherwise return the reply verbatim.
	var reply sourcemanifest.AddReply
	if json.Unmarshal(resp, &reply) == nil && reply.Error != nil && len(reply.Components) == 0 {
		return nil, nil, fmt.Errorf("%s: %s", reply.Error.Code, reply.Error.Message)
	}
	return textResult(resp), nil, nil
}

// removeSource persists a desired disable; ingestion changes on application restart.
// Retained graph history is unchanged and removal projection is unavailable.
func (c *Component) removeSource(ctx context.Context, _ *mcp.CallToolRequest, in RemoveSourceInput) (*mcp.CallToolResult, any, error) {
	if in.InstanceName == "" {
		return nil, nil, fmt.Errorf("instance_name is required")
	}
	req := sourcemanifest.RemoveRequest{InstanceName: in.InstanceName, Provenance: sourcemanifest.Provenance{Actor: in.Actor}}
	data, err := json.Marshal(&req)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal remove request: %w", err)
	}
	resp, err := c.request(ctx, "graph.ingest.remove."+c.config.Namespace, data)
	if err != nil {
		return nil, nil, fmt.Errorf("remove request failed: %w", err)
	}
	var reply sourcemanifest.RemoveReply
	if json.Unmarshal(resp, &reply) == nil && reply.Error != nil && !reply.DesiredChanged {
		return nil, nil, fmt.Errorf("%s: %s", reply.Error.Code, reply.Error.Message)
	}
	return textResult(resp), nil, nil
}

// sourceStatus reports graph readiness. It merges THREE honest signals (ADR-066)
// so a caller isn't misled by any alone: the source-manifest ingest phase
// (graph.query.status: phase + per-source counts + total_entities), the
// graph-index structural readiness (GRAPH_STATUS/graph-index: caught-up
// Ready/Lag/State), and the search-index readiness (GRAPH_STATUS/graph-lexical,
// folded with GRAPH_STATUS/graph-embedding at tier 1, reported under
// "embedding" — surfaced, not gated). The index/embedding
// objects use the canonical readiness shape shared with the HTTP status and
// capabilities surfaces; a failed sub-query yields an explicit
// {available:false, reason} object — the signal agents gate on is never
// silently omitted (audit 2026-07-19, honest-readiness-and-errors).
func (c *Component) sourceStatus(ctx context.Context, _ *mcp.CallToolRequest, _ SourceStatusInput) (*mcp.CallToolResult, any, error) {
	statusResp, err := c.request(ctx, "graph.query.status", nil)
	if err != nil {
		return nil, nil, fmt.Errorf("status request failed: %w", err)
	}
	// semstreams ADR-083 removed the index status subjects; readiness is a
	// GRAPH_STATUS KV envelope per producer. This is the agent-facing readiness
	// surface, so a silent "unknown" here is what makes an agent treat a
	// still-building index as a genuine absence.
	idxResp, idxErr := c.graphStatus.Raw(ctx, graphstatus.KeyGraphIndex)
	var embJSON json.RawMessage
	if c.config.semanticEnabled() {
		embResp, embErr := c.graphStatus.Raw(ctx, graphstatus.KeyGraphLexical)
		if c.config.EmbeddingEnabled {
			vecResp, vecErr := c.graphStatus.Raw(ctx, graphstatus.KeyGraphEmbedding)
			embJSON = sourcemanifest.SemanticReadinessJSON(embResp, embErr, vecResp, vecErr, "semantic index")
		} else {
			embJSON = sourcemanifest.IndexReadinessJSON(embResp, embErr, "semantic index")
		}
	} else {
		embJSON = sourcemanifest.DisabledIndexReadinessJSON("semantic index")
	}
	// Doc-to-code links owed for sources indexed once (doc-links-status).
	// Bounded like the HTTP surface's read, so a slow staleness service costs
	// this extra field at most linksStatusTimeout.
	linksCtx, cancelLinks := context.WithTimeout(ctx, linksStatusTimeout)
	linksResp, linksErr := c.request(linksCtx, semsourcegraph.LinksStatusSubject, nil)
	cancelLinks()
	out := map[string]any{
		"status":    json.RawMessage(statusResp),
		"index":     sourcemanifest.IndexReadinessJSON(idxResp, idxErr, "structural index"),
		"embedding": embJSON,
		"doc_links": sourcemanifest.DocLinksJSON(statusResp, linksResp, linksErr),
		"note":      sourcemanifest.ReadinessNote,
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal status: %w", err)
	}
	return textResult(data), nil, nil
}

// linksStatusTimeout bounds source_status's read of the staleness service's
// links status, as /source-manifest/status bounds it with its readiness
// timeout.
const linksStatusTimeout = 500 * time.Millisecond

// textResult wraps raw JSON bytes as the tool's text content.
func textResult(raw []byte) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(raw)}}}
}
