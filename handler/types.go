package handler

import (
	"time"

	"github.com/c360studio/semengine/message"
)

// SourceType constants for supported handler kinds.
const (
	SourceTypeGit    = "git"
	SourceTypeAST    = "ast"
	SourceTypeDoc    = "doc"
	SourceTypeConfig = "config"
	SourceTypeURL    = "url"
	SourceTypeImage  = "image"
	SourceTypeVideo  = "video"
	SourceTypeAudio  = "audio"
)

// Domain constants for entity domain classification.
const (
	DomainGolang = "golang"
	DomainGit    = "git"
	DomainWeb    = "web"
	DomainConfig = "config"
	DomainMedia  = "media"
)

// RawEntity is an untyped entity record a source handler extracts before it
// builds governed EntityState values. Nothing converts RawEntity values to
// triples generically. Its live consumers are the media handlers
// (handler/image, handler/audio, handler/video), which build one per file in
// ingestFile, plus one per extracted video keyframe, and convert each to an
// EntityState with their own *FromRaw functions, and the image, audio and video source processors, which read
// ChangeEvent.Entities only through those handlers' StoreFaulted. The AST,
// config-file and git handlers also build RawEntity values, from
// SourceHandler.Ingest and on their watch events, but no processor reads them.
type RawEntity struct {
	// SourceType identifies the handler that produced this entity (git, ast, doc, config, url).
	SourceType string

	// Domain is the semantic domain for this entity (golang, git, web, config).
	Domain string

	// System is the canonical source system with dots/slashes replaced by dashes
	// (e.g. "github.com-acme-gcs").
	System string

	// EntityType is the entity kind (function, commit, doc, file, dependency, etc.).
	EntityType string

	// Instance is the symbol name, SHA, content hash, or other intrinsic identifier.
	Instance string

	// Properties holds source-specific metadata. Values must be JSON-serializable.
	// A media handler's *FromRaw function reads the keys it knows by name;
	// no consumer turns the remaining keys into triples.
	Properties map[string]any

	// Edges are directed relationships expressed as instance hints. No
	// production consumer resolves them: handlers that publish relationships
	// build relationship triples directly in their EntityState values.
	Edges []RawEdge
}

// RawEdge is a directed relationship between two RawEntity values, named by
// instance-level hints (symbol names, SHAs, paths) instead of full entity IDs.
// No production consumer resolves the hints to entity IDs.
type RawEdge struct {
	// FromHint is the Instance-level hint for the source entity.
	FromHint string

	// ToHint is the Instance-level hint for the target entity.
	ToHint string

	// EdgeType describes the relationship (calls, imports, depends, documents, etc.).
	EdgeType string

	// ToType overrides the target entity type when constructing the ToID.
	// When empty, the source entity's EntityType is used (same-type edge).
	ToType string

	// Weight is an optional edge strength. Zero means unweighted.
	Weight float64
}

// ChangeOperation describes the kind of filesystem or source change.
type ChangeOperation string

const (
	// OperationCreate signals a new entity was created (new file, new commit, etc.).
	OperationCreate ChangeOperation = "create"

	// OperationModify signals an existing entity was modified.
	OperationModify ChangeOperation = "modify"

	// OperationDelete signals an entity was removed. Entities and EntityStates
	// are empty: Path is the signal. What happens to the entities read from
	// Path is up to each source processor.
	OperationDelete ChangeOperation = "delete"
)

// EntityState is a handler-level entity ready for direct graph publication.
// Handlers build typed entity structs and populate this type so processors
// can convert it directly to graph.EntityPayload.
type EntityState struct {
	// ID is the fully-qualified 6-part entity identifier.
	ID string

	// Triples are the semantic property and relationship triples for this entity.
	Triples []message.Triple

	// UpdatedAt is when the entity was last observed / indexed.
	UpdatedAt time.Time

	// StorageRef points to where the full content is stored in ObjectStore.
	// When set, large content (e.g. document body) lives in the store rather
	// than inline in a triple. Nil means all content is in Triples.
	StorageRef *message.StorageReference

	// IndexingProfile declares how SemStreams should treat this entity for
	// semantic indexing: content, control, signal, or trace.
	IndexingProfile string

	// Root is the configured source root the entity was read from, as
	// configured (not necessarily absolute). Not a graph fact: the source
	// derives its lifecycle owner key from it. Empty when the entity did not
	// come from a filesystem root.
	Root string

	// ReconcileFirstPublish asks a watching source to reconcile this entity's
	// first publish after a start, even though the source does not know its
	// content changed. Not a graph fact. Set only on config manifest roots,
	// whose listing must drop what a manifest stopped declaring while the
	// source was down (#421 D5).
	ReconcileFirstPublish bool
}

// ChangeEvent is emitted by a handler's Watch channel when a source change is detected.
type ChangeEvent struct {
	// Path is the filesystem path or URL that changed.
	Path string

	// Operation describes what happened at the path.
	Operation ChangeOperation

	// Timestamp is when the change was detected.
	Timestamp time.Time

	// Entities are the raw entities extracted from the changed source. Only
	// the image, audio and video processors read it, and only through their
	// handlers' StoreFaulted. Empty for delete operations, where the path
	// itself is the signal.
	Entities []RawEntity

	// EntityStates holds the typed entities processors publish. It is the
	// event's graph content; processors never derive states from Entities.
	EntityStates []*EntityState
}
