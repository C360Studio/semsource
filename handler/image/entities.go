package image

import (
	"context"
	"time"

	"github.com/c360studio/semengine/message"

	semvocab "github.com/c360studio/semengine/vocabulary"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// Entity is a fully-typed image entity that produces triples using
// canonical vocabulary predicates, bypassing the normalizer entirely.
type Entity struct {
	ID          string
	FilePath    string
	MimeType    string
	FileHash    string
	FileSize    int64
	Format      string
	Width       int
	Height      int
	StorageRef  string
	ThumbRef    string
	System      string
	Org         string
	IndexedAt   time.Time
	StoreBucket string // ObjectStore bucket name for typed StorageReference
}

// Triples converts the Entity to a slice of message.Triple for graph storage.
// Triples carry no Timestamp: graph-ingest stamps the envelope time, which
// is what lets a reconcile identify this write in the stored state (#336).
func (e *Entity) Triples() []message.Triple {
	src := entityid.PlatformSemsource
	triples := []message.Triple{
		{Subject: e.ID, Predicate: source.MediaType, Object: "image", Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaFilePath, Object: e.FilePath, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaMimeType, Object: e.MimeType, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaFileHash, Object: e.FileHash, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaFileSize, Object: e.FileSize, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaFormat, Object: e.Format, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaWidth, Object: e.Width, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaHeight, Object: e.Height, Source: src, Confidence: 1.0},
	}
	if e.StorageRef != "" {
		triples = append(triples, message.Triple{
			Subject: e.ID, Predicate: source.MediaStorageRef, Object: e.StorageRef,
			Source: src, Confidence: 1.0,
		})
	}
	if e.ThumbRef != "" {
		triples = append(triples, message.Triple{
			Subject: e.ID, Predicate: source.MediaThumbnailRef, Object: e.ThumbRef,
			Source: src, Confidence: 1.0,
		})
	}
	return triples
}

// EntityState converts the Entity to a handler.EntityState for graph publication.
// When StorageRef is set, the typed StorageReference is populated so downstream
// consumers (e.g. embedding worker) can access stored content via message.Storable.
func (e *Entity) EntityState() *handler.EntityState {
	state := &handler.EntityState{
		ID:              e.ID,
		Triples:         e.Triples(),
		UpdatedAt:       e.IndexedAt,
		IndexingProfile: semvocab.IndexingProfileControl,
	}
	if e.StorageRef != "" && e.StoreBucket != "" {
		state.StorageRef = &message.StorageReference{
			StorageInstance: e.StoreBucket,
			Key:             e.StorageRef,
			ContentType:     e.MimeType,
			Size:            e.FileSize,
		}
	}
	return state
}

// imageEntityFromRaw converts a RawEntity produced by ingestFile into a typed
// Entity using canonical vocabulary predicates. The system slug is derived
// from the root path that produced the entity (stored in RawEntity.System).
func imageEntityFromRaw(authority entityid.Authority, storeBucket string, r handler.RawEntity, now time.Time) *Entity {
	ie := &Entity{
		// ingestFile built the instance with BuildEncoded under this
		// authority, so the ID fits and Build passes it through unchanged.
		ID:          authority.Build(r.System, "media", "image", r.Instance),
		System:      r.System,
		Org:         authority.Org,
		IndexedAt:   now,
		StoreBucket: storeBucket,
	}
	if v, ok := r.Properties["file_path"].(string); ok {
		ie.FilePath = v
	}
	if v, ok := r.Properties["mime_type"].(string); ok {
		ie.MimeType = v
	}
	if v, ok := r.Properties["file_hash"].(string); ok {
		ie.FileHash = v
	}
	if v, ok := r.Properties["file_size"].(int64); ok {
		ie.FileSize = v
	}
	if v, ok := r.Properties["format"].(string); ok {
		ie.Format = v
	}
	if v, ok := r.Properties["width"].(int); ok {
		ie.Width = v
	}
	if v, ok := r.Properties["height"].(int); ok {
		ie.Height = v
	}
	if v, ok := r.Properties["storage_ref"].(string); ok {
		ie.StorageRef = v
	}
	if v, ok := r.Properties["thumbnail_ref"].(string); ok {
		ie.ThumbRef = v
	}
	return ie
}

// IngestEntityStates walks every path in cfg, reads each supported image file,
// and returns fully-typed EntityState values with vocabulary-predicate triples —
// bypassing the normalizer entirely. The authority parameter is the effective org/platform
// pair established at boot and used in the 6-part entity ID.
func (h *Handler) IngestEntityStates(ctx context.Context, cfg handler.SourceConfig, authority entityid.Authority) ([]*handler.EntityState, error) {
	if err := authority.Validate(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	var states []*handler.EntityState
	err := h.ingest(ctx, cfg, authority, func(root string, r handler.RawEntity) {
		state := imageEntityFromRaw(authority, h.storeBucket, r, now).EntityState()
		state.Root = root
		states = append(states, state)
	})
	if err != nil {
		return nil, err
	}
	return states, nil
}
