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

### D1. A gone set, sent whole (recommended)

- **A (recommended):** the component keeps `gone map[string]struct{}`. After a completed pass, and on a watch delete
  event, each removed key joins it and is forgotten by the tracker (the gone set now owns it). A key a pass ingests
  again (create) leaves it. Either change makes a request owed. `retractionRequest` builds `Absent` from the sorted
  set. An empty set is sent only by D3's start-up request, never by an ordinary poll with no change.
- **B:** keep removed keys in the tracker until a later listing shows them. Same effect, but couples change detection
  to retraction and does not survive a restart.
- **C:** a "present set" oracle in `graph.LifecycleRunRequest`. No growth, but changes `entity-staleness` and the
  pass, and puts the whole listing in each request.

### D2. One request in flight, owed until accepted (recommended)

- **A (recommended):** one sender worker per component. Events set `owed` and wake it. It sends the current set; on
  acceptance it clears `owed` unless a change arrived meanwhile, and on refusal or error it keeps `owed`, enters the
  existing `lifecycleFailing` state and waits one poll interval before trying again. A burst of 1,000 deletions is
  then one or two requests, never 1,000.
- **B:** the handler emits one batched delete event per poll. Smaller send count, but changes `handler.ChangeEvent`
  use for this source and still needs the retry.

### D3. Start-up reconcile from the graph (recommended)

- **A (recommended):** after the first completed listing, the sender first lists this source's documents with
  `prefixlist.All` over the pattern `<org>.<platform>.<system>.web.doc.*`, keeps those whose owner fact equals
  `c.owner()`, and adds to `gone` each `DocFilePath` the tracker and the last pass's skipped keys do not hold. Only
  then is `reconciled` set and one request sent, even with an empty set. A failed or truncated listing (budget:
  supersession's `DefaultMaxEntities`, 200,000) sends nothing and is tried again one poll interval later; meanwhile
  removals still join `gone`. This also recovers a request discarded at Stop (#449 comment 1).
- **B:** no read; restarts become accepted limits (an earlier marker clears on the next deletion; an object deleted
  while down is never marked).
- **C:** persist `gone` in a KV bucket. Survives restarts but not a request lost before it was persisted, and adds
  an operational bucket for state the graph already holds.

## Risks / Trade-offs

- **Growth.** `gone` holds every owned document still in the graph that the bucket lacks. A request near NATS's
  1 MiB payload (about 10,000 keys of 80 bytes) is refused; the source logs the failing state and retries each poll.
  Marked `// shortcut:` with the upgrade path (D1 C).
- **Start-up delay.** Marking after a restart waits for the graph to answer one listing.
- **Skipped objects.** A key the last pass skipped as unreadable is treated as present at start-up, so a transient
  read failure never marks a live object; a later pass that no longer lists it removes it as usual.
- **Seams.** Tests inject the trigger sender and the listing client (as doc-source injects `linkLister`), so no
  test needs NATS.

## Migration Plan

None. No ID, payload or stored state changes; the first start after the upgrade reconciles from the graph.

## Open Questions

None beyond the decisions above; each names its recommended option.
