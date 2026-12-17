package sourcemanifest

import (
	"time"
)

// PredicateSchemaPayload advertises the predicates emitted by each source type
// with semantic role classification. Served on graph.query.predicates
// and over HTTP.
type PredicateSchemaPayload struct {
	Sources   []SourcePredicateSchema `json:"sources"`
	Timestamp time.Time               `json:"timestamp"`
}

// SourcePredicateSchema describes the predicates a source type emits.
type SourcePredicateSchema struct {
	SourceType string                `json:"source_type"`
	Predicates []PredicateDescriptor `json:"predicates"`
}

// PredicateDescriptor describes a single predicate with its semantic role.
type PredicateDescriptor struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	DataType    string `json:"data_type"`
	Role        string `json:"role"` // "identity", "content", "location", "relationship", "metric", "metadata"
}
