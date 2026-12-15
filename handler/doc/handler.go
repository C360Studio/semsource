// Package doc implements the doc Handler for markdown and plain-text document sources.
package doc

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/c360studio/semengine/storage"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/handler"
)

// Handler handles document sources (markdown, plain text).
// It implements handler.SourceHandler.
type Handler struct {
	// authority is the effective deployment authority used when building typed EntityState
	// values via IngestEntityStates and enrichEventEntityStates. When empty,
	// EntityStates are not populated on watch events.
	authority entityid.Authority

	// project, when non-empty, overrides the path-derived entity-ID system
	// slug. Submodule expansion depends on this: the same canonical project
	// must be registrable from every consumer's checkout path, and path
	// slugs would fork doc identity per checkout. Empty keeps today's
	// path-derived IDs byte-for-byte.
	project string

	// bodyStore / bodyInstance are the fusion verbatim-body store (ADR-062). Every
	// doc's passage is offloaded here (content-addressed) and wired to a single
	// CONTENT blob two ways: DocBodyStore/DocBodyKey triples (the fusion docs lens
	// hydrates by handle) and EntityState.StorageRef (graph-embedding fetches the
	// body via the shared StoreRegistry — ADR-063). When nil, content stays inline.
	bodyStore    storage.Store
	bodyInstance string

	// refused counts documents the walk skipped because one of their IDs
	// cannot fit the entity-ID limit even hashed (see RefusedCount).
	refused atomic.Int64
}

// RefusedCount returns how many documents IngestEntityStates has refused
// because an ID could not fit, so the owning component can count them. A nil
// handler has refused nothing.
func (h *Handler) RefusedCount() int64 {
	if h == nil {
		return 0
	}
	return h.refused.Load()
}

// Option is a functional option for configuring a Handler.
type Option func(*Handler)

// WithBodyStore sets the verbatim-body store for fusion hydration (ADR-062).
// When set, every document's passage is offloaded and the entity carries
// DocBodyStore/DocBodyKey triples plus a StorageRef so the fusion docs lens
// hydrates by handle and graph-embedding embeds the offloaded body. instance is
// the StorageReference.StorageInstance the resolver maps back to this store (the
// storage component instance name, e.g. "objectstore").
func WithBodyStore(s storage.Store, instance string) Option {
	return func(h *Handler) {
		h.bodyStore = s
		h.bodyInstance = instance
	}
}

// WithProject overrides the path-derived entity-ID system slug with an
// explicit project identity. See Handler.project.
func WithProject(project string) Option {
	return func(h *Handler) {
		h.project = project
	}
}

// New returns a ready-to-use Handler.
func New(opts ...Option) *Handler {
	h := &Handler{}
	for _, o := range opts {
		o(h)
	}
	return h
}

// NewWithAuthority returns a Handler that will populate EntityStates on watch
// events using the given effective deployment authority.
func NewWithAuthority(authority entityid.Authority, opts ...Option) *Handler {
	h := New(opts...)
	h.authority = authority
	return h
}

// system returns the entity-ID system slug for a walk root: the explicit
// project override when set, else the path-derived slug.
func (h *Handler) system(root string) string { return SystemSlug(h.project, root) }

// SystemSlug is the entity-ID system segment of the documents a root holds.
// Exported so a source scopes its staleness passes by the segment its
// documents carry: root is the configured form, not its absolute one (#457).
func SystemSlug(project, root string) string {
	if project != "" {
		return entityid.SystemSlug(project)
	}
	return entityid.SystemSlug(root)
}

// sourceTypeKey is the config source type key for doc sources.
// The config uses "docs" (plural); the entity ID's type segment is "doc"
// (singular), built in entities.go.
const sourceTypeKey = "docs"

// SourceType returns the handler type identifier as used in semsource.yaml.
func (h *Handler) SourceType() string {
	return sourceTypeKey
}

// Supports returns true when cfg describes a "docs" source.
func (h *Handler) Supports(cfg handler.SourceConfig) bool {
	return cfg.GetType() == sourceTypeKey
}

// resolvePaths returns the set of root paths to process for cfg.
// If GetPaths() is non-empty those are used; otherwise GetPath() is the
// single-element fallback so that existing single-path configs keep working.
// Returns an error when both sources are empty.
func resolvePaths(cfg handler.SourceConfig) ([]string, error) {
	if paths := cfg.GetPaths(); len(paths) > 0 {
		return paths, nil
	}
	p := cfg.GetPath()
	if p == "" {
		return nil, fmt.Errorf("doc handler: no paths configured (GetPaths is empty and GetPath is empty)")
	}
	return []string{p}, nil
}

// extractTitle returns the text of the document's first top-level heading,
// falling back to the filename (without extension) if none is found. The marker
// follows the document's format: "# " for markdown, "= " for AsciiDoc — an
// AsciiDoc spec whose title is "= Connected Systems API" was previously
// unrecognized and fell back to its filename.
func extractTitle(content []byte, filename string, f docFormat) string {
	marker := "# "
	if f == formatASCIIDoc {
		marker = "= "
	}
	scanner := bufio.NewScanner(bytes.NewReader(content))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, marker) {
			return strings.TrimSpace(strings.TrimPrefix(line, marker))
		}
	}
	// Fallback: strip extension from filename.
	return strings.TrimSuffix(filename, filepath.Ext(filename))
}

// contentHash returns the hex-encoded SHA-256 of b.
func contentHash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// formatForExt returns the heading syntax to use for a document extension.
// Everything that is not AsciiDoc reads as markdown, including .txt: a text
// file with no "#" lines yields no headings under that path anyway, so
// defaulting to it leaves existing corpora byte-identical.
func formatForExt(ext string) docFormat {
	if strings.ToLower(ext) == ".adoc" {
		return formatASCIIDoc
	}
	return formatMarkdown
}

// mimeForExt returns the MIME type for known document extensions.
func mimeForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".adoc":
		return "text/asciidoc"
	case ".md", ".mdx":
		return "text/markdown"
	case ".txt":
		return "text/plain"
	default:
		return "application/octet-stream"
	}
}

// openSpecChangesDir is the OpenSpec planning tree (proposals, deltas,
// archives), relative to a docs root.
const openSpecChangesDir = "openspec/changes"

// isDefaultExcludedDocDir reports directories the docs corpus skips by
// default: OpenSpec changes and node_modules. Planning docs (proposals,
// deltas, archives — and the graded re-run showed even ACTIVE change
// proposals) outrank canonical docs like the README for product questions;
// they serve the dev loop, not the product doc corpus (search-ranking-and-reach
// D3). openspec/specs is current truth and stays indexed (#640), as do docs/adr
// and docs/**.
func isDefaultExcludedDocDir(root, path string) bool {
	if handler.IsDefaultExcludedDir(filepath.Base(path)) {
		return true
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return filepath.ToSlash(rel) == openSpecChangesDir
}

// inOpenSpecChanges reports whether path lies under root's OpenSpec changes
// tree, so the watch keeps the corpus the walk built.
func inOpenSpecChanges(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	return rel == openSpecChangesDir || strings.HasPrefix(rel, openSpecChangesDir+"/")
}
