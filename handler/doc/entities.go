package doc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/storage"
	semvocab "github.com/c360studio/semengine/vocabulary"
	"github.com/c360studio/semsource/entityid"
	"github.com/c360studio/semsource/graph"
	"github.com/c360studio/semsource/handler"
	"github.com/c360studio/semsource/internal/gitboundary"
	"github.com/c360studio/semsource/internal/inroot"
	source "github.com/c360studio/semsource/source/vocabulary"
)

// Entity is the parent document: the stable navigational node carrying
// identity, title, path, hash, provenance, and the passage count.
//
// It holds NO body. A whole-file body here would keep the averaged, truncated
// whole-file vector that passages exist to replace, and would return the same
// prose twice — once as the document, again as its passages. Bodies live on
// PassageEntity.
//
// It is still embedded, from its title: graph-embedding's text_suffixes include
// ".title", and its indexingEligible is lenient by design (ADR-054 Phase 1 never
// excludes), so there is no producer-side way to opt an entity out of embedding
// today. A title-only vector for a navigational node is defensible — a title
// match should surface the document — but whether it becomes lexical noise the
// way empty-bodied config nodes did is an empirical question, measured by the
// graded re-run rather than asserted here.
type Entity struct {
	ID          string
	Title       string
	FilePath    string
	MimeType    string
	ContentHash string
	IndexedAt   time.Time

	// ChunkCount is how many passage entities this document currently has. It is
	// the signal the retraction pass uses: a passage whose DocChunkIndex is at or
	// above the parent's count no longer exists in the file and must not serve as
	// current. The staleness pass cannot derive this from the filesystem, because
	// every passage of a shrunken document still carries the path of a file that
	// is very much still there.
	ChunkCount int
}

// newEntity constructs a Entity with a deterministic 6-part ID. The instance
// is the encoded relative file path (entity-staleness spec D3 — mirrors the
// code-file convention: source/ast.BuildInstanceID uses the path, not a
// content hash). This makes doc identity STABLE across edits: an edit
// re-ingests the SAME entity ID, so the substrate's per-predicate replace
// updates content triples in place instead of minting an orphaned sibling
// entity every save. The content hash still travels as the DocFileHash triple
// for change detection — it just no longer feeds identity.
func newEntity(authority entityid.Authority, title, filePath, mimeType, contentHash, system string, indexedAt time.Time) (*Entity, error) {
	id, err := DocumentEntityID(authority, system, filePath)
	if err != nil {
		return nil, err
	}
	return &Entity{
		ID:          id,
		Title:       title,
		FilePath:    filePath,
		MimeType:    mimeType,
		ContentHash: contentHash,
		IndexedAt:   indexedAt,
	}, nil
}

// DocumentEntityID returns the entity ID of the document at logicalPath.
//
// Exported because a source sometimes has to name a document it is not
// ingesting: an object-store source that retracts a key its listing no longer
// sees knows the key, not the entity. Building that identifier by hand
// elsewhere would put a second copy of the construction in the tree, and the
// day the two disagree is the day retraction starts missing its target
// silently. The ingest path calls this too, so there is only ever one.
//
// logicalPath must be slash-delimited — see IngestContentEntityStates. The
// instance is its reversible encoding, so two paths never share an ID. It
// returns entityid.ErrInstanceTooLong when the ID cannot fit even hashed; no
// such document is ever published.
func DocumentEntityID(authority entityid.Authority, system, logicalPath string) (string, error) {
	return authority.BuildEncoded(system, "web", "doc", logicalPath)
}

// Triples converts the Entity to a slice of message.Triple using canonical
// vocabulary predicates. No body triples: the parent carries none.
//
// Statements carry no Timestamp: graph-ingest stamps them with the envelope
// time, which is what the #336 reconcile fences its write on. The same holds
// for PassageEntity.Triples.
func (e *Entity) Triples() []message.Triple {
	triples := []message.Triple{
		{Subject: e.ID, Predicate: source.DocType, Object: "document", Source: entityid.PlatformSemsource, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.DocFilePath, Object: e.FilePath, Source: entityid.PlatformSemsource, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.DocMimeType, Object: e.MimeType, Source: entityid.PlatformSemsource, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.DocFileHash, Object: e.ContentHash, Source: entityid.PlatformSemsource, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.DcTitle, Object: e.Title, Source: entityid.PlatformSemsource, Confidence: 1.0},
		{Subject: e.ID, Predicate: source.DocChunkCount, Object: e.ChunkCount, Source: entityid.PlatformSemsource, Confidence: 1.0},
		// The parent is navigable, not readable: it holds no body, so it must not
		// outrank the passages that do. Without this it does — a title-only vector
		// scores well on a title-shaped query and the caller's first citation is
		// empty. Measured before this marker: 5 of 11 doc answers led with an
		// empty-bodied node.
		{Subject: e.ID, Predicate: source.EntityRoleNavigational, Object: source.NavigationalDocument, Source: entityid.PlatformSemsource, Confidence: 1.0},
	}
	return triples
}

// PassageEntity is one retrievable passage of a document: its own entity, with
// its own body handle, linked to the parent document by CodeBelongs.
//
// Passages exist because the substrate embeds one vector per entity from text
// cut at 4,000 characters (see passageBounds), so a whole-file entity both
// dilutes the vector and silently loses everything past the cut. They carry the parent's FilePath
// deliberately — the staleness pass groups by path to decide liveness, and a
// passage with no path predicate is skipped outright.
type PassageEntity struct {
	ID        string
	ParentID  string
	Title     string
	Section   string
	Ordinal   int
	FilePath  string
	MimeType  string
	Body      string
	IndexedAt time.Time

	// Mentions are the names and paths the passage writes as code, in document
	// order (doc-code-links D2). The body lives only in the blob store, so they
	// are extracted here, where the body is in hand.
	Mentions []string

	storageRef   *message.StorageReference
	bodyInstance string
	bodyKey      string
}

// passageEntityID builds a passage's ID from its parent's path and its ordinal.
// Identity is derivable from (path, ordinal) alone — never from content,
// timestamp, or insertion order — so re-ingesting an unchanged document
// reproduces byte-identical passage IDs, and a heading rename does not orphan a
// passage the way a content-derived or heading-derived ID would. The raw name
// splits at its last '#', since an ordinal has none.
func passageEntityID(authority entityid.Authority, system, filePath string, ordinal int) (string, error) {
	return authority.BuildEncoded(system, "web", "chunk", entityid.PassageName(filePath, ordinal))
}

// passageTitle qualifies a passage's title with its parent's and the passage's
// full heading ancestry, so a results list does not show six indistinguishable
// "Usage" entries from six documents — and so two same-named facts under
// different parents stay distinguishable to the embedding. The title is the
// identity text retrieval ranks by; the ancestry is where "Configuration"
// under "Docker Compose" stops losing to a workaround note that merely says
// "docker compose" more often.
//
// Leading path components that repeat the document title are dropped — a file
// whose H1 is its own name (CLAUDE.md, AGENTS.md, any doc named after its
// subject) otherwise yields "CLAUDE.md § CLAUDE.md § …". Qualification exists
// to disambiguate; repeating a name against itself disambiguates nothing and
// reads as a defect wherever the passage is listed.
//
// Headings merged into the passage below the floor follow, joined by " · ", so
// a listing names every section the passage holds (#707).
func passageTitle(parentTitle string, path, merged []string, ordinal int) string {
	title := ancestryTitle(parentTitle, path, ordinal)
	if len(merged) > 0 {
		title += " · " + strings.Join(merged, " · ")
	}
	return title
}

// sameHeading reports whether a heading repeats a title, ignoring case and
// surrounding space.
func sameHeading(heading, title string) bool {
	return strings.EqualFold(strings.TrimSpace(heading), strings.TrimSpace(title))
}

// ancestryTitle is the title from the parent title and the heading path alone.
func ancestryTitle(parentTitle string, path []string, ordinal int) string {
	trimmed := path
	for len(trimmed) > 0 && sameHeading(trimmed[0], parentTitle) {
		trimmed = trimmed[1:]
	}
	if len(trimmed) > 0 {
		return parentTitle + " § " + strings.Join(trimmed, " § ")
	}
	if len(path) > 0 {
		// Every heading collapsed into the title itself: the section IS the
		// document, and the bare title says so.
		return parentTitle
	}
	return fmt.Sprintf("%s § passage %d", parentTitle, ordinal+1)
}

// newPassageEntity builds a passage entity for one split of a document.
func newPassageEntity(authority entityid.Authority, system, parentID, parentTitle, filePath, mimeType string, p passage, indexedAt time.Time) (*PassageEntity, error) {
	id, err := passageEntityID(authority, system, filePath, p.Ordinal)
	if err != nil {
		return nil, err
	}
	return &PassageEntity{
		ID:        id,
		ParentID:  parentID,
		Title:     passageTitle(parentTitle, p.headingPath(), p.mergedHeadings(parentTitle), p.Ordinal),
		Section:   p.Heading,
		Ordinal:   p.Ordinal,
		FilePath:  filePath,
		MimeType:  mimeType,
		Body:      p.Body,
		IndexedAt: indexedAt,
	}, nil
}

// Triples builds the passage's typed facts. DocChunkIndex is 0-indexed so the
// retraction rule is a plain comparison against the parent's DocChunkCount.
func (p *PassageEntity) Triples() []message.Triple {
	triples := []message.Triple{
		{Subject: p.ID, Predicate: source.DocType, Object: "passage", Source: entityid.PlatformSemsource, Confidence: 1.0},
		{Subject: p.ID, Predicate: source.DocFilePath, Object: p.FilePath, Source: entityid.PlatformSemsource, Confidence: 1.0},
		{Subject: p.ID, Predicate: source.DocMimeType, Object: p.MimeType, Source: entityid.PlatformSemsource, Confidence: 1.0},
		{Subject: p.ID, Predicate: source.DcTitle, Object: p.Title, Source: entityid.PlatformSemsource, Confidence: 1.0},
		{Subject: p.ID, Predicate: source.DocChunkIndex, Object: p.Ordinal, Source: entityid.PlatformSemsource, Confidence: 1.0},
		{
			Subject: p.ID, Predicate: source.CodeBelongs, Object: p.ParentID,
			Datatype: message.EntityReferenceDatatype,
			Source:   entityid.PlatformSemsource, Confidence: 1.0,
		},
	}
	if p.Section != "" {
		triples = append(triples, message.Triple{
			Subject: p.ID, Predicate: source.DocSection, Object: p.Section,
			Source: entityid.PlatformSemsource, Confidence: 1.0,
		})
	}
	for _, m := range p.Mentions {
		// An explicit literal datatype: a backticked dotted name with six
		// segments (a Java package path) has entity-ID shape, and an empty
		// datatype would read it as a reference. A mention is a string the
		// passage owns, never a link (doc-code-links D1).
		triples = append(triples, message.Triple{
			Subject: p.ID, Predicate: source.DocMention, Object: m,
			Datatype: "xsd:string",
			Source:   entityid.PlatformSemsource, Confidence: 1.0,
		})
	}
	if p.bodyKey != "" && p.bodyInstance != "" {
		triples = append(triples,
			message.Triple{Subject: p.ID, Predicate: source.DocBodyStore, Object: p.bodyInstance, Source: entityid.PlatformSemsource, Confidence: 1.0},
			message.Triple{Subject: p.ID, Predicate: source.DocBodyKey, Object: p.bodyKey, Source: entityid.PlatformSemsource, Confidence: 1.0},
		)
	}
	return triples
}

// EntityState converts the passage to a handler.EntityState for publication.
func (p *PassageEntity) EntityState() *handler.EntityState {
	return &handler.EntityState{
		ID:              p.ID,
		Triples:         p.Triples(),
		UpdatedAt:       p.IndexedAt,
		StorageRef:      p.storageRef,
		IndexingProfile: semvocab.IndexingProfileContent,
	}
}

// EntityState converts the Entity to a handler.EntityState for direct graph publication.
func (e *Entity) EntityState() *handler.EntityState {
	return &handler.EntityState{
		ID:              e.ID,
		Triples:         e.Triples(),
		UpdatedAt:       e.IndexedAt,
		IndexingProfile: semvocab.IndexingProfileContent,
	}
}

// IngestEntityStates walks all configured paths and returns fully-typed entity
// states that embed vocabulary-predicate triples directly. authority is the
// effective deployment authority (e.g. "acme") used in the 6-part entity ID.
func (h *Handler) IngestEntityStates(ctx context.Context, cfg handler.SourceConfig, authority entityid.Authority) ([]*handler.EntityState, error) {
	if err := authority.Validate(); err != nil {
		return nil, err
	}
	roots, err := resolvePaths(cfg)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	var states []*handler.EntityState

	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		system := h.system(root)

		skipped, walkErr := inroot.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if info.IsDir() {
				if isDefaultExcludedDocDir(root, path) {
					return filepath.SkipDir
				}
				if path != root && gitboundary.IsBoundary(path) {
					return filepath.SkipDir
				}
				return nil
			}

			if !source.IsDocExtension(filepath.Ext(path)) {
				return nil
			}

			fileStates, err := h.ingestFileEntityStates(ctx, path, root, system, authority, now)
			if err != nil {
				if errors.Is(err, entityid.ErrInstanceTooLong) {
					h.refused.Add(1)
					logRefused(path, err)
					return nil
				}
				// An unreadable file is one document's problem: skip it. A body
				// store that cannot be written to is the deployment's problem,
				// and every document after this one would fail the same way —
				// abort rather than report a healthy ingest of a corpus with no
				// retrievable bodies.
				if errors.Is(err, ErrBodyStoreRequired) {
					return err
				}
				return nil
			}
			states = append(states, fileStates...)
			return nil
		})
		if walkErr != nil {
			return nil, fmt.Errorf("doc handler: walk %q: %w", root, walkErr)
		}
		inroot.Report(slog.Default(), root, skipped)
	}

	return states, nil
}

// ingestFileEntityStates reads a single document from disk and delegates to
// IngestContentEntityStates. It owns exactly two things the content seam cannot
// know: how to read the bytes, and how to turn an absolute filesystem path into
// the root-relative logical path that identity is built from.
//
// filePath is named for the "path" package this file now imports; the parameter
// used to be called path and would shadow it.
func (h *Handler) ingestFileEntityStates(ctx context.Context, filePath, root, system string, authority entityid.Authority, now time.Time) ([]*handler.EntityState, error) {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", filePath, err)
	}

	relPath, _ := filepath.Rel(root, filePath)
	states, err := h.IngestContentEntityStates(ctx, content, filepath.ToSlash(relPath), system, authority, now)
	for _, state := range states {
		state.Root = root
	}
	return states, err
}

// IngestContentEntityStates builds the parent entity followed by one entity per
// passage, in ordinal order, from bytes that have already been read. The parent
// is the stable navigational node (identity, title, path, hash, provenance,
// chunk count); the passages carry the retrievable bodies.
//
// It takes content rather than a path because a document does not have to come
// from a filesystem. An object store hands over bytes and a key; making that
// caller write the bytes to a temp file first would put a local, non-intrinsic
// path where identity is derived from — the failure mode entity-identity-safety
// exists to prevent.
//
// logicalPath is the document's identity-bearing path and MUST be
// slash-delimited: it is what the DocFilePath triple carries and what the
// instance segment is built from. Extension, MIME, and the title fallback are
// derived with the "path" package rather than "path/filepath" for that reason —
// on a platform whose separator is not "/", filepath would disagree with an
// object key about where the basename starts. The filesystem caller normalizes
// with filepath.ToSlash before calling in.
func (h *Handler) IngestContentEntityStates(ctx context.Context, content []byte, logicalPath, system string, authority entityid.Authority, now time.Time) ([]*handler.EntityState, error) {
	return h.IngestContentEntityStatesUnder(ctx, content, logicalPath, "", system, authority, now)
}

// IngestContentEntityStatesUnder is IngestContentEntityStates for a document
// whose logical path carries its indexed root as a prefix, as an object key
// carries its source's key prefix. rootPrefix bounds the relative links a
// passage records (doc-code-links D2): a link resolving outside it is dropped.
// It never touches identity, which is built from the full logicalPath.
func (h *Handler) IngestContentEntityStatesUnder(ctx context.Context, content []byte, logicalPath, rootPrefix, system string, authority entityid.Authority, now time.Time) ([]*handler.EntityState, error) {
	if err := authority.Validate(); err != nil {
		return nil, err
	}
	hash := contentHash(content)
	ext := path.Ext(logicalPath)
	format := formatForExt(ext)
	title := extractTitle(content, path.Base(logicalPath), format)
	mime := mimeForExt(ext)
	passages := splitPassages(content, format)

	// Every ID is built before any body is written: a document with one ID
	// that cannot fit is refused whole, leaving no blob and no state behind.
	parent, err := newEntity(authority, title, logicalPath, mime, hash, system, now)
	if err != nil {
		return nil, fmt.Errorf("doc handler: document: %w", err)
	}
	parent.ChunkCount = len(passages)
	var mentions []mention
	if mentionsEnabled(mime) {
		mentions = documentMentions(content, logicalPath, rootPrefix, format)
	}
	entities := make([]*PassageEntity, 0, len(passages))
	for _, p := range passages {
		pe, err := newPassageEntity(authority, system, parent.ID, title, logicalPath, mime, p, now)
		if err != nil {
			return nil, fmt.Errorf("doc handler: passage: %w", err)
		}
		pe.Mentions = passageMentions(mentions, p)
		entities = append(entities, pe)
	}

	states := make([]*handler.EntityState, 0, len(passages)+1)
	states = append(states, parent.EntityState())
	for _, pe := range entities {
		if err := offloadPassageBody(ctx, pe, h.bodyStore, h.bodyInstance); err != nil {
			return nil, err
		}
		states = append(states, pe.EntityState())
	}
	return states, nil
}

// logRefused logs a document refused because one of its IDs cannot fit.
func logRefused(path string, err error) {
	slog.Default().Warn("doc handler: document refused, its ID cannot fit the entity-ID limit",
		"path", path, "error", err)
}

// offloadPassageBody stores a passage's verbatim body and stamps the handle.
// Because the key is the hash of the PASSAGE and not of the file, editing one
// section rewrites only that passage's blob while every unchanged passage keeps
// its existing key and is not written again, on an edit or at a start
// (graph.StoreBody) — per-edit blob churn is O(changed
// passage), not O(file).
//
// A failure here is returned, not swallowed. There is no inline fallback any
// more: a passage without a handle is a passage whose body cannot be hydrated
// and whose text never reaches the semantic index, and reporting that as a
// healthy ingest is the silent-degradation shape this project keeps removing.
func offloadPassageBody(ctx context.Context, p *PassageEntity, store storage.Store, instance string) error {
	key, ref, err := putBody(ctx, store, instance, p.Body, p.MimeType)
	if err != nil {
		return err
	}
	if ref == nil {
		return nil // nothing to store
	}
	p.bodyInstance = instance
	p.bodyKey = key
	p.storageRef = ref
	return nil
}

// ErrBodyStoreRequired reports that the verbatim body store is unavailable. It
// is distinguished from an unreadable file so the caller can tell a per-document
// problem (skip it) from a broken deployment (fail loudly).
var ErrBodyStoreRequired = errors.New("doc handler: verbatim body store is required")

// putBody content-addresses body and stores it, returning the key and a matching
// StorageReference. Identical bodies — a shared licence header, a boilerplate
// section repeated across documents — collapse onto one blob. A nil ref with no
// error means there was nothing to store.
func putBody(ctx context.Context, store storage.Store, instance, body, mimeType string) (string, *message.StorageReference, error) {
	if store == nil || instance == "" {
		return "", nil, ErrBodyStoreRequired
	}
	if body == "" {
		return "", nil, nil
	}
	sum := sha256.Sum256([]byte(body))
	key := "doc:" + hex.EncodeToString(sum[:])
	if err := graph.StoreBody(ctx, store, key, []byte(body)); err != nil {
		// Classified as deployment-level, not per-document. A store that cannot
		// be written to will fail identically for every following document, and
		// falling through to the walk's skip branch would drop each one whole —
		// parent included — while reporting a healthy ingest.
		return "", nil, fmt.Errorf("%w: store passage body: %w", ErrBodyStoreRequired, err)
	}
	return key, &message.StorageReference{
		StorageInstance: instance,
		Key:             key,
		ContentType:     mimeType,
		Size:            int64(len(body)),
	}, nil
}

// enrichEventEntityStates re-reads the changed file and populates ev.EntityStates
// using vocabulary-predicate triples. authority is required so
// entity IDs are deterministic. For delete events the file is gone and
// EntityStates remains empty.
func (h *Handler) enrichEventEntityStates(ctx context.Context, ev handler.ChangeEvent, root string, authority entityid.Authority) handler.ChangeEvent {
	if ev.Operation == handler.OperationDelete || authority.Org == "" {
		return ev
	}

	now := time.Now().UTC()
	system := h.system(root)

	states, err := h.ingestFileEntityStates(ctx, ev.Path, root, system, authority, now)
	if err == nil {
		ev.EntityStates = states
	} else if errors.Is(err, entityid.ErrInstanceTooLong) {
		// The consumer counts an event with no states as an error.
		logRefused(ev.Path, err)
	}
	return ev
}
