package sourcemanifest

import (
	"time"
)

// ManifestPayload describes the configured sources for this SemSource instance.
// Served on graph.query.sources and over HTTP.
type ManifestPayload struct {
	Namespace string           `json:"namespace"`
	Sources   []ManifestSource `json:"sources"`
	Timestamp time.Time        `json:"timestamp"`
}
