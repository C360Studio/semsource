# Design

Revised 2026-11-30 after the judge ruling on PR #492: D1 and D4 accepted; D2 is now option C with an escape
namespace and a size rule; D3 adds the encoding, key order and root refusal; Open Question 1 is resolved as D5.

## Context

- Git: `shortSHA` returns `sha[:7]` (`handler/git/handler.go:530-535`). It builds the commit ID (`entities.go:17`,
  `:98-100`) and the RawEntity edge hints (`handler.go:162`, `:169`). Authors and branches use `SanitizeInstance`
  (`entities.go:39`, `:65`, `:136`, `:173`, `:215`).
- `SanitizeInstance` (`entityid/entityid.go:318`) is lossy; its only callers are those git sites and the doc sites
  below. `SanitizeSegment` (`:363`) passes a valid input through and hash-suffixes an altered one, so the literal
  `feature-x-217d2bf5` and the altered `feature/x` meet. `Build` truncates an over-256-byte ID and hashes it again
  (`:69-84`, `boundInstance :88`).
- Docs: `DocumentEntityID` (`handler/doc/entities.go:87`) and `chunkInstance` (`:144`). Object-store retraction
  (`handler/objectstore/handler.go:250`) and the code-context path seed (`processor/code-context/path_seed.go:98`)
  call `DocumentEntityID`.
- Media: `instance := hash[:6]` (`handler/image/handler.go:184`; video and audio `:193`). Blob keys use
  `slugify(root)` for images (`image :216`) and the system for video and audio (`:233`). Keyframes are
  `hash[:6]-<timestamp>` (`video :259`) with blobs keyed by frame index (`video :271`) and carry no file path
  (`:261-267`). Media systems are `SystemSlug(root)`, the root's base name (`video :199`).
- Root refusal: `internal/sourcespawn/collisions.go` lists each media path as a root (`:177-188`) and refuses two
  roots of one kind with one system (`:281-312`); no test covers two paths of one media source.
- Staleness: media sources have no owner fact or trigger (`processor/image-source/component.go:350-388`); `pathOf`
  reads code, doc and config paths (`processor/supersession/lifecycle.go:567-574`); passages are judged against their
  parent's count (`:442-457`). cfgfile-source is the trigger template (`processor/cfgfile-source/component.go:377-590`).

## Goals / Non-Goals

Goals: distinct commits, names, files and frames never share an entity ID or a blob key; an edit leaves no unmarked
obsolete entity; a failed extraction marks nothing. Non-goals: AST (#380), media blob GC, the branch `head_sha` fact.

## Decisions

### D1 Commit identity: the full SHA (accepted)

Instance = full object name (40 or 64 hex) on both builder paths and edge hints. `shortSHA` stays only for the
short-SHA and branch `head_sha` facts. A consumer that built IDs from short SHAs gets not-found, never a wrong commit.

### D2 Name-derived instances: reversible escape encoding (option C, recommended)

- `entityid.EncodeInstance(raw)`: bytes in `[A-Za-z0-9-]` pass through; every other byte, `_` included, becomes
  `_` + two lowercase hex digits. If the first output byte is not alphanumeric, or the input starts with `0`, that
  first byte is escaped too and the output is prefixed with `0`. Empty input encodes as `0`. Every non-empty output
  that starts with `0` therefore starts with `0_`, so a decoder strips that prefix and reads escapes left to right.
  Decoding is unique, which makes the encoding injective without relying on a hash. `main` → `main`,
  `feature/x` → `feature_2fx`, `feature-x-217d2bf5` → itself, `.github/a.md` → `0_2egithub_2fa_2emd`.
- `entityid.BuildEncoded(org, platform, system, domain, type, raw) (string, error)` plus an `Authority` method. If
  the encoded ID exceeds `MaxEntityIDBytes`, the instance becomes `0h` + the full SHA-256 hex of `raw`. Encoded
  outputs never start with `0h`, so this namespace is disjoint; distinctness rests on SHA-256. If even that does
  not fit, it returns an error and never calls `Build`'s truncation. Callers count the error, log the name, and
  publish or store nothing for it.
- Call sites: doc parent `raw = path`; passage `raw = path + "#" + %04d ordinal` (the last `#` splits, since an
  ordinal has no `#`); git author `raw = email`; branch `raw = name`. `SanitizeInstance` is deleted.
- Rejected: A (`SanitizeSegment`), because of the literal-output collision above. B (a fold guard), because it
  refuses ordinary object keys (`2024.01/r.md` against `2024-01/r.md`) depending on walk order.
- Adopter seam: IDs are opaque; only `entityid` and these builders construct them.

### D3 Media identity: root-relative path, encoded before any write (recommended)

- Instance: `BuildEncoded` with `raw = filepath.ToSlash(relPath)`; keyframes use `raw = relPath + "#" + timestamp`.
  The ID is built first; on error the file is skipped before any blob write. Blob keys are
  `<kind>/<system>/<instance>/original`, thumbnails `.../thumbnail`, and keyframes `videos/<system>/<kf instance>`,
  never a frame index. Images switch from `slugify(root)` to the system, so every key repeats the ID's injective parts.
- Roots: two roots of one media kind with one system are refused before ingest through the existing refusal
  (`collisions.go`), covered at `semsource validate`, at boot and at runtime add, with a test for `/a/photos` and
  `/b/photos` in one image source. The image, video and audio handlers also refuse to start when two of their
  configured roots share a system, so a component built directly cannot ingest the pair. The test holds two
  `cover.png` files with different bytes.
- Rejected: content hash (still orphans on edit, folds duplicates); adding the root path to the system (a second
  system-slug break, against the #349 ruling that the root never enters the ID).

### D4 Media staleness: join the pass as cfgfile did (accepted)

Every media state gets `graph.LifecycleOwnerTriple`; keyframes carry their video's `source.media.file-path`;
`pathOf` reads `source.MediaFilePath`; each media source triggers `graph.PublishLifecycleTrigger` per root after
its seed (only when watching) and on a watch delete or create. Re-creating a file clears the mark.

### D5 Keyframes an edit drops: reconcile frame identities (recommended)

- After a successful extraction, the video entity carries `source.media.keyframe-extraction = ok` and one
  `source.media.keyframe` entity reference per current frame. After a failed one, it carries `failed` and no
  references. Without ffmpeg or a store, it carries `skipped`. Both predicates are registered in
  `source/vocabulary/media.go`.
- The pass, for a keyframe whose path is present: if the parent (via `source.media.keyframe-of`) says `ok` and does
  not list the keyframe, mark it with reason `keyframe-removed`; if it lists a marked keyframe, clear it; any other
  status gives no evidence, so nothing changes. Equal-count timestamp moves are caught because the pass compares
  IDs, not counts.
- video-source triggers the pass when a successful extraction's ID set differs from the previous set it published
  for that path. That set is kept in memory and lost on restart; the seed trigger converges, as for passages.
- Rejected: a count check like passages', which misses equal-count timestamp moves.

## Risks / Trade-offs

- Every git commit, document, passage, author, branch and media ID changes once; most get longer and less readable.
  This rides the beta.12 reseed.
- The digest form is distinct only by SHA-256, not by construction.
- Three media components gain similar lifecycle code, following the existing per-source pattern.

## Migration Plan

Clean storage break plus reseed; no aliasing, no rewriting. The beta.12 adoption note (#408) and ROADMAP name the
changed ID families and say to clear the media store with the graph. AGENTS.md's identity table says "full commit SHA".

## Open Questions

None. The keyframe question is resolved by D5, per the 2026-11-30 judge ruling.
