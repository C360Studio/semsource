# Design

## Context

- Git: `shortSHA` (`sha[:7]`, `handler/git/handler.go:530`) builds the commit ID and edge hints; authors and branches
  use `SanitizeInstance` (`entities.go:39-215`).
- `SanitizeInstance` (`entityid/entityid.go:318`) is lossy. `SanitizeSegment` (`:363`) passes a valid input through
  and hash-suffixes an altered one, so `feature-x-217d2bf5` and `feature/x` meet. `Build` truncates past 256 bytes.
- Docs: `DocumentEntityID` (`handler/doc/entities.go:87`, also objectstore and code-context) and `chunkInstance`.
- Media: `instance := hash[:6]` (`handler/image/handler.go:184`; video and audio `:193`); blob keys use the root or
  system. Keyframes are `hash[:6]-<timestamp>` (`video :259`), blobs keyed by frame index, with no file path; scene
  and I-frame times are output index × interval in whole seconds (`:425-595`); an unreadable JPEG is skipped and the
  partial list returns nil (`:469-489`). Media systems are `SystemSlug(root)`, the root's base name (`video :199`).
- Staleness: media sources have no owner fact or trigger; `pathOf` reads code, doc and config paths
  (`processor/supersession/lifecycle.go:567`); passages are judged by their parent's count; cfgfile is the template.

## Goals / Non-Goals

Goals: distinct commits, names, files and frames never share an entity ID or a blob key; an edit leaves no unmarked
obsolete entity; a failed extraction marks nothing. Non-goals: AST (#380), media blob GC, the branch `head_sha` fact.

## Decisions

### D1 Commit identity: the full SHA (accepted)

Instance = full object name (40 or 64 hex) on both builder paths and edge hints; `shortSHA` stays only for the
short-SHA and branch `head_sha` facts. A consumer that built IDs from short SHAs gets not-found, never a wrong commit.
Git systems are uncapped, so `newCommitEntity` refuses, logs and counts a commit whose ID `Build` would shorten; no
shortened commit ID, or triple naming one, is published (#515).

### D2 Name-derived instances: reversible escape encoding (option C, recommended)

- `entityid.EncodeInstance(raw)`: bytes in `[A-Za-z0-9-]` pass through; every other byte, `_` included, becomes
  `_` + two lowercase hex digits. A first byte that is `0` or not alphanumeric is escaped too, behind a `0` prefix;
  empty input is `0`. Every non-empty output starting with `0` thus starts with `0_`, and decoding is unique, so the
  encoding is injective without a hash. `main` → `main`, `feature/x` → `feature_2fx`, `feature-x-217d2bf5` → itself.
- `entityid.BuildEncoded(org, platform, system, domain, type, raw) (string, error)` plus an `Authority` method. If
  the encoded ID exceeds `MaxEntityIDBytes`, the instance becomes `0h` + the full SHA-256 hex of `raw`, a namespace
  no encoded output enters; distinctness rests on SHA-256. If even that does not fit, it returns an error and never
  truncates. Callers count the error, log the name, and publish or store nothing for it.
- Budget (#516): `MaxAuthorityPairLen` (83, was 141) reserves that 66-byte instance beside an 80-byte system, 10-byte
  domain and 12-byte type; config load refuses `namespace` + `platform_id` over 76. Doc, object-store and media
  systems are capped at 80, so their names always hash; only git, whose systems are uncapped, can still refuse.
- Call sites: doc parent `raw = path`; passage `raw = path + "#" + %04d ordinal` (the last `#` splits, since an
  ordinal has no `#`); git author `raw = email`; branch `raw = name`. `SanitizeInstance` is deleted.
- Rejected: A (`SanitizeSegment`), because of the literal-output collision above. B (a fold guard), because it
  refuses ordinary object keys (`2024.01/r.md` against `2024-01/r.md`) depending on walk order. IDs stay opaque.

### D3 Media identity: root-relative path, encoded before any write (recommended)

- Instance: `BuildEncoded` with `raw = filepath.ToSlash(relPath)`; keyframes use `raw = relPath + "#" + <D6 time>`.
  The ID is built first; on error the file is skipped before any blob write. Every blob key is `<kind>/<lowercase hex
  SHA-256 of the full entity ID>/<suffix>` (`original`, `thumbnail`, `keyframe`; `mediaroots.BlobKey`), never a frame
  index, so keys stay distinct on a case-folding store where `photos`/`Photos` collide; this rests on SHA-256.
- Roots: two roots of one media kind with one system are refused before ingest (`collisions.go`, at validate, boot
  and runtime add) and by the media handlers themselves; tested with `/a/photos` and `/b/photos` `cover.png` files.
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
  `skipped`. The predicates are registered in `source/vocabulary/media.go`.
- **Success** means all of these hold: ffmpeg exits 0; the JPEGs are exactly `frame_0001` … `frame_N`; N equals the
  number of `showinfo` frame records; every JPEG reads; every frame has a D6 time; and no two frames share one.
  Anything else, a partial read included, is `failed`. Zero frames under all of these is a successful empty set.
- A listing is the references plus `source.media.keyframe-count`; a count of zero is an empty listing whatever
  references an earlier write left (`graph.KeyframeListing`, read by the source and the pass). The seed reconciles a
  video whose stored listing differs, or a failed or skipped one over stored references, removing them; an unchanged
  restart still skips reconcile (#336).
- The pass, for a keyframe whose path is present: if the parent (via `source.media.keyframe-of`) says `ok` and does
  not list it, mark it `keyframe_removed`; if it lists a marked keyframe, clear it; other statuses give no evidence.
  A missing path takes a filesystem reason (`file_deleted`, else `path_missing`); presence follows the media walk.
- A publish that starts or continues a pending change carries `source.media.keyframe-publication`: one opaque stamp,
  fresh per publish (a per-process random prefix and a counter, so distinct across restarts; a redelivery keeps it),
  in the same parent write and envelope as the references and count; a settled, unchanged seed carries no new stamp.
- Before publishing an ok video, video-source reads the stored video by exact ID; a differing listing, a failed read,
  an absent parent (its first publish may be queued) or an unjudged earlier change is a change, and a newer change
  takes over the earlier's obligation. Its worker polls in rounds of at most 2 minutes, re-arming after a delay that
  doubles up to 2 minutes while the change is current and the component runs; shutdown cancels (the next seed's pass
  covers it), and a frozen source starts no worker (D4). Applied means one read shows both its own stamp and the
  expected listing; then it triggers the pass (a first publish with no predecessor clears without one), and only an
  accepted trigger clears that generation; a refused one re-arms (Q1 and write-stamp rulings, PR #492).
- Rejected: listing equality alone (an earlier revision can match it), KV-revision counting (other writers and no-op
  writes move it), child presence (no fence on the parent), a fixed final retry, and a passages-style count check.

### D6 Keyframe time: the selected source frame's PTS, in microseconds, in every mode (recommended)

- Every mode reads with `-copyts` and writes with `-fps_mode passthrough`, so frames keep their source PTS and none
  is duplicated or dropped. No mode uses `fps`. Interval mode becomes a select: `select='isnan(prev_selected_t)+
  gte(floor(t/N),floor(prev_selected_t/N)+1)'` picks the first source frame in each new N-second slot. A slot with no
  frame yields nothing, and `select` passes each source frame at most once, so no frame is ever sampled twice.
- `showinfo` is the last filter in every mode. The extractor pairs record k with `frame_<k+1>`, and the canonical time
  is `floor(pts × tb_num × 10⁶ / tb_den)` µs in exact integer arithmetic. Checked 2026-11-30 on 5 fps clips: per-slot
  first frames at 0.2s/1.2s/2.2s log pts 2048/12288/22528 (tb 1/10240), against 0/10240/20480 from a clip at 0s.
- That one value forms the keyframe ID (`raw = relPath + "#" + µs`), the blob key (from the ID), the parent's
  reference and the timestamp fact. Neither index × interval nor `formatTimestamp` stays in identity. Two frames
  sharing one value (a time base finer than 1 µs) make the extraction `failed` (D5).
- Rejected: `fps` (re-times frames onto the grid; moved frames keep the old ID); `pts_time` text; `-frame_pts` names.

## Risks / Trade-offs

- Every commit, document, passage, author, branch and media ID changes once (beta.12 reseed); most get longer. The
  digest form is distinct only by SHA-256; keyframe regressions need ffmpeg in CI; interval keyframes may sit a frame
  after the slot start; a graph that never applies a listing keeps one polling worker per pending video (D5); the
  publication stamp replaces one fact per changed publish, so the parent changes even when its listing returns.

## Migration Plan

Clean storage break plus reseed; no aliasing, no rewriting. Config break (#516): `namespace` + `platform_id` over 76
bytes (134 was allowed) now fails `semsource validate` and boot; operators shorten them before the reseed. The beta.12
adoption note (#408) names this and the changed ID families, and says to clear the media store with the graph.
