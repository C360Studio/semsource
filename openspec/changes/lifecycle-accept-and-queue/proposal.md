# Lifecycle passes run queued on supersession's own context; a stop flush leaves the deadline to others

Approved-by:
Track: design (changes what the lifecycle-trigger reply means for all four source callers; tag blocker for beta.12).

## Why

#438 (reopened) and #439, both blockers for the beta.12 tag (#408), measured on the mini's 42k-entity instance (#407):

1. **A staleness pass never finishes at scale.** supersession runs each pass synchronously inside its
   `SubscribeForRequests` handler (`processor/supersession/component.go:199`,
   `processor/supersession/lifecycle.go:40-50`). The handler's context is the component's Start context plus semengine's
   fixed 30 s `DefaultRequestHandlerTimeout` (semengine `natsclient/request.go:258-267`), so a 42k-entity pass is cut
   off at 30 s. The AST trigger also gives up at 30 s (`graph/lifecycle.go:127-149`, `lifecycleTriggerTimeout`) and
   counts that as a failure, which clears #441's flag, so every 60 s sweep sends another pass. Idle cost stays at
   about 140% semsource and 175% NATS, and staleness marking never completes.
2. **Stop can't end a running pass.** The handler runs under the Start context, not `runCtx`, so `Stop`'s cancel
   (`component.go:341-343`) never reaches a pass already running. `sub.Drain` waits out the whole pass and uses up the
   shared 30 s `StopAll` deadline (`cmd/semsource/run.go:219`). Every component stopped after it then fails, which is
   how objectstore and graph-index came to be named in #439. The mini measured that an idle stop with no pass running
   exits 0 in 12–30 ms.
3. **entitypub's stop flush can use up the shared deadline.** On stop, `drainLoop` flushes under the publisher's run
   context with the 90 s per-entity retry budget (`internal/entitypub/publisher.go:63`, `:458-463`, `:593-613`). When
   GRAPH refuses writes, one component's flush runs past the 30 s deadline that every later component shares.

## What Changes

- **The lifecycle trigger becomes accept-and-queue.** The handler still decodes and validates the request
  synchronously and refuses an invalid or `source_removed` request with an error reply, as it does today. A valid
  request is queued and the handler replies `accepted` at once. One worker runs queued passes on supersession's
  `runCtx`, serialized by `runGate` as now, with no 30 s cap. A new request identical to one still waiting in the
  queue is merged into it (#446).
- `LifecycleRunResponse` gains `accepted`; its counts are no longer filled in by the trigger reply. Sources already
  discard the reply (`_`), so the four callers (ast, doc, cfgfile, objectstore-source) only change what success means.
- A pass that fails after being accepted is logged through a new edge-triggered condition (ADR-0011, as the sources
  already do), so a run of failures is one WARN rather than one per pass. On the AST side it is retried by the
  30-minute resync (`lifecycleResyncInterval`, #441), not by the next sweep.
- **Stop ends a running pass:** cancelling `runCtx` ends both the queued and the running pass, and `workers.Wait`
  joins the worker.
- **entitypub's stop flush is bounded:** it gets at most half of the time left on Stop's context. Entities not
  delivered by then are counted as lost, loudly (the "never drops silently" requirement), and Stop still returns its
  existing "undelivered entities" error.

## Capabilities

- `entity-staleness`: ADDED "A lifecycle request is accepted and queued, not run inside the request" and "Stop ends a
  running staleness pass".
- `entity-publish-integrity`: ADDED "A stop flush leaves the shared stop deadline to later components".

## Decisions you are making by approving

- A lifecycle trigger reply means "accepted", not "done": a caller learns about a failed pass only from
  supersession's logs, and the AST source retries it on its 30-minute resync.
- A staleness pass has no time cap other than Stop; a pass at 42k entities may take minutes.
- Identical waiting requests merge; different requests (another root or a different absent set) still queue
  separately.
- A stop with undelivered buffered entities still exits 1, because entities were lost and that stays loud. It just no
  longer starves the components stopped after it. A stop with nothing undelivered and no pass running exits 0.

## Non-goals

Raising semengine's request-handler timeout or the `StopAll` deadline; merging different requests for one scope;
reporting pass results back to the requester; #445 (nested git boundary); #447 (embedding lag).
