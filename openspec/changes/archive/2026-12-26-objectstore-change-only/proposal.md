# An object-store source names only what changed in a staleness request

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:51fddad204b6

Track: design (wire contract, staleness pass; adds an `entity-staleness` Requirement overriding the absent-set rule,
since that one is past the 500-character limit; modifies two `object-store-source` Requirements). No gate file.

## Why

#891. Since #449 (30d406f) every object-store request names every document the bucket has ever lost, because the
absent-set pass treats any path a request does not name as present and clears its marker
(`processor/supersession/lifecycle.go` `livenessOracle`). The graph keeps a deleted object's documents, so the set
only grows. NATS's default 1 MiB payload holds about 10,000 keys of 80 bytes: a bucket of rolling artifacts losing 50
objects a day reaches it in about 200 days, and from then on every request is refused and that bucket's staleness
stops, new deletions included, with only a `lifecycleFailing` log line. The owner shipped #449 with this disclosed.

## What Changes

- `graph.LifecycleRunRequest` gains `changes_only` and `present`. A change-only request marks the paths in `absent`,
  clears the ordinary marker of the paths in `present`, and leaves every other path's file marker as it is. A request
  without `changes_only` behaves exactly as today, so doc, config, AST and media sources are untouched.
- objectstore-source sends change-only requests. It names a gone key until the graph shows its document marked, and a
  returned key until the graph shows it unmarked (the #496 check, now per key), then stops naming it. A request names
  at most 2,000 keys; the rest follow as earlier ones confirm (Q1).
- The start-up read compares the graph with the first listing: an unlisted owned document without a marker is to be
  marked, a listed one with a marker is to be cleared. Documents already right are not named.
- The start-up request is still sent when it names nothing, so a shrunk object's passages are judged at each start.
- The README's growth note goes; the `// shortcut:` at `retractionRequest` is replaced.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **An explicit `changes_only` flag (recommended).** Old full-set requests keep their meaning bit for bit; a reader of
  the request sees which oracle it carries. Alternative: infer the mode from a non-empty `present`; then a change-only
  request with nothing returned would read as a full set and clear every other marker.
- **An unnamed path follows its document's marker (recommended).** Gone when the document carries `file_deleted` or
  `path_missing`, present when it carries neither, untouched when the path has no document; so passages a part-failed
  pass left wrong still heal on the next request, as today. Alternative: skip every marked unnamed path; such
  passages then stay wrong for good.
- **The start-up request is sent even when empty (recommended).** It is the only pass that marks a shrunk object's
  leftover passages in a bucket that sees edits but no deletions. Alternative: send nothing; those stay live.
- **A poll losing more than about 10,000 objects (design.md Q1): fix (owner chose this, 2026-12-26).** An S3 expiry rule on a large
  bucket can do this; one request would exceed 1 MiB and be refused for good, a restart included. Fix: at most 2,000
  keys per request, about +30 lines. Alternative: disclose.

## Cost and risk

About 180 lines across `graph/`, `processor/supersession` and `processor/objectstore-source`, plus tests. One new
oracle branch in the staleness pass; a mistake there could clear a marker a change-only request did not name, so the
tests pin that case first.

## Non-goals

- Other sources' requests, the request queue's merge rules, persisting tracker state, passages a part-failed pass
  missed (#496 Q2 stays disclosed).

## Consumers
SemTeams and SemDragon agents reading a busy object-store bucket keep seeing deleted objects marked stale after its
deletion history passes 10,000 objects.
