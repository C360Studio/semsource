# Injective commit, media and document entity IDs

Approved-by:

Track: design (identity break riding the beta.12 reseed; touches entity-identity-safety and entity-staleness).

## Why

#453, #454, #455, ruled 2026-11-30: fix before the beta.12 tag, which is already a storage break. Three ID schemes
let two distinct things share one entity, and nothing reports it.

1. **Git commits** use a 7-character SHA prefix (`handler/git/handler.go:530`). About 17% of 10,000-commit
   repositories hold a colliding pair; the two commits merge into one entity.
2. **Media files** use a 6-character content-hash prefix (`handler/image/handler.go:184`, video and audio `:193`).
   Distinct files collide and share a blob key; an edited file mints a new entity and the old one is never marked
   stale; byte-identical files at two paths fold into one.
3. **Documents, passages, git authors and branches** use `SanitizeInstance` (`entityid/entityid.go:318`), which maps
   `docs/a-b.md`, `docs/a/b.md` and `docs/a.b.md` to one ID. Object-store keys make it likelier.

## What Changes

- A commit's ID carries its full SHA. The short SHA stays a fact.
- Documents, passages, object-store documents, git authors and git branches build their instance with the existing
  `SanitizeSegment`, which appends a hash of the raw input whenever sanitizing changed it. `SanitizeInstance` loses
  its last caller and is deleted.
- A media file's ID comes from its path within its root, not its content. Its blob, thumbnail and keyframe keys
  follow. Content stays as the file-hash fact.
- Image, video and audio sources join the staleness pass the way config files did: an owner fact on every entity,
  the pass reads the media file path, and the source triggers the pass after its seed and on a watch delete or create.
- Tests first, each failing on main: two SHAs sharing 7 characters give two commits; four folding document paths give
  four documents; two different images get distinct IDs and blob keys; an edited image stays one entity with the
  new hash; a deleted watched image is marked stale and re-creating it clears the mark.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Every commit ID changes once,** to the full SHA. Commit IDs get longer; there is no aliasing and no partial
  lookup by short SHA in the ID.
- **Most document, passage, author and branch IDs change once,** gaining a short hash suffix whenever the name held a
  character an ID cannot carry. Paths that differ only in punctuation become separate documents instead of one.
  A clean branch name such as `main` keeps its ID.
- **A media file is identified by where it lives, not what it contains.** Editing a file updates its entity in place;
  two copies of one picture at two paths become two entities.
- **A deleted media file is marked stale,** as documents and config files already are. Media entities gain one owner
  fact each.
- **Keyframes an edit no longer produces stay live** until a follow-up issue handles them (design Open Question 1).

## Out of scope

- The AST file and folder fold (#380), which keeps its existing guard.
- Garbage-collecting blobs of deleted media files. Old blob keys are orphaned by the reseed; the beta.12 adoption
  note tells operators to clear the media store along with the graph.
- The branch `head_sha` fact, which stays short.
