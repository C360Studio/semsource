# Design: an object-store source names every gone object in each retraction

## Context

- The absent-set oracle (`processor/supersession/lifecycle.go:527-540`) marks an owned path named in `Absent` and
  treats every other owned path as present, clearing its ordinary marker. `entity-staleness` specifies this: the set
  is what the caller's completed enumeration found gone.
- objectstore-source builds `Absent` from one pass's `Removed` (`processor/objectstore-source/component.go:411-430`),
  forgets those keys at once (`:448-450`) and sends from a worker (`:452-464`); a watch delete event sends a request
  per key (`:530-533`). `Removed` is `previous` minus the listing (`handler/objectstore/changes.go:116-120`), so a
  forgotten key is never named again. The comment at `:443-447` says a failed retraction is re-derived; it is not.
- Absent-set requests never merge (`processor/supersession/lifecycle_queue.go:65-93`); the queue holds 256 (`:17`).
  `graph.PublishLifecycleTrigger` returns once the request is accepted into that queue (`graph/lifecycle.go:172-197`).
- The tracker is in memory (`changes.go:146-157`), so a restart starts with no removals known.
- Documents carry `source.DocFilePath` = the object key (`handler/doc/entities.go:107`) and the owner fact
  (`component.go:359`); their IDs are `<org>.<platform>.<system>.web.doc.<encoded key>` (`handler/doc/entities.go:94`).
  `graph/prefixlist.All` pages a pattern listing to completion and reports truncation; doc-source and ast-source use it.

## Goals / Non-Goals

Goals: every request names every owned document the bucket no longer holds, across polls and restarts; a burst of
deletions cannot overflow the queue; a refused request is sent again. Non-goals: the lifecycle contract, the staleness
pass, #496's "send until a pass confirms the mark".

## Decisions

### D1. A gone set in the tracker, sent whole (recommended)

- **A (recommended):** `objectstore.Tracker` keeps `gone` beside `observed`, under the same lock. At the end of each
  completed pass the handler moves the pass's `Removed` keys from `observed` to `gone` and drops from `gone` every
  key the pass listed, in one locked step, and keeps that pass's listed keys (skipped included). When `gone` changed
  it signals the component once (a cap-1 channel), so a pass removing 1,000 keys is one signal, not 1,000. Watch
  delete events stop driving retraction. Build `Absent` from the sorted current snapshot. Send a non-nil empty `Absent`
  whenever a send is due and nothing is gone, including start-up, the last key returning, and retry.
- **B:** the component keeps the set and reacts to each delete event. One poll's burst then queues many growing
  requests, each a full pass (review finding), and the start-up compare races the tracker.
- **C:** a "present set" oracle in `graph.LifecycleRunRequest`; see Open Questions.

### D2. One sender, owed until accepted (recommended)

- **A (recommended):** one sender worker per component, started whether or not watch is enabled. A signal sets
  `owed`. It sends the current snapshot; on acceptance it clears `owed` unless another signal arrived, and on refusal
  or error it keeps `owed`, enters the existing `lifecycleFailing` state and tries again after one poll interval on
  its own timer (injected clock in tests), so a source with watch off still retries.
- **B:** keep the per-key send and add a retry. Fills the 256-slot queue on a burst.

### D3. Start-up reconcile from the graph (recommended)

- **A (recommended):** after the first completed pass, the sender lists this source's documents with
  `prefixlist.All` over the pattern `<org>.<platform>.<system>.web.doc.*`, keeps those whose owner fact equals
  `c.owner()`, and hands their `DocFilePath` values to `Tracker.Reconcile`, which, under the tracker lock, adds each
  path the latest completed pass did not list. Keep graph-owned listed keys eligible for removal even without a
  successful read token: `Reconcile` gives each one tracker membership with an empty token (as `Invalidate` does), so
  a completed listing that loses such a key moves it to `gone` with no further graph read. Only then is `reconciled` set and one request sent, even with an empty
  set. A failed or truncated listing (budget: supersession's `DefaultMaxEntities`, 200,000) sends nothing and is tried
  again one poll interval later; meanwhile passes still update `gone`. This also recovers a request discarded at
  Stop (#449 comment 1). With watch off, the seed is the only pass, and the sender's timer retries the read.
- **B:** no read; restarts become accepted limits (an earlier marker clears on the next deletion; an object deleted
  while down is never marked).
- **C:** persist `gone` in a KV bucket. Adds an operational bucket for state the graph already holds.

## Risks / Trade-offs

- **Growth.** Disclosed per Q1 A: a `// shortcut:` at the snapshot that builds `Absent`, the README's source-type
  note, and #891.
- **Start-up delay.** Marking after a restart waits for the graph to answer one listing.
- **Skipped objects.** A key the latest pass listed but skipped (unreadable, empty) counts as listed at start-up, so a
  transient read failure never marks a live object; if it is graph-owned it keeps tracker membership, so its later
  deletion is still retracted (judge ruling on PR #887, round 1).
- **Accepted limits (contrived, from the specialist review):** a bucket of more than 200,000 documents never
  reconciles after a restart; narrowing the configured prefix across a restart marks the documents now outside it
  `file_deleted`; a request accepted and then lost while the process keeps running is resent only at the next change
  (#496).
- **Seams.** Tests inject the trigger sender and the listing client (as doc-source injects `linkLister`), so no
  test needs NATS.

## Migration Plan

None. No ID, payload or stored state changes; the first start after the upgrade reconciles from the graph.

## Open Questions

### Q1. The gone set only grows: fix now or disclose — owner chose A, disclose (2026-12-26)

The graph keeps a deleted object's entities, so `gone` holds every document the bucket ever lost and each request
carries all of it. NATS's default 1 MiB payload (no override in `deploy/`) holds about 10,000 keys of 80 bytes. A
bucket of rolling artifacts losing 50 objects a day reaches it in about 200 days; after that every request is refused
and that bucket's staleness stops, new deletions included, with only a `lifecycleFailing` log line.

- **A (recommended; chosen):** ship this change with the limit marked `// shortcut:` and stated in the object-store
  docs; follow-up #891 (placement by a judge, suggested F2 next to #496) holds an additive request mode: the request names only newly gone keys
  to mark and reappeared keys to clear, and unnamed paths keep their marker. #496's "forget only after a pass
  confirms the mark" needs the same contract change. Cost here: none extra.
- **B:** do the additive mode in this change: a new `graph.LifecycleRunRequest` field, a second oracle in
  `processor/supersession/lifecycle.go`, and a modified `entity-staleness` Requirement; the start-up reconcile then
  also sends the reappeared set. Roughly +150 lines and tests across two capabilities, and it touches the lifecycle
  code #421 (PR #886) may also change.

Owner's answer, relayed unchanged by the coordinator (t167) on 2026-12-26: "#449: disclose".
