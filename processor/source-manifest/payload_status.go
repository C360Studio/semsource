package sourcemanifest

import (
	"encoding/json"
	"time"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semsource/internal/sourcestatus"
)

// StatusType is the message type for ingestion status payloads.
var StatusType = message.Type{Domain: "semsource", Category: "status", Version: "v1"}

// StatusPayload reports the ingestion lifecycle phase and per-source status.
// Published to graph.ingest.status on the GRAPH stream.
type StatusPayload struct {
	Namespace     string         `json:"namespace"`
	Phase         string         `json:"phase"` // "seeding", "ready", "degraded"
	Sources       []SourceStatus `json:"sources"`
	TotalEntities int64          `json:"total_entities"`
	Timestamp     time.Time      `json:"timestamp"`
	// Discovery reports what a restart would admit or retire among
	// discovered branches and submodules. Absent when no source discovers.
	Discovery *DiscoveryStatus `json:"discovery,omitempty"`
}

// SourceStatus reports the status of a single source instance.
type SourceStatus struct {
	InstanceName string `json:"instance_name"`
	SourceType   string `json:"source_type"`
	Phase        string `json:"phase"` // "ingesting", "watching", "idle", "errored"
	// EntityCount is the DISTINCT entity count, separately named so counts
	// are never a readiness proxy.
	EntityCount int64 `json:"entity_count"`
	// OfferedTotal, DeliveredTotal and LostTotal are the delivery figures.
	// Offering is not arrival, so they are named separately and reconcile as
	// offered = delivered + lost + in-flight; OfferedTotal includes entities
	// the publisher refused on overflow, since those are counted in
	// LostTotal. A zero LostTotal asserts "nothing was lost" and is
	// therefore always emitted.
	OfferedTotal   int64 `json:"offered_total"`
	DeliveredTotal int64 `json:"delivered_total"`
	LostTotal      int64 `json:"lost_total"`
	// SeedLost is loss attributable to the most recently completed seed pass.
	// Readiness keys on this rather than LostTotal, which is monotonic over
	// the process lifetime and so could never clear.
	SeedLost int64 `json:"seed_lost"`
	// Pre-publish seed liveness: advancing while DeliveredTotal is flat means
	// the seed is parsing or offloading bodies, not wedged (5.7).
	FilesParsed     int64 `json:"files_parsed,omitempty"`
	BodiesOffloaded int64 `json:"bodies_offloaded,omitempty"`
	// BoundariesSkipped counts nested git trees the ingest walk refused to
	// enter — informational: those trees are other sources' scope.
	BoundariesSkipped int64 `json:"boundaries_skipped,omitempty"`
	// IDCollisions counts declarations an AST source has dropped since start
	// because an earlier one held their entity ID — a parser identity bug (#329).
	IDCollisions int64            `json:"id_collisions,omitempty"`
	ErrorCount   int64            `json:"error_count"`
	TypeCounts   map[string]int64 `json:"type_counts,omitempty"`
	// Backpressure is true while this source's publisher is retrying against
	// a refusing or saturated transport — no drops, no errors, functionally
	// stalled. It separates "slow" from "stalled" without reading logs.
	Backpressure bool `json:"backpressure,omitempty"`
	// DocLinks is a source indexed once's links request: awaiting,
	// requested or gave_up (doc-links-status D2); absent for watched sources.
	DocLinks string `json:"doc_links,omitempty"`
	// Submodules lists every submodule path a repo source declares and its
	// state — never silently missing code (git-submodule-ingestion spec).
	Submodules []SubmoduleStatus `json:"submodules,omitempty"`
	// HeadCommit and LastFetchAt are a git source's freshness: the full SHA
	// its states were last built from and handed to publication, and when a
	// URL-only source last fetched its remote successfully (absent for a
	// path source). Only git sources carry them.
	HeadCommit  string       `json:"head_commit,omitempty"`
	LastFetchAt *time.Time   `json:"last_fetch_at,omitempty"`
	LastError   *SourceError `json:"last_error,omitempty"`
}

// SubmoduleStatus describes one declared submodule path of a repo source.
// The definition lives in internal/sourcestatus — the same type producers
// put on the wire, so the shape exists exactly once.
type SubmoduleStatus = sourcestatus.SubmoduleStatus

// SourceErrorCode is a typed code for asynchronous source-runtime failures.
// Codes flow to remote callers (graph.query.status and the HTTP status
// route) so they can branch on retryability without scraping log strings.
type SourceErrorCode string

const (
	// SourceUnreachable indicates the source's origin could not be reached
	// (git clone 404, URL DNS fail, path missing).
	SourceUnreachable SourceErrorCode = "SOURCE_UNREACHABLE"

	// SourceAuthFailed indicates an authentication or authorization failure
	// reaching the source (private repo without creds, 401/403 from URL).
	SourceAuthFailed SourceErrorCode = "SOURCE_AUTH_FAILED"

	// WatchFailed indicates the watch subsystem (fsnotify, polling) failed
	// after the initial seed completed.
	WatchFailed SourceErrorCode = "WATCH_FAILED"
)

// SourceError describes the most recent asynchronous failure for a source
// instance. Cleared (nil) when the source recovers and is reporting healthy.
type SourceError struct {
	Code      SourceErrorCode `json:"code"`
	Message   string          `json:"message"`
	Timestamp time.Time       `json:"timestamp"`
}

// Schema implements message.Payload.
func (p *StatusPayload) Schema() message.Type { return StatusType }

// Validate implements message.Payload.
func (p *StatusPayload) Validate() error { return nil }

// MarshalJSON implements json.Marshaler.
func (p *StatusPayload) MarshalJSON() ([]byte, error) {
	type Alias StatusPayload
	return json.Marshal((*Alias)(p))
}

// UnmarshalJSON implements json.Unmarshaler.
func (p *StatusPayload) UnmarshalJSON(data []byte) error {
	type Alias StatusPayload
	return json.Unmarshal(data, (*Alias)(p))
}
