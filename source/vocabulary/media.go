package source

import "github.com/c360studio/semengine/vocabulary"

// Media predicates for image and video resources ingested by SemSource.
// Phase 1 covers image support. Phase 2 (video + keyframe) predicates are
// defined and registered here but remain unused until the media handler lands.
const (
	// MediaType is the media entity type discriminator.
	// Values: "image", "video", "keyframe", "audio", "binary" (see MediaTypeValue)
	MediaType = "source.media.type"

	// MediaMimeType is the MIME type of the media file.
	// Values: image/jpeg, image/png, image/webp, image/gif, video/mp4, etc.
	MediaMimeType = "source.media.mime-type"

	// MediaWidth is the pixel width of the image or video frame.
	MediaWidth = "source.media.width"

	// MediaHeight is the pixel height of the image or video frame.
	MediaHeight = "source.media.height"

	// MediaFilePath is the original file path of the media asset.
	MediaFilePath = "source.media.file-path"

	// MediaFileHash is the content hash of the media file for staleness detection.
	// Format: hex-encoded SHA256.
	MediaFileHash = "source.media.file-hash"

	// MediaFileSize is the file size in bytes.
	MediaFileSize = "source.media.file-size"

	// MediaFormat is the container or encoding format.
	// Values: jpeg, png, webp, gif, mp4, webm, mov, etc.
	MediaFormat = "source.media.format"

	// MediaStorageRef is the storage URL or object key where the media asset is stored.
	// For local deployments this is a file:// URI; for cloud it is a bucket URL.
	MediaStorageRef = "source.media.storage-ref"

	// MediaThumbnailRef is the storage URL or object key for the generated thumbnail.
	// Present on image and video entities; absent on keyframe entities.
	MediaThumbnailRef = "source.media.thumbnail-ref"

	// MediaByteRange is the inclusive-exclusive byte range covered by an
	// extraction or storage proof.
	MediaByteRange = "source.media.byte-range"

	// MediaExtractionFinding is a format-neutral extraction/proof finding.
	MediaExtractionFinding = "source.media.extraction-finding"
)

// Video predicates — Phase 2.
// These constants and registrations are defined now for schema stability
// but are not consumed until the video ingestion handler is implemented.
const (
	// MediaDuration is the video duration in seconds.
	// Phase 2: video ingestion only.
	MediaDuration = "source.media.duration"

	// MediaFrameRate is the video frame rate in frames per second.
	// Phase 2: video ingestion only.
	MediaFrameRate = "source.media.frame-rate"

	// MediaCodec is the video codec identifier.
	// Values: h264, h265, vp9, av1, etc.
	// Phase 2: video ingestion only.
	MediaCodec = "source.media.codec"

	// MediaBitrate is the average bitrate in kilobits per second.
	// Phase 2: video ingestion only.
	MediaBitrate = "source.media.bitrate"

	// MediaKeyframeCount is the number of keyframes extracted from the video.
	// Phase 2: video ingestion only.
	MediaKeyframeCount = "source.media.keyframe-count"
)

// Keyframe predicates — Phase 2.
// Used on entities of type MediaTypeKeyframe extracted from video assets.
const (
	// MediaTimestamp is the source presentation time of the frame this keyframe
	// was extracted from, in whole microseconds: the time its ID encodes.
	MediaTimestamp = "source.media.timestamp"

	// MediaFrameIndex is the zero-based frame index within the video.
	// Phase 2: keyframe extraction only.
	MediaFrameIndex = "source.media.frame-index"

	// MediaKeyframeOf links a keyframe entity to its parent video entity.
	// Phase 2: keyframe extraction only.
	MediaKeyframeOf = "source.media.keyframe-of"

	// MediaKeyframeExtraction records the outcome of a video's latest keyframe
	// extraction: KeyframeExtractionOK, KeyframeExtractionFailed or
	// KeyframeExtractionSkipped. Only an ok extraction is evidence of which
	// keyframes the video has (entity-staleness).
	MediaKeyframeExtraction = "source.media.keyframe-extraction"

	// MediaKeyframe references one current keyframe of a video. A video
	// carries one per keyframe of its latest extraction, and only when that
	// extraction was ok.
	MediaKeyframe = "source.media.keyframe"

	// MediaKeyframePublication names the source publish that supplied a
	// video's stored keyframe listing: an opaque stamp, fresh for each
	// publish that starts or continues a pending keyframe change, carried in
	// the same write as the references and count. video-source reads it back
	// to know the graph applied its own publish, not an earlier one with an
	// equal listing (entity-staleness, D5).
	MediaKeyframePublication = "source.media.keyframe-publication"
)

// Values of MediaKeyframeExtraction.
const (
	// KeyframeExtractionOK: every selected frame was written, read and timed.
	KeyframeExtractionOK = "ok"
	// KeyframeExtractionFailed: ffmpeg failed, or a frame was missing,
	// unreadable, untimed or shared its time with another.
	KeyframeExtractionFailed = "failed"
	// KeyframeExtractionSkipped: ffmpeg is not installed.
	KeyframeExtractionSkipped = "skipped"
)

// Audio-specific predicates.
const (
	// MediaSampleRate is the audio sample rate in Hz.
	MediaSampleRate = "source.media.sample-rate"

	// MediaChannels is the number of audio channels (1=mono, 2=stereo, etc.).
	MediaChannels = "source.media.channels"

	// MediaBitDepth is the audio bit depth (bits per sample).
	MediaBitDepth = "source.media.bit-depth"
)

// Vision predicates — populated by the VisionProcessor in consumer flows.
// These predicates are appended to media entities after ML analysis; they are
// never set by the ingest handlers themselves.
const (
	// MediaVisionLabels are the ML-detected labels or tags for the media asset.
	// Stored as a JSON array of strings.
	MediaVisionLabels = "source.media.vision-labels"

	// MediaVisionDescription is a natural-language description generated by
	// the vision model.
	MediaVisionDescription = "source.media.vision-description"

	// MediaVisionConfidence is the overall analysis confidence score (0.0–1.0)
	// returned by the vision model.
	MediaVisionConfidence = "source.media.vision-confidence"

	// MediaVisionObjects is a JSON-encoded array of DetectedObject values,
	// each carrying a label, confidence, and optional bounding box.
	MediaVisionObjects = "source.media.vision-objects"

	// MediaVisionText is OCR-extracted text found within the media asset.
	// Only present when the vision model returns non-empty text.
	MediaVisionText = "source.media.vision-text"

	// MediaVisionModel is the model identifier (e.g. "claude-3-5-sonnet") that
	// produced the vision analysis result.
	MediaVisionModel = "source.media.vision-model"
)

// registerMediaPredicates registers all media predicates with the vocabulary.
// Called from the init() in predicates.go so that all source predicates are
// initialised in a single well-known location.
func registerMediaPredicates() {
	// --- Phase 1: image predicates ---

	vocabulary.Register(MediaType,
		vocabulary.WithDescription("Media entity type discriminator: image, video, keyframe, audio, binary"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(MaNamespace+"hasMediaType"))

	vocabulary.Register(MediaMimeType,
		vocabulary.WithDescription("MIME type of the media file (image/jpeg, video/mp4, etc.)"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(DcFormat))

	vocabulary.Register(MediaWidth,
		vocabulary.WithDescription("Pixel width of the image or video frame"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI("https://schema.org/width"))

	vocabulary.Register(MediaHeight,
		vocabulary.WithDescription("Pixel height of the image or video frame"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI("https://schema.org/height"))

	vocabulary.Register(MediaFilePath,
		vocabulary.WithDescription("Original file path of the media asset"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(Namespace+"mediaFilePath"))

	vocabulary.Register(MediaFileHash,
		vocabulary.WithDescription("Hex-encoded SHA256 content hash for staleness detection"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(Namespace+"mediaFileHash"))

	vocabulary.Register(MediaFileSize,
		vocabulary.WithDescription("File size in bytes"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI("https://schema.org/contentSize"))

	vocabulary.Register(MediaFormat,
		vocabulary.WithDescription("Container or encoding format: jpeg, png, webp, mp4, webm, etc."),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(MaNamespace+"hasFormat"))

	vocabulary.Register(MediaStorageRef,
		vocabulary.WithDescription("Storage URL or object key where the media asset is persisted"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI("https://schema.org/contentUrl"))

	vocabulary.Register(MediaThumbnailRef,
		vocabulary.WithDescription("Storage URL or object key for the generated thumbnail"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI("https://schema.org/thumbnail"))

	vocabulary.Register(MediaByteRange,
		vocabulary.WithDescription("Inclusive-exclusive byte range covered by extraction or storage proof"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(Namespace+"mediaByteRange"))

	vocabulary.Register(MediaExtractionFinding,
		vocabulary.WithDescription("Format-neutral extraction or storage proof finding"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(Namespace+"mediaExtractionFinding"))

	// --- Phase 2: video predicates ---
	// Registered now for schema stability; unused until video handler is implemented.

	vocabulary.Register(MediaDuration,
		vocabulary.WithDescription("Video duration in seconds (Phase 2: video ingestion only)"),
		vocabulary.WithDataType("float"),
		vocabulary.WithIRI(MaNamespace+"duration"))

	vocabulary.Register(MediaFrameRate,
		vocabulary.WithDescription("Video frame rate in frames per second (Phase 2: video ingestion only)"),
		vocabulary.WithDataType("float"),
		vocabulary.WithIRI(MaNamespace+"frameRate"))

	vocabulary.Register(MediaCodec,
		vocabulary.WithDescription("Video codec identifier: h264, h265, vp9, av1, etc. (Phase 2: video ingestion only)"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(MaNamespace+"hasCompression"))

	vocabulary.Register(MediaBitrate,
		vocabulary.WithDescription("Average bitrate in kilobits per second (Phase 2: video ingestion only)"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI(MaNamespace+"averageBitRate"))

	vocabulary.Register(MediaKeyframeCount,
		vocabulary.WithDescription("Number of keyframes extracted from the video (Phase 2: video ingestion only)"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI(Namespace+"keyframeCount"))

	// --- Phase 2: keyframe predicates ---

	vocabulary.Register(MediaTimestamp,
		vocabulary.WithDescription("Source presentation time of the keyframe's frame, in whole microseconds"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI(Namespace+"mediaTimestamp"))

	vocabulary.Register(MediaFrameIndex,
		vocabulary.WithDescription("Zero-based frame index within the video (Phase 2: keyframe extraction only)"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI(Namespace+"mediaFrameIndex"))

	vocabulary.Register(MediaKeyframeOf,
		vocabulary.WithDescription("Links a keyframe entity to its parent video entity"),
		vocabulary.WithDataType("entity_id"),
		vocabulary.WithIRI(Namespace+"keyframeOf"))

	vocabulary.Register(MediaKeyframeExtraction,
		vocabulary.WithDescription("Outcome of the video's latest keyframe extraction: ok, failed, or skipped"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(Namespace+"keyframeExtraction"))

	vocabulary.Register(MediaKeyframePublication,
		vocabulary.WithDescription("Opaque stamp of the source publish that supplied the video's stored keyframe listing"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(Namespace+"keyframePublication"))

	vocabulary.Register(MediaKeyframe,
		vocabulary.WithDescription("Links a video to one keyframe of its latest successful extraction"),
		vocabulary.WithDataType("entity_id"),
		vocabulary.WithIRI(Namespace+"hasKeyframe"))

	// --- Audio predicates ---

	vocabulary.Register(MediaSampleRate,
		vocabulary.WithDescription("Audio sample rate in Hz (e.g. 44100, 48000)"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI(MaNamespace+"samplingRate"))

	vocabulary.Register(MediaChannels,
		vocabulary.WithDescription("Number of audio channels: 1=mono, 2=stereo, etc."),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI(MaNamespace+"hasNumberOfTracks"))

	vocabulary.Register(MediaBitDepth,
		vocabulary.WithDescription("Audio bit depth (bits per raw sample)"),
		vocabulary.WithDataType("int"),
		vocabulary.WithIRI(Namespace+"audioBitDepth"))

	// --- Vision predicates (populated by VisionProcessor, not ingest handlers) ---

	vocabulary.Register(MediaVisionLabels,
		vocabulary.WithDescription("ML-detected labels/tags as a JSON array of strings"),
		vocabulary.WithDataType("json"),
		vocabulary.WithIRI(Namespace+"visionLabels"))

	vocabulary.Register(MediaVisionDescription,
		vocabulary.WithDescription("Natural-language description generated by the vision model"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(Namespace+"visionDescription"))

	vocabulary.Register(MediaVisionConfidence,
		vocabulary.WithDescription("Overall vision analysis confidence score (0.0–1.0)"),
		vocabulary.WithDataType("float"),
		vocabulary.WithIRI(Namespace+"visionConfidence"))

	vocabulary.Register(MediaVisionObjects,
		vocabulary.WithDescription("JSON-encoded array of detected objects with labels, confidence, and bounding boxes"),
		vocabulary.WithDataType("json"),
		vocabulary.WithIRI(Namespace+"visionObjects"))

	vocabulary.Register(MediaVisionText,
		vocabulary.WithDescription("OCR-extracted text from the media asset (present only when non-empty)"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(Namespace+"visionText"))

	vocabulary.Register(MediaVisionModel,
		vocabulary.WithDescription("Model identifier that produced the vision analysis result"),
		vocabulary.WithDataType("string"),
		vocabulary.WithIRI(Namespace+"visionModel"))
}
