package sourcemanifest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/c360studio/semsource/internal/graphstatus"
)

const (
	workbenchCapabilityContractVersion = 1
	workbenchReadinessTimeout          = 500 * time.Millisecond

	capabilityReady       = "ready"
	capabilityPartial     = "partial"
	capabilityNotReady    = "not_ready"
	capabilityUnsupported = "unsupported"
	readinessUnknown      = "unknown"
)

// AgentToolsPath is where the composition root mounts the mcp-gateway's MCP
// endpoint. cmd/semsource tests that the two agree.
const AgentToolsPath = "/mcp-gateway/mcp"

// Readiness comes from the GRAPH_STATUS KV bucket, one key per producer.
// semstreams ADR-083 REMOVED the `graph.index.query.status` request/reply
// subject that these probes used to call; nothing answers it, so the structural
// index reported "unknown" forever while GRAPH_STATUS carried a correct
// `ready: true`. See internal/graphstatus.
const (
	structuralReadinessKey = graphstatus.KeyGraphIndex
	semanticReadinessKey   = graphstatus.KeyGraphLexical
	embeddingReadinessKey  = graphstatus.KeyGraphEmbedding
)

// readinessRequestFunc fetches one producer's raw readiness envelope by
// GRAPH_STATUS key. It stays a seam so tests can supply envelopes without NATS.
type readinessRequestFunc func(context.Context, string) ([]byte, error)

type workbenchCapabilitiesResponse struct {
	ContractVersion int                            `json:"contract_version"`
	Product         workbenchProduct               `json:"product"`
	Project         workbenchProject               `json:"project"`
	Readiness       workbenchReadiness             `json:"readiness"`
	Queries         map[string]workbenchCapability `json:"queries"`
	Actions         map[string]workbenchCapability `json:"actions"`
	ProjectViews    workbenchCapability            `json:"project_views"`
	Contracts       map[string]string              `json:"contracts"`
}

type workbenchProduct struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type workbenchProject struct {
	Key          string `json:"key"`
	IdentityKind string `json:"identity_kind"`
}

type workbenchReadiness struct {
	Overall         string                   `json:"overall"`
	Source          workbenchSourceReadiness `json:"source"`
	StructuralIndex workbenchIndexReadiness  `json:"structural_index"`
	SemanticIndex   workbenchIndexReadiness  `json:"semantic_index"`
}

type workbenchSourceReadiness struct {
	Available     bool                       `json:"available"`
	Ready         bool                       `json:"ready"`
	State         string                     `json:"state"`
	SourceCount   *int                       `json:"source_count,omitempty"`
	TotalEntities *int64                     `json:"total_entities,omitempty"`
	Timestamp     *time.Time                 `json:"timestamp,omitempty"`
	Reason        *workbenchCapabilityReason `json:"reason,omitempty"`
}

type workbenchIndexReadiness struct {
	Available       bool                       `json:"available"`
	Ready           bool                       `json:"ready"`
	State           string                     `json:"state"`
	IndexedRevision *uint64                    `json:"indexed_revision,omitempty"`
	TargetRevision  *uint64                    `json:"target_revision,omitempty"`
	Lag             *uint64                    `json:"lag,omitempty"`
	Reason          *workbenchCapabilityReason `json:"reason,omitempty"`
}

type workbenchCapability struct {
	Availability string                     `json:"availability"`
	Method       string                     `json:"method,omitempty"`
	Href         string                     `json:"href,omitempty"`
	Readiness    []string                   `json:"readiness,omitempty"`
	Reason       *workbenchCapabilityReason `json:"reason,omitempty"`
}

type workbenchCapabilityReason struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

type namedReadinessSignal struct {
	name   string
	signal workbenchIndexReadiness
}

// workbenchIndexStatusWire mirrors the optional graph.IndexStatusResponse
// fields with pointers so an omitted upstream value remains absent instead of
// being manufactured as numeric zero in the browser contract.
type workbenchIndexStatusWire struct {
	Ready           bool    `json:"ready"`
	State           string  `json:"state"`
	IndexedRevision *uint64 `json:"indexed_revision,omitempty"`
	TargetRevision  *uint64 `json:"target_revision,omitempty"`
	Lag             *uint64 `json:"lag,omitempty"`
}

// handleWorkbenchCapabilities serves the product-owned browser bootstrap
// document. Readiness failures degrade individual capabilities rather than the
// document itself; callers can therefore render honest partial state.
func (c *Component) handleWorkbenchCapabilities(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Context().Err() != nil {
		return
	}
	if !c.requireRunning(w) {
		return
	}

	structural, semantic := c.collectIndexReadiness(r.Context())
	if r.Context().Err() != nil {
		return
	}
	payload := c.buildWorkbenchCapabilities(structural, semantic)

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		c.logger.Warn("write workbench capabilities failed", "route", r.URL.Path)
	}
}

func (c *Component) buildWorkbenchCapabilities(structural, semantic workbenchIndexReadiness) workbenchCapabilitiesResponse {
	source := c.sourceReadiness()
	overall := capabilityPartial
	if source.Ready && structural.Ready {
		overall = capabilityReady
	}

	codeSearch := capabilityForSignal(http.MethodPost, "/code-context/search",
		"semantic_index", semantic.Ready, semantic.Reason)
	docContext := capabilityForSignal(http.MethodPost, "/doc-context/context",
		"structural_index", structural.Ready, structural.Reason)
	if !c.config.semanticEnabled() {
		codeSearch = unsupportedCapability("not_enabled", "Semantic search is not enabled in this composition")
		if structural.Ready {
			docContext.Availability = capabilityPartial
			docContext.Reason = &workbenchCapabilityReason{
				Code:      "not_enabled",
				Message:   "Natural-language document queries require semantic search; only path and entity-ID prefix queries are available",
				Retryable: false,
			}
		}
	}

	queries := map[string]workbenchCapability{
		// The MCP endpoint answers whatever the indexes' state: each tool's reply
		// says what it lacks, and the workbench shows that reply (#925).
		"agent_tools": {Availability: capabilityReady, Method: http.MethodPost, Href: AgentToolsPath},
		// The configured sources are configuration: they wait for no source (#452).
		"source_inventory": {Availability: capabilityReady, Method: http.MethodGet, Href: "/source-manifest/sources"},
		"source_status": capabilityForSignal(http.MethodGet, "/source-manifest/status", "source",
			source.Ready, source.Reason),
		"project_summary": capabilityForSignal(http.MethodGet, "/source-manifest/summary", "source",
			source.Ready, source.Reason),
		"predicate_schema": capabilityForSignal(http.MethodGet, "/source-manifest/predicates", "source",
			source.Ready, source.Reason),
		"code_context": capabilityForSignal(http.MethodPost, "/code-context/context",
			"structural_index", structural.Ready, structural.Reason),
		"code_impact": capabilityForSignal(http.MethodPost, "/code-context/impact",
			"structural_index", structural.Ready, structural.Reason),
		"code_search": codeSearch,
		"doc_context": docContext,
		"graph_projection": capabilityForSignal(http.MethodPost, "/code-context/context",
			"structural_index", structural.Ready, structural.Reason),
	}

	c.mu.RLock()
	ingestReady := c.ingestCfg != nil
	c.mu.RUnlock()
	actions := map[string]workbenchCapability{
		"source_add":    ingestCapability(ingestReady, http.MethodPost, "/source-manifest/sources"),
		"source_remove": ingestCapability(ingestReady, http.MethodDelete, "/source-manifest/sources/{id}"),
		"okf_import":    unsupportedCapability("not_implemented", "OKF import is not available"),
		"okf_export":    unsupportedCapability("not_implemented", "OKF export is not available"),
	}

	return workbenchCapabilitiesResponse{
		ContractVersion: workbenchCapabilityContractVersion,
		Product:         workbenchProduct{Key: "semsource", Name: "SemSource"},
		Project: workbenchProject{
			Key:          c.config.Namespace,
			IdentityKind: "deployment_namespace",
		},
		Readiness: workbenchReadiness{
			Overall:         overall,
			Source:          source,
			StructuralIndex: structural,
			SemanticIndex:   semantic,
		},
		Queries:      queries,
		Actions:      actions,
		ProjectViews: unsupportedCapability("not_implemented", "Project views are not available"),
		Contracts: map[string]string{
			"fusion_http_error":       "1",
			"fusion_graph_projection": "1",
		},
	}
}

// failingNow reports whether a source has a failure that is not over: a
// last_error lasts while its cause does. Capabilities and health flag it beside
// the aggregate phase and never derive readiness from it. An error count is no
// such signal: a skipped file counts for the life of the process (#452).
func failingNow(sources []SourceStatus) bool {
	return slices.ContainsFunc(sources, func(s SourceStatus) bool {
		return s.Phase == SourcePhaseErrored || s.LastError != nil
	})
}

// sourceReadiness is the aggregate phase, as status reports it, with the reason
// it is not ready or that a source is failing now.
func (c *Component) sourceReadiness() workbenchSourceReadiness {
	status, ok := c.currentStatusPayload()
	if !ok {
		return workbenchSourceReadiness{
			State: readinessUnknown,
			Reason: &workbenchCapabilityReason{
				Code:      "status_unavailable",
				Message:   "Source readiness is unavailable",
				Retryable: true,
			},
		}
	}
	var reason *workbenchCapabilityReason
	switch {
	case failingNow(status.Sources):
		reason = &workbenchCapabilityReason{
			Code:      "source_errors_present",
			Message:   "One or more sources reported errors",
			Retryable: true,
		}
	case status.Phase == PhaseDegraded:
		reason = &workbenchCapabilityReason{
			Code:      "source_degraded",
			Message:   "Source ingestion is degraded",
			Retryable: true,
		}
	case status.Phase == PhaseSeeding:
		reason = &workbenchCapabilityReason{
			Code:      "source_not_ready",
			Message:   "Source ingestion is still in progress",
			Retryable: true,
		}
	}
	sourceCount := len(status.Sources)
	totalEntities := status.TotalEntities
	timestamp := status.Timestamp
	return workbenchSourceReadiness{
		Available:     true,
		Ready:         status.Phase == PhaseReady,
		State:         status.Phase,
		SourceCount:   &sourceCount,
		TotalEntities: &totalEntities,
		Timestamp:     &timestamp,
		Reason:        reason,
	}
}

func (c *Component) collectIndexReadiness(parent context.Context) (workbenchIndexReadiness, workbenchIndexReadiness) {
	ctx, cancel := context.WithTimeout(parent, c.workbenchReadinessTimeout())
	defer cancel()

	if !c.config.semanticEnabled() {
		return c.fetchIndexReadiness(ctx, structuralReadinessKey, "Structural index"),
			disabledIndexReadiness("Semantic index")
	}

	results := make(chan namedReadinessSignal, 2)
	for _, query := range []struct {
		name  string
		key   string
		label string
	}{
		{name: "structural", key: structuralReadinessKey, label: "Structural index"},
		{name: "semantic", key: semanticReadinessKey, label: "Semantic index"},
	} {
		query := query
		go func() {
			var signal workbenchIndexReadiness
			if query.name == "semantic" {
				signal = c.fetchSemanticReadiness(ctx, query.label)
			} else {
				signal = c.fetchIndexReadiness(ctx, query.key, query.label)
			}
			results <- namedReadinessSignal{name: query.name, signal: signal}
		}()
	}

	structural := unavailableReadiness("Structural index readiness is unavailable")
	semantic := unavailableReadiness("Semantic index readiness is unavailable")
	for range 2 {
		select {
		case result := <-results:
			switch result.name {
			case "structural":
				structural = result.signal
			case "semantic":
				semantic = result.signal
			}
		case <-ctx.Done():
			return structural, semantic
		}
	}
	return structural, semantic
}

func (c *Component) fetchIndexReadiness(ctx context.Context, key, label string) workbenchIndexReadiness {
	raw, err := c.requestReadiness(ctx, key)
	return indexReadinessFrom(raw, err, label)
}

// fetchSemanticReadiness reads the semantic index's readiness: the word index
// alone at tier 0, folded with graph-embedding's at tier 1.
func (c *Component) fetchSemanticReadiness(ctx context.Context, label string) workbenchIndexReadiness {
	lexical := c.fetchIndexReadiness(ctx, semanticReadinessKey, label)
	if !c.config.EmbeddingEnabled {
		return lexical
	}
	return foldSemanticReadiness(lexical, c.fetchIndexReadiness(ctx, embeddingReadinessKey, embeddingIndexLabel))
}

// requestReadiness reads one producer's readiness envelope from GRAPH_STATUS.
// It is a KV read rather than a request/reply because ADR-083 removed the
// status subjects; an absent key means nothing was published, which is unknown
// rather than not-ready.
func (c *Component) requestReadiness(ctx context.Context, key string) ([]byte, error) {
	if c.readinessRequest != nil {
		raw, err := c.readinessRequest(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("read readiness %s: %w", key, err)
		}
		return raw, nil
	}
	if c.graphStatus == nil {
		return nil, fmt.Errorf("read readiness %s: GRAPH_STATUS reader is unavailable", key)
	}
	raw, err := c.graphStatus.Raw(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("read readiness %s: %w", key, err)
	}
	return raw, nil
}

func (c *Component) workbenchReadinessTimeout() time.Duration {
	if c.readinessTimeout > 0 {
		return c.readinessTimeout
	}
	return workbenchReadinessTimeout
}

func capabilityForSignal(method, href, readiness string, ready bool,
	reason *workbenchCapabilityReason,
) workbenchCapability {
	capability := workbenchCapability{
		Availability: capabilityReady,
		Method:       method,
		Href:         href,
		Readiness:    []string{readiness},
	}
	if ready {
		return capability
	}
	capability.Availability = capabilityNotReady
	if reason != nil {
		capability.Reason = reason
		return capability
	}
	capability.Reason = &workbenchCapabilityReason{
		Code:      "dependency_not_ready",
		Message:   "The required readiness dependency is not ready",
		Retryable: true,
	}
	return capability
}

func ingestCapability(ready bool, method, href string) workbenchCapability {
	if ready {
		return workbenchCapability{Availability: capabilityReady, Method: method, Href: href}
	}
	return workbenchCapability{
		Availability: capabilityNotReady,
		Method:       method,
		Href:         href,
		Reason: &workbenchCapabilityReason{
			Code:      "ingest_not_ready",
			Message:   "Source management is not ready",
			Retryable: true,
		},
	}
}

func unsupportedCapability(code, message string) workbenchCapability {
	return workbenchCapability{
		Availability: capabilityUnsupported,
		Reason: &workbenchCapabilityReason{
			Code:      code,
			Message:   message,
			Retryable: false,
		},
	}
}

func unavailableReadiness(message string) workbenchIndexReadiness {
	return workbenchIndexReadiness{
		State: readinessUnknown,
		Reason: &workbenchCapabilityReason{
			Code:      "status_unavailable",
			Message:   message,
			Retryable: true,
		},
	}
}
