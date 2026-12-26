# Design: an object-store source sends a retraction again until the graph shows it

## Context

- Since #449 (30d406f) objectstore-source keeps the whole gone set and has one sender, `runRetractions`
  (`processor/objectstore-source/component.go`). It sends at start-up after `reconcileGone`, on each gone-set change
  signal, and after a refusal (one poll interval later). An accepted send clears `owed`.
- Acceptance means queued (`graph/lifecycle.go`, `PublishLifecycleTrigger`, `LifecycleRunResponse`). The pass may
  later fail; supersession re-runs only revision conflicts, index lag and `SeedSweep` transients
  (`processor/supersession/lifecycle.go` `runLifecyclePass`), and logs the rest. Marks are written one entity at a
  time (`lifecycleAttempt`), so a failure can leave some of a request's entities unmarked.
- The pass's listing can omit a key overwritten while it runs (semengine#821, open). A deleted object's entities are
  normally not written, so this is rare; the failed pass is the ordinary case.
- The start-up read lists `<org>.<platform>.<system>.web.doc.*` with `prefixlist.All` (budget 200,000) and keeps the
  documents whose owner fact equals `c.owner()` (`ownedPaths`). A document's staleness marker is the
  `entity.lifecycle.stale` triple (`source/vocabulary/lifecycle.go`).
- Absent-set requests never merge in the staleness queue (`processor/supersession/lifecycle_queue.go` `push`).

## Goals / Non-Goals

Goals: a gone key whose document a pass left unmarked is sent again without a new deletion or restart; no request
storm while a pass is slow; nothing sent or listed once the graph agrees. Non-goals: the lifecycle contract, the
staleness pass, a reappeared object whose marker a missed pass did not clear, #891's growing set.

## Decisions

### D1. Confirm from the graph after each accepted send (recommended)

- **A (recommended):** after an accepted send, the sender enters `confirming` and arms a check timer. A check runs
  the same document listing as `reconcileGone` (factored into one `listDocuments` helper) but does not touch the
  tracker. For each key in the current `Gone()` it looks for an owned document with that `DocFilePath`: none, or one
  carrying `entity.lifecycle.stale` with any reason, confirms it. If every key is confirmed, `confirming` ends and the
  timer stops. Otherwise `owed` is set and the current set is sent (the ordinary send path, so a refusal enters the
  existing retry). A failed or truncated listing sends nothing and waits for the next check. An empty gone set is
  confirmed without a listing.
- Why not re-run `Reconcile` on each check: merging graph documents the latest completed listing lacks would race a
  pass that has published a new object's document but not yet recorded its listing, marking a live object gone.
  The start-up read accepts that once; a periodic check would repeat it.
- **B:** set `SeedSweep` on object-store requests so supersession retries a transiently failed pass. One line, but a
  pass that misses the document (#821) or fails three times stays unrecovered. Could be added beside A; not proposed.
- **C:** make the trigger reply after the pass with the marked set. Changes the lifecycle contract and makes the
  sender wait behind every queued pass.

### D2. Backoff (recommended)

- **A (recommended):** the first check waits one poll interval; each unconfirmed check doubles the wait, capped at 16
  poll intervals (16 minutes at the default 60 s). A gone-set change resets the wait to one interval. Injected
  `after` clock as today, so tests use a fake.
- **B:** one interval every time. A pass longer than the interval would get a redundant request queued per interval,
  and absent-set requests do not merge.

### D3. Documents only (owner chose Q2 A: disclose)

The listing is the documents', as at start-up. A passage left unmarked beside its marked document is not detected;
this is disclosed in a `// shortcut:` at the check and a line in the object-store docs.

## Risks / Trade-offs

- **Redundant passes.** While a long pass runs, a check sees the document unmarked and sends again; the backoff bounds
  this to about five extra requests before the cap, then one per 16 intervals, with at most one send in flight.
- **Listing cost.** One paged document listing per check while unconfirmed; a bucket that never confirms (a key whose
  document a pass refuses every time) pays one listing per 16 intervals. Logged once by a new edge-triggered state, as
  `lifecycleFailing` is, cleared when the graph agrees.
- **Accepted limits:** if the document listing exceeds 200,000 documents, start-up reconciliation retries without sending, and a truncated confirmation check retries the listing without triggering a resend; a
  document marked by another source's pass at the same key counts only when its owner fact matches.

## Migration Plan

None: no ID, payload, request or stored-state change.

## Open Questions

### Q1. Take #891 in this PR? — owner chose A, keep separate (2026-12-26)

#891 adds a change-only request mode: a request names newly gone and reappeared keys, and unnamed paths keep their
marker. Its source side must drop a key from requests once a pass has marked it, which is this change's check. So
one change could fit both.

- **A (recommended):** keep #891 separate. This PR stays in `object-store-source`; #891 then adds the request field,
  the second oracle in `processor/supersession/lifecycle.go`, the `entity-staleness` delta, and uses D1's confirmed
  set as the keys it stops sending. The owner chose to disclose #891's limit (about 200 days for a busy bucket).
- **B:** take #891 here. About +150 lines and tests across `graph/`, `processor/supersession` and this source, three
  capabilities, and a supersession change reviewed together with this one.

### Q2. Passages a part-failed pass missed: fix or disclose? — owner chose A, disclose (2026-12-26)

- **A (recommended): disclose** as an accepted limit in the `// shortcut:` and the object-store docs. Needs a pass to
  fail between a document's mark and one of its passages; the document itself is marked, so readers of documents see
  the object gone.
- **B: fix** by listing `<org>.<platform>.<system>.web.*` (documents and passages) in the check. Several times the
  listing cost, and a bucket with more than 200,000 documents plus passages never confirms.

Owner's answer, relayed unchanged by the coordinator (t167) on 2026-12-26: "#496: Q1 A, Q2 A".
