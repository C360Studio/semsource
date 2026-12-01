// Package image implements the Handler for image file sources.
package image

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // register GIF decoder
	_ "image/jpeg" // register JPEG decoder
	_ "image/png"  // register PNG decoder
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/c360studio/semengine/storage"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/handler/internal/mediaroots"
	"github.com/c360studio/semsource/internal/inroot"
)

// sourceTypeKey is the config source type key for image sources.
const sourceTypeKey = "image"

// defaultExtensions lists the file extensions Handler will process.
var defaultExtensions = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".webp": true,
	".svg":  true,
}

// propStoreFault marks a RawEntity whose binary or thumbnail write failed,
// so its state lacks a reference it normally carries. It is not a fact: no
// entity builder reads it into a triple.
const propStoreFault = "store_fault"

// StoreFaulted reports whether a store write failed for any of entities. A
// state built from such an entity is missing a storage or thumbnail
// reference, so its publish must not be reconciled (#336).
func StoreFaulted(entities []handler.RawEntity) bool {
	for _, e := range entities {
		if faulted, _ := e.Properties[propStoreFault].(bool); faulted {
			return true
		}
	}
	return false
}

// Handler handles image file sources.
// It implements handler.SourceHandler.
type Handler struct {
	store       storage.Store // nil = no binary storage (metadata only)
	storeBucket string        // ObjectStore bucket name for StorageReference
	logger      *slog.Logger
	// authority is the effective deployment authority used when building EntityState values
	// via IngestEntityStates and enrichEvent. Empty disables the typed path.
	authority entityid.Authority

	// refused counts files, on seed and on watch, skipped because their ID
	// cannot fit the entity-ID limit even hashed (see RefusedCount).
	refused atomic.Int64
}

// RefusedCount returns how many files the handler has refused because their
// ID could not fit, so the owning component can report them: a refused file
// publishes nothing, so no other count shows it. A nil handler has refused
// nothing.
func (h *Handler) RefusedCount() int64 {
	if h == nil {
		return 0
	}
	return h.refused.Load()
}

// Option is a functional option for configuring an Handler.
type Option func(*Handler)

// WithStore sets the binary storage backend. When nil (the default), the
// handler records metadata triples only and skips binary storage.
func WithStore(s storage.Store, bucket ...string) Option {
	return func(h *Handler) {
		h.store = s
		if len(bucket) > 0 {
			h.storeBucket = bucket[0]
		}
	}
}

// WithLogger sets a custom structured logger on the handler.
func WithLogger(l *slog.Logger) Option {
	return func(h *Handler) { h.logger = l }
}

// WithAuthority sets the effective deployment authority used when building typed EntityState
// values via IngestEntityStates and Watch enrichment.
func WithAuthority(authority entityid.Authority) Option {
	return func(h *Handler) { h.authority = authority }
}

// New returns a ready-to-use Handler configured by the provided options.
// Calling New() with no options is equivalent to the former New() behaviour:
// metadata-only mode with the default slog logger.
func New(opts ...Option) *Handler {
	h := &Handler{}
	for _, opt := range opts {
		opt(h)
	}
	if h.logger == nil {
		h.logger = slog.Default()
	}
	return h
}

// SourceType returns the handler type identifier as used in semsource.json.
func (h *Handler) SourceType() string {
	return sourceTypeKey
}

// Supports returns true when cfg describes an "image" source.
func (h *Handler) Supports(cfg handler.SourceConfig) bool {
	return cfg.GetType() == sourceTypeKey
}

// resolvePaths returns the effective set of root paths to process for cfg.
// When GetPaths() is non-empty it is used directly; otherwise the single
// GetPath() value is returned as a one-element slice. An error is returned
// when both are empty so callers receive a clear diagnostic.
func resolvePaths(cfg handler.SourceConfig) ([]string, error) {
	if paths := cfg.GetPaths(); len(paths) > 0 {
		return paths, nil
	}
	p := cfg.GetPath()
	if p == "" {
		return nil, fmt.Errorf("image handler: no paths configured (GetPaths is empty and GetPath is empty)")
	}
	return []string{p}, nil
}

// Ingest walks every path in cfg, reads each supported image file, and
// returns a RawEntity per file. It respects ctx cancellation.
func (h *Handler) Ingest(ctx context.Context, cfg handler.SourceConfig) ([]handler.RawEntity, error) {
	var entities []handler.RawEntity
	err := h.ingest(ctx, cfg, h.authority, func(_ string, e handler.RawEntity) {
		entities = append(entities, e)
	})
	if err != nil {
		return nil, err
	}
	return entities, nil
}

// ingest walks every root of cfg and hands each file's entity, with the root
// it came from, to emit. Roots that share a system are refused before any
// file is read.
func (h *Handler) ingest(ctx context.Context, cfg handler.SourceConfig, authority entityid.Authority, emit func(root string, e handler.RawEntity)) error {
	roots, err := resolvePaths(cfg)
	if err != nil {
		return err
	}
	if err := mediaroots.CheckSystems("image", roots); err != nil {
		return err
	}

	for _, root := range roots {
		skipped, err := inroot.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}

			ext := strings.ToLower(filepath.Ext(path))
			if !defaultExtensions[ext] {
				return nil
			}

			entity, err := h.ingestFile(ctx, path, root, authority)
			if err != nil {
				// Non-fatal: skip unreadable or malformed files and continue.
				return nil
			}
			emit(root, entity)
			return nil
		})
		if err != nil {
			return fmt.Errorf("image handler: walk %q: %w", root, err)
		}
		inroot.Report(h.logger, root, skipped)
	}

	return nil
}

// ingestFile reads a single image file and constructs its RawEntity.
// When the handler has a store configured, it also persists the binary content
// and attempts to generate and store a thumbnail.
//
// The instance is the encoded path within root, built before the file is
// read, so a file whose ID cannot fit is refused before anything is stored.
func (h *Handler) ingestFile(ctx context.Context, path, root string, authority entityid.Authority) (handler.RawEntity, error) {
	relPath, _ := filepath.Rel(root, path)
	system := entityid.SystemSlug(root)
	id, instance, err := mediaroots.ID(authority, system, "image", relPath)
	if err != nil {
		h.refused.Add(1)
		h.logger.Warn("image handler: skipping file whose entity ID cannot fit", "path", path, "error", err)
		return handler.RawEntity{}, fmt.Errorf("image %q: %w", path, err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return handler.RawEntity{}, fmt.Errorf("read %q: %w", path, err)
	}

	hash := contentHash(content)

	ext := filepath.Ext(path)
	mimeType := mimeForExt(ext)
	format := formatForExt(ext)
	fileSize := int64(len(content))

	width, height := imageDimensions(path)

	entity := handler.RawEntity{
		SourceType: handler.SourceTypeImage,
		Domain:     handler.DomainMedia,
		System:     system,
		EntityType: "image",
		Instance:   instance,
		Properties: map[string]any{
			"media_type": "image",
			"file_path":  relPath,
			"mime_type":  mimeType,
			"file_hash":  hash,
			"width":      width,
			"height":     height,
			"file_size":  fileSize,
			"format":     format,
		},
	}

	// When a store is configured, persist the binary content and attempt
	// thumbnail generation. Both operations are non-fatal: failures are logged
	// and the entity is still returned with its metadata properties intact.
	if h.store != nil {
		storageKey := mediaroots.BlobKey("images", id, "original")
		if err := h.store.Put(ctx, storageKey, content); err != nil {
			h.logger.Warn("failed to store image binary", "path", path, "error", err)
			entity.Properties[propStoreFault] = true
		} else {
			entity.Properties["storage_ref"] = storageKey

			thumbKey, err := h.generateAndStoreThumbnail(ctx, content, path, id)
			if err == nil && thumbKey != "" {
				entity.Properties["thumbnail_ref"] = thumbKey
			}
			// A decode or encode failure repeats for the same bytes, so only
			// a failed write is a fault.
			if errors.Is(err, errThumbnailStore) {
				entity.Properties[propStoreFault] = true
			}
		}
	}

	return entity, nil
}

// imageDimensions returns the pixel width and height of the image at path.
// For SVG and WebP files, which require special decoders not in the standard
// library, it returns (0, 0). Returns (0, 0) on any decode error.
func imageDimensions(path string) (width, height int) {
	ext := strings.ToLower(filepath.Ext(path))
	// SVG is XML-based; WebP is not supported by the standard library decoders.
	if ext == ".svg" || ext == ".webp" {
		return 0, 0
	}

	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()

	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// contentHash returns the hex-encoded SHA-256 of b.
func contentHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// mimeForExt returns the MIME type for known image extensions.
func mimeForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	default:
		return "application/octet-stream"
	}
}

// formatForExt returns the format name for known image extensions.
func formatForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "jpeg"
	default:
		return strings.TrimPrefix(strings.ToLower(ext), ".")
	}
}
