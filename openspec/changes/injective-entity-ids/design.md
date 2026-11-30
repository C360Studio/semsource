# Design

## Context

- Git: `shortSHA` returns `sha[:7]` (`handler/git/handler.go:530-535`). It builds the commit ID on both paths
  (`handler/git/entities.go:17`, `:98-100`) and the RawEntity edge hints (`handler/git/handler.go:162`, `:169`).
  Authors and branches use `SanitizeInstance(email)` / `SanitizeInstance(branchName)` (`entities.go:39`, `:65`,
  `:136`, `:173`, `:215`). `max_commits` defaults to unlimited (`processor/git-source/config.go`).
- `SanitizeInstance` (`entityid/entityid.go:318`) maps every rune outside `[a-zA-Z0-9_-]` to `-`, collapses runs,
  trims, and caps at 60 bytes. It is lossy. Its only callers are the seven git and doc sites named here.
- `SanitizeSegment` (`entityid/entityid.go:363`) passes a valid fragment through byte for byte and appends
  `shortHash(raw)` whenever it changed the input. AST already uses it (`source/ast/entities.go:151`, `:174`).
  `Build` bounds the total ID at 256 bytes with a hash suffix (`entityid/entityid.go:88`).
- Docs: `DocumentEntityID` (`handler/doc/entities.go:87`) and `chunkInstance` (`:144`) use `SanitizeInstance`.
  Object-store retraction (`handler/objectstore/handler.go:250`) and code-context's path seed
  (`processor/code-context/path_seed.go:98`) call `DocumentEntityID`, so they follow automatically.
- Media: `instance := hash[:6]` (`handler/image/handler.go:184`; `handler/video/handler.go:193`;
  `handler/audio/handler.go:193`); blob keys `<kind>/<root>/<instance>/original` (`image :216`, `video :233`,
  `audio :233`), thumbnails, and keyframes `hash[:6]-<timestamp>` (`video :259`). Image, video and audio entities
  carry `source.media.file-path` as a root-relative path (`handler/image/entities.go:41`, video `:45`, audio `:44`);
  keyframes carry none (`handler/video/handler.go:261-267`).
- Media sources never touch the lifecycle: no owner fact, no trigger; a watch delete publishes nothing
  (`processor/image-source/component.go:350-388`). The pass's `pathOf` reads code, doc and config paths only
  (`processor/supersession/lifecycle.go:567-574`); its stat oracle joins relative paths to `RootPath` (`:370`).
- cfgfile-source is the template for joining the pass (`processor/cfgfile-source/component.go:377-384`, `:530`,
  `:573-590`).

## Goals / Non-Goals

Goals: two distinct commits, files, documents, authors or branches never share an entity ID; an edited media file
stays one entity; a deleted watched media file is marked stale.

Non-goals: the AST fold (#380); media blob garbage collection; the branch `head_sha` fact; keyframes an edit drops
(Open Question 1).

## Decisions

### D1 Commit identity: the full SHA (recommended)

- **A, recommended.** Instance = the full object name (40 hex, or 64 under SHA-256 repositories). Injective by
  git's own guarantee; a 6-part ID with a 40-byte instance stays far under 256 bytes. `GitCommitShortSHA` stays a
  fact for display. `shortSHA` remains only for that fact and the branch `head_sha` fact.
- B. A 12-character prefix. Smaller IDs, still probabilistic, and a second break later if a repository grows.
- C. Keep 7 and refuse on collision. Needs cross-commit state in the handler and drops a commit loudly instead of
  ingesting it.
- Adopter seam: a consumer that built a commit ID from a short SHA must now use the full SHA or query by the
  `source.git.commit-short-sha` fact. Doing nothing yields a not-found, never a wrong commit.

### D2 Name-derived instances: `SanitizeSegment` everywhere (recommended)

- **A, recommended.** The seven `SanitizeInstance` sites switch to `SanitizeSegment`; `SanitizeInstance` is deleted.
  `docs/a-b.md` → `docs-a-b-md-<h1>`, `docs/a.b.md` → `docs-a-b-md-<h2>`. Two inputs collide only if they sanitize
  alike AND share a 32-bit hash. A clean name (`main`) is unchanged. The 60-byte readable cap goes; `Build`'s
  256-byte bound remains the backstop, also hash-suffixed.
- B. Fold guard, as AST's `dropDuplicateIDs`: no ID change, but the second file is refused, which file wins depends
  on walk order, and the watch path needs the per-file refusal state AST carries (`idguard.go:87`). Object-store keys
  like `2024.01/r.md` and `2024-01/r.md` are ordinary, so refusal is real data loss.
- C. A reversible escape encoding (`_2f` for `/`). Strictly injective, but IDs grow up to 3× and long paths hit the
  256-byte bound, which hashes anyway.
- Passages: `chunkInstance` = `SanitizeSegment(path) + "-%04d"`. Two paths can only produce one passage instance if
  one segment equals the other plus `-<digits>`, which would make the ordinal contain `-`; it cannot.
- Adopter seam: IDs are opaque; nothing outside `entityid` and these builders constructs them.

### D3 Media identity: the root-relative path (recommended)

- **A, recommended.** Instance = `SanitizeSegment(filepath.ToSlash(relPath))`. Blob, thumbnail and keyframe keys
  use that instance; keyframes become `<instance>-<timestamp>` (injective by D2's argument; the timestamp holds no
  `-`). An edit republishes the same ID and the reconcile (#336) replaces the hash, size and dimensions. Byte-identical
  files at two paths are two entities.
- B. The full content hash. Fixes collisions, but every edit still orphans the old entity and duplicates still fold.
- C. A longer hash prefix. Same as B with residual collisions.
- Adopter seam: `source.media.file-hash` still answers "same bytes?".

### D4 Media staleness: join the pass as cfgfile did (recommended)

- **A, recommended.** Each media source appends `graph.LifecycleOwnerTriple` to every state, with
  `owner = graph.LifecycleOwner(instance, root)`; `pathOf` adds `source.MediaFilePath`; the source triggers
  `graph.PublishLifecycleTrigger` per root after the seed settles (only when watching) and on a watch delete or
  create, with the same degraded-condition logging. Keyframes carry their video's `source.media.file-path`, so a
  deleted video takes them with it. Re-creating a file clears the mark through the existing clear path.
- B. Retract on delete. Breaks the retention-first rule and diverges from documents and config files.
- C. Document the gap (media is alpha). Leaves #454's "Done when" unmet.

## Risks / Trade-offs

- Every git commit, most document and passage, every author and every media ID changes once. Mitigation: it rides
  the beta.12 reseed; the adoption note names it.
- `shortHash` is 32 bits; a collision needs equal sanitized forms as well, so it stays out of reach in practice.
- Three media components gain the same lifecycle code. That matches the existing per-source pattern; extracting a
  shared helper is not in scope.

## Migration Plan

Clean storage break plus reseed, no aliasing, no rewriting (AGENTS.md rule 1). The beta.12 adoption note (#408) and
ROADMAP name the commit, document, author, branch and media ID changes and say to clear the media store with the
graph. AGENTS.md's identity table changes "shortened commit SHA" to "full commit SHA".

## Open Questions

1. **Keyframes an edit no longer produces** (a shorter video, or changed timestamps) keep the live path and stay
   unmarked. Options: (a, recommended) file a follow-up issue; media is alpha and keyframes need ffmpeg and a store;
   (b) add a keyframe-count check to the pass, as passages have (`lifecycle.go:442-457`), in this change.
