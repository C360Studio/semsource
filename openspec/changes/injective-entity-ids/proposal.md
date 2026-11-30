# Injective commit, media and document entity IDs

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:6c4f0735f109

Track: design (identity break riding the beta.12 reseed; touches entity-identity-safety and entity-staleness).

## Why

#453, #454, #455, ruled 2026-11-30: fix before the beta.12 tag, which is already a storage break. The ID schemes
for git commits, media files, and documents, passages, git authors and branches let two distinct things share one
entity, and nothing reports it. Revised after the 2026-11-30 judge rulings and review round 1 on PR #492.

1. **Git commits** use a 7-character SHA prefix (`handler/git/handler.go:530`).
2. **Media files** use a 6-character content-hash prefix (`handler/image/handler.go:184`, video and audio `:193`):
   collisions share a blob, an edit orphans the old entity, a delete is never marked, and an edit that moves a
   keyframe leaves the old frame live, served by the new frame's index-keyed blob.
3. **Documents, passages, git authors and branches** use the lossy `SanitizeInstance` (`entityid/entityid.go:318`).
   A hash suffix alone is not enough: `feature/x` would become `feature-x-217d2bf5`, which is also a legal branch name.

## What Changes

- A commit's ID carries its full SHA. The short SHA stays a fact.
- A new reversible encoding builds the instance for documents, passages, object-store documents, git authors and
  branches, media files and keyframes. Letters, digits and `-` stay as they are; every other byte, the escape marker
  `_` included, becomes `_` plus two hex digits, so two names never encode alike and `main` stays `main`. A leading
  `0` or non-alphanumeric is escaped too, behind a `0`: `0-intro.md` becomes `0_30-intro_2emd`. An ID over 256
  bytes takes a marked SHA-256 form, which a namespace plus platform ID capped at 76 bytes leaves room for; a git
  name or commit that still cannot fit is refused loudly and nothing is published or stored for it.
- A media file's ID comes from its path within its root. Its blob, thumbnail and keyframe keys hash the full ID,
  computed before any blob is written, so they stay distinct even on a case-insensitive store. Two roots of one
  media kind that share a directory name are refused before ingest, as other sources already are.
- Media sources join the staleness pass (owner facts, keyframes carry their video's path, triggers on seed and watch).
- A keyframe is identified by its selected source frame's presentation timestamp in microseconds, read from ffmpeg,
  in every mode, instead of output index × interval rounded to whole seconds. Interval mode picks the first source
  frame in each slot instead of re-timing frames onto a grid. Its ID, blob key and video reference use that value.
- After a complete extraction, a video lists its current keyframes; once the graph holds that list, however late, the
  pass marks any keyframe it no longer lists, even at equal count. A missing or unreadable frame fails it.
- Tests first, each failing on main: the full list is in `tasks.md` §1.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Every commit ID changes once,** to the full SHA. A commit ID built from a short SHA no longer resolves.
- **Document, passage, author, branch and media IDs change once** to the escaped form, such as `docs_2fa_2emd` for
  `docs/a.md`. They are longer and harder to read by eye, but two names can never share an ID.
- **Very long names get a hashed ID** instead of a truncated one; a namespace plus platform ID over 76 bytes is
  refused at startup to leave room for it. A git name or commit too long even then is refused, logged and counted.
- **A media file is identified by where it lives, not what it contains.** Editing updates the entity in place; two
  copies at two paths are two entities; a media source whose roots share a directory name will not start.
- **Keyframe IDs follow the frame's real time,** to the microsecond, so a cut moved from 10s to 12s, or within one
  second, is a new keyframe.
- **Deleted media files, and keyframes an edit drops, are marked stale,** even when the graph applies the edit late
  and the video then sits idle: the source keeps waiting while it runs. Videos gain a keyframe list and status fact.

## Out of scope

- The AST file fold (#380), which keeps `SanitizeSegment` and its guard.
- Garbage-collecting blobs of deleted media; the beta.12 adoption note says to clear the media store with the graph.
- The branch `head_sha` fact, which stays short.
