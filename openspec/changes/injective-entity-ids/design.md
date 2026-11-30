# Design

## Context

- Git: `shortSHA` returns `sha[:7]` (`handler/git/handler.go:530-535`). It builds the commit ID (`entities.go:17`,
  `:98-100`) and the RawEntity edge hints (`handler.go:162`, `:169`). Authors and branches use `SanitizeInstance`
  (`entities.go:39`, `:65`, `:136`, `:173`, `:215`).
- `SanitizeInstance` (`entityid/entityid.go:318`) is lossy; its only callers are those git sites and the doc sites
  below. `SanitizeSegment` (`:363`) passes a valid input through and hash-suffixes an altered one, so the literal
  `feature-x-217d2bf5` and the altered `feature/x` meet. `Build` truncates over 256 bytes (`:69-88`).
- Docs: `DocumentEntityID` (`handler/doc/entities.go:87`), also called by `handler/objectstore/handler.go:250` and
  `processor/code-context/path_seed.go:98`, and `chunkInstance` (`:144`).
- Media: `instance := hash[:6]` (`handler/image/handler.go:184`; video and audio `:193`). Blob keys use
  `slugify(root)` for images (`image :216`) and the system for video and audio (`:233`). Keyframes are
  `hash[:6]-<timestamp>` (`video :259`) with blobs keyed by frame index (`video :271`) and carry no file path
  (`:261-267`). Scene and I-frame timestamps are output index × interval, not frame time (`:425-442`, `:478-485`),
  formatted to whole seconds (`:591-595`). An unreadable JPEG is logged and skipped, and the partial list returns a
  nil error (`:469-489`). Media systems are `SystemSlug(root)`, the root's base name (`video :199`).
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

- Instance: `BuildEncoded` with `raw = filepath.ToSlash(relPath)`; keyframes use `raw = relPath + "#" + <D6 time>`.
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
  references, and the extraction publishes no keyframe entity and writes no keyframe blob. Without ffmpeg it carries
  `skipped`. Both predicates are registered in `source/vocabulary/media.go`.
- **Success** means all of these hold: ffmpeg exits 0; the JPEGs are exactly `frame_0001` … `frame_N`; N equals the
  number of `showinfo` frame records; every JPEG reads; every frame has a D6 time; and no two frames share one.
  Anything else, a partial read included, counts as `failed`. Zero frames under all of these holds is a successful
  empty set.
- The pass, for a keyframe whose path is present: if the parent (via `source.media.keyframe-of`) says `ok` and does
  not list the keyframe, mark it with reason `keyframe-removed`; if it lists a marked keyframe, clear it; any other
  status gives no evidence, so nothing changes. Equal-count timestamp moves are caught because the pass compares
  IDs, not counts.
- video-source triggers the pass when a successful extraction's ID set differs from the previous set it published
  for that path. That set is kept in memory and lost on restart; the seed trigger converges, as for passages.
- Rejected: a count check like passages', which misses equal-count timestamp moves.

### D6 Keyframe time: the selected source frame's PTS, in microseconds, in every mode (recommended)

- Every mode reads with `-copyts` and writes with `-fps_mode passthrough`, so frames keep their source PTS and none
  is duplicated or dropped. No mode uses `fps`. Interval mode becomes a select: `select='isnan(prev_selected_t)+
  gte(floor(t/N),floor(prev_selected_t/N)+1)'` picks the first source frame in each new N-second slot. A slot with no
  frame yields nothing, and `select` passes each source frame at most once, so no frame is ever sampled twice.
- `showinfo` is the last filter in every mode. The extractor pairs record k with `frame_<k+1>`, and the canonical time
  is `floor(pts × tb_num × 10⁶ / tb_den)` µs in exact integer arithmetic. Checked 2026-11-30 on 5 fps clips: per-slot
  first frames at 0.2s/1.2s/2.2s log pts 2048/12288/22528 (tb 1/10240), against 0/10240/20480 from a clip at 0s.
- That one value forms the keyframe ID (`raw = relPath + "#" + µs`), the blob key (from the instance), the parent's
  reference and the timestamp fact. Neither index × interval nor `formatTimestamp` stays in identity. Two frames
  sharing one value (a time base finer than 1 µs) make the extraction `failed` (D5).
- Rejected: `fps` (re-times frames onto the grid; moved frames keep the old ID); `pts_time` text; `-frame_pts` names.

## Risks / Trade-offs

- Every commit, document, passage, author, branch and media ID changes once (beta.12 reseed); most get longer.
- The digest form is distinct only by SHA-256; three media components gain similar lifecycle code; the keyframe
  regressions need ffmpeg in CI. Interval keyframes may sit up to one frame after the slot start, not exactly on it.

## Migration Plan

Clean storage break plus reseed; no aliasing, no rewriting. The beta.12 adoption note (#408) and ROADMAP name the
changed ID families and say to clear the media store with the graph. AGENTS.md's identity table says "full commit SHA".

## Open Questions

None. The 2026-11-30 judge rulings on PR #492 resolved keyframes as D5 and D6.
