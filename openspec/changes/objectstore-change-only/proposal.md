# An object-store source names only what changed in a staleness request

Approved-by:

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
  returned key until the graph shows it unmarked (the #496 check, now per key), then stops naming it.
- The start-up read compares the graph with the first listing: an unlisted owned document without a marker is to be
  marked, a listed one with a marker is to be cleared. Documents already right are not named.
- With nothing to change the source sends nothing (today it sends an empty set at start-up and after the last return).
- The README's growth note goes; the `// shortcut:` at `retractionRequest` is replaced.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **An explicit `changes_only` flag (recommended).** Old full-set requests keep their meaning bit for bit; a reader of
  the request sees which oracle it carries. Alternative: infer the mode from a non-empty `present`; then a change-only
  request with nothing returned would read as a full set and clear every other marker.
- **Unnamed paths: file markers stay, passages still judged (recommended).** In a change-only pass a path it does not
  name is skipped when any of its entities carries `file_deleted` or `path_missing`; otherwise it is present, so a
  shrunk document's passages are still marked as every pass does today. Alternative: skip every unnamed path, and
  object-store passages are judged only on the passes that name their document.
- **Send nothing when nothing changed (recommended).** The start-up read now names returned keys itself, so the empty
  start-up request no longer clears anything. Alternative: keep sending it, one full listing pass per start.
- **A single poll losing more than about 10,000 objects (design.md Q1): disclose (recommended).** That one request
  still overflows 1 MiB and is refused until the confirm check drops keys, which it cannot while nothing is marked.
  Alternative: split a request into chunks of 2,000 keys, about +30 lines.

## Cost and risk

About 150 lines across `graph/`, `processor/supersession` and `processor/objectstore-source`, plus tests. One new
oracle branch in the staleness pass; a mistake there could clear a marker a change-only request did not name, so the
tests pin that case first.

## Non-goals

- Other sources' requests, the request queue's merge rules, persisting tracker state, passages a part-failed pass
  missed (#496 Q2 stays disclosed).

## Consumers

SemTeams and SemDragon agents reading a busy object-store bucket keep seeing deleted objects marked stale after its
deletion history passes 10,000 objects.
