package video

import (
	"context"
	"time"

	"github.com/c360studio/semengine/message"

	semvocab "github.com/c360studio/semengine/vocabulary"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// Entity is a fully-typed video entity that produces triples using
// canonical vocabulary predicates, bypassing the normalizer entirely.
type Entity struct {
	ID            string
	FilePath      string
	MimeType      string
	FileHash      string
	FileSize      int64
	Format        string
	Duration      float64
	FrameRate     float64
	Width         int
	Height        int
	Codec         string
	Bitrate       int
	KeyframeCount int
	// KeyframeExtraction is the latest extraction's outcome: ok, failed or
	// skipped (source.KeyframeExtraction*).
	KeyframeExtraction string
	// Keyframes are the IDs of the keyframes published with this video,
	// present only after an ok extraction (D5).
	Keyframes   []string
	StorageRef  string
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
		{Subject: e.ID, Predicate: source.MediaType, Object: "video", Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaFilePath, Object: e.FilePath, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaMimeType, Object: e.MimeType, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaFileHash, Object: e.FileHash, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaFileSize, Object: e.FileSize, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaFormat, Object: e.Format, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaDuration, Object: e.Duration, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaFrameRate, Object: e.FrameRate, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaWidth, Object: e.Width, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaHeight, Object: e.Height, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaCodec, Object: e.Codec, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaBitrate, Object: e.Bitrate, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaKeyframeCount, Object: e.KeyframeCount, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaStorageRef, Object: e.StorageRef, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaKeyframeExtraction, Object: e.KeyframeExtraction, Source: src, Confidence: 1.0},
	}
	// The staleness pass judges each keyframe against this list, so it names
	// exactly the keyframes published with the video.
	for _, kf := range e.Keyframes {
		triples = append(triples, message.Triple{
			Subject: e.ID, Predicate: source.MediaKeyframe, Object: kf,
			Datatype: message.EntityReferenceDatatype, Source: src, Confidence: 1.0,
		})
	}
	return triples
}

// EntityState converts the Entity to a handler.EntityState for graph publication.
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

// KeyframeEntity is a fully-typed keyframe entity that produces triples using
// canonical vocabulary predicates, bypassing the normalizer entirely.
type KeyframeEntity struct {
	ID string
	// FilePath is the video's root-relative path, so the keyframe goes stale
	// with its video (D4).
	FilePath string
	// TimeMicros is the frame's source presentation time in microseconds,
	// the time its ID encodes (D6).
	TimeMicros int64
	FrameIndex int
	Width      int
	Height     int
	StorageRef string
	// VideoID is the parent video entity ID — stored as a relationship triple.
	VideoID     string
	System      string
	Org         string
	IndexedAt   time.Time
	StoreBucket string // ObjectStore bucket name for typed StorageReference
}

// Triples converts the KeyframeEntity to a slice of message.Triple for graph storage.
// Triples carry no Timestamp: graph-ingest stamps the envelope time, which
// is what lets a reconcile identify this write in the stored state (#336).
func (e *KeyframeEntity) Triples() []message.Triple {
	src := entityid.PlatformSemsource
	triples := []message.Triple{
		{Subject: e.ID, Predicate: source.MediaType, Object: "keyframe", Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaFilePath, Object: e.FilePath, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaTimestamp, Object: e.TimeMicros, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaFrameIndex, Object: e.FrameIndex, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaWidth, Object: e.Width, Source: src, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.MediaHeight, Object: e.Height, Source: src, Confidence: 1.0},
	}
	if e.StorageRef != "" {
		triples = append(triples, message.Triple{
			Subject: e.ID, Predicate: source.MediaStorageRef, Object: e.StorageRef,
			Source: src, Confidence: 1.0,
		})
	}
	// Relationship triple: this keyframe belongs to its parent video entity.
	if e.VideoID != "" {
		triples = append(triples, message.Triple{
			Subject:    e.ID,
			Predicate:  source.MediaKeyframeOf,
			Object:     e.VideoID,
			Datatype:   message.EntityReferenceDatatype,
			Source:     src,
			Confidence: 1.0,
		})
	}
	return triples
}

// EntityState converts the KeyframeEntity to a handler.EntityState for graph publication.
func (e *KeyframeEntity) EntityState() *handler.EntityState {
	state := &handler.EntityState{
		ID:              e.ID,
		Triples:         e.Triples(),
		UpdatedAt:       e.IndexedAt,
		IndexingProfile: semvocab.IndexingProfileTrace,
	}
	if e.StorageRef != "" && e.StoreBucket != "" {
		state.StorageRef = &message.StorageReference{
			StorageInstance: e.StoreBucket,
			Key:             e.StorageRef,
			ContentType:     "image/jpeg", // keyframes are always JPEG
		}
	}
	return state
}

// videoEntityFromRaw converts a RawEntity with EntityType "video" produced by
// ingestFile into a typed Entity using canonical vocabulary predicates.
// The system slug is taken from RawEntity.System (already set by ingestFile).
func videoEntityFromRaw(authority entityid.Authority, storeBucket string, r handler.RawEntity, now time.Time) *Entity {
	ve := &Entity{
		// ingestFile built the instance with BuildEncoded under this
		// authority, so the ID fits and Build passes it through unchanged.
		ID:          authority.Build(r.System, "media", "video", r.Instance),
		System:      r.System,
		Org:         authority.Org,
		IndexedAt:   now,
		StoreBucket: storeBucket,
	}
	if v, ok := r.Properties["file_path"].(string); ok {
		ve.FilePath = v
	}
	if v, ok := r.Properties["mime_type"].(string); ok {
		ve.MimeType = v
	}
	if v, ok := r.Properties["file_hash"].(string); ok {
		ve.FileHash = v
	}
	if v, ok := r.Properties["file_size"].(int64); ok {
		ve.FileSize = v
	}
	if v, ok := r.Properties["format"].(string); ok {
		ve.Format = v
	}
	if v, ok := r.Properties["duration"].(float64); ok {
		ve.Duration = v
	}
	if v, ok := r.Properties["frame_rate"].(float64); ok {
		ve.FrameRate = v
	}
	if v, ok := r.Properties["width"].(int); ok {
		ve.Width = v
	}
	if v, ok := r.Properties["height"].(int); ok {
		ve.Height = v
	}
	if v, ok := r.Properties["codec"].(string); ok {
		ve.Codec = v
	}
	if v, ok := r.Properties["bitrate"].(int); ok {
		ve.Bitrate = v
	}
	if v, ok := r.Properties["keyframe_count"].(int); ok {
		ve.KeyframeCount = v
	}
	if v, ok := r.Properties["keyframe_extraction"].(string); ok {
		ve.KeyframeExtraction = v
	}
	if v, ok := r.Properties["storage_ref"].(string); ok {
		ve.StorageRef = v
	}
	return ve
}

// keyframeEntityFromRaw converts a RawEntity with EntityType "keyframe" produced
// by ingestFile into a typed KeyframeEntity. videoID is the fully-qualified
// entity ID of the parent video, used to emit the keyframe_of relationship triple.
func keyframeEntityFromRaw(authority entityid.Authority, videoID, storeBucket string, r handler.RawEntity, now time.Time) *KeyframeEntity {
	ke := &KeyframeEntity{
		ID:          authority.Build(r.System, "media", "keyframe", r.Instance),
		VideoID:     videoID,
		System:      r.System,
		Org:         authority.Org,
		IndexedAt:   now,
		StoreBucket: storeBucket,
	}
	if v, ok := r.Properties["file_path"].(string); ok {
		ke.FilePath = v
	}
	if v, ok := r.Properties["timestamp"].(int64); ok {
		ke.TimeMicros = v
	}
	if v, ok := r.Properties["frame_index"].(int); ok {
		ke.FrameIndex = v
	}
	if v, ok := r.Properties["width"].(int); ok {
		ke.Width = v
	}
	if v, ok := r.Properties["height"].(int); ok {
		ke.Height = v
	}
	if v, ok := r.Properties["storage_ref"].(string); ok {
		ke.StorageRef = v
	}
	return ke
}

// IngestEntityStates walks every path in cfg, extracts video and keyframe
// entities, and returns fully-typed EntityState values with vocabulary-predicate
// triples — bypassing the normalizer entirely. The authority parameter is the
// effective deployment authority used in the 6-part entity ID.
func (h *Handler) IngestEntityStates(ctx context.Context, cfg handler.SourceConfig, authority entityid.Authority) ([]*handler.EntityState, error) {
	if err := authority.Validate(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	var states []*handler.EntityState
	err := h.ingest(ctx, cfg, authority, func(root string, video handler.RawEntity, keyframes []handler.RawEntity) {
		states = append(states, entityStates(authority, h.storeBucket, root, video, keyframes, now)...)
	})
	if err != nil {
		return nil, err
	}
	return states, nil
}

// entityStates builds one video's state, first, and its keyframes' states.
// Each keyframe arrives with its own video, so its parent is that video's ID,
// and the video references exactly the keyframes built here: keyframes exist
// only after an ok extraction, so a failed one references none.
func entityStates(authority entityid.Authority, storeBucket, root string, video handler.RawEntity,
	keyframes []handler.RawEntity, now time.Time) []*handler.EntityState {
	ve := videoEntityFromRaw(authority, storeBucket, video, now)
	states := make([]*handler.EntityState, 1, 1+len(keyframes))
	for _, kf := range keyframes {
		ke := keyframeEntityFromRaw(authority, ve.ID, storeBucket, kf, now)
		ve.Keyframes = append(ve.Keyframes, ke.ID)
		ks := ke.EntityState()
		ks.Root = root
		states = append(states, ks)
	}
	vs := ve.EntityState()
	vs.Root = root
	states[0] = vs
	return states
}
