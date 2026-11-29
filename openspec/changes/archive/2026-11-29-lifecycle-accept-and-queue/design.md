## Context

The lifecycle trigger (`graph.LifecycleTriggerSubject`) is request/reply. supersession serves it with
`SubscribeForRequests` (`processor/supersession/component.go:199`), whose per-request context is the Start context
plus semengine's fixed 30 s handler timeout (semengine `natsclient/request.go:258-267`). Four sources send it from
background goroutines and discard the reply: ast (`processor/ast-source/component.go:881`), doc
(`processor/doc-source/component.go:598`), cfgfile (`processor/cfgfile-source/component.go:585`) and objectstore-source
(`processor/objectstore-source/component.go:420`). Passes are serialized by `runGate`.

## D1 Validate synchronously, run asynchronously

`handleLifecycleRun` keeps every check that can fail without touching the graph: decode, reason required,
`source_removed` refused (`SOURCE_LIFECYCLE_UNAVAILABLE`), org and systems required, org equal to the deployment
authority, plus the owner and oracle checks `runLifecyclePass` makes before it enumerates. A failing check is still an
error reply. A request that passes is queued, and the handler replies `{"accepted": true}`. The checks move into one
function, which both the handler and the queued pass call, so they can't drift apart.

Rejected: raising `SEMENGINE_NATS_REQUEST_HANDLER_TIMEOUT`. It is process-wide, it still caps a pass, and Stop still
can't reach the handler's context.

## D2 The queue

There is one FIFO of pending requests plus one worker started in `Start` with `c.workers.Go(..., runCtx)`. A new
request equal to one still pending (`reflect.DeepEqual` on the decoded request, after sorting `Systems`) is dropped
as merged, and the reply still says `accepted`. A request equal to the one *running* is queued, because that pass may
already have read the state the new request is about. The queue is bounded at 256 pending. Past that, the handler
replies with an error (`lifecycle queue full`), which the AST source treats as a failed trigger and retries on a later
sweep. Sources send at most one request per root per sweep or event, so the bound is not reached in normal operation.

## D3 Running a pass

The worker takes the next request and calls `runLifecyclePass(runCtx, req)`. `runGate` still serializes it against the
correspondence pass and the direct projectors. There is no timeout other than `runCtx`. An error goes to the
edge-triggered `lifecycleFailing` condition (Enter on error, Exit on the next success), as the sources' trigger
conditions work.

## D4 Stop

`Stop` already cancels `runCtx` before draining the subscriptions. The worker and the running pass see the
cancellation: `runGate.acquire`, the prefix queries and the mutation client all take the context. `workers.Wait(ctx)`
joins the worker. Pending requests are discarded; they are derived and re-sent by the next boot's sweep or by events.

## D5 Reply shape

`LifecycleRunResponse` gains `Accepted bool` (`json:"accepted"`). The count fields stay for compatibility and are zero
in a trigger reply. Tests that read the counts from the reply (`internal/governance/lifecycle_shared_system_integration_test.go:123,138`,
`staleness_lifecycle_integration_test.go:208,221`) instead wait on the graph state they assert, polling the marker
predicate, or on a test hook that reports a finished pass with its counts.

## D6 entitypub stop flush

When `Stop(ctx)` closes `p.stop`, the drain loop flushes under a context that ends at the earlier of the publisher's
run context and half the time left on Stop's `ctx` (when `ctx` has no deadline, the flush runs as today). Entities the
flush can't deliver in that window count as failed, which is the existing loud path (`p.failed`, the
`publishFailing` condition). Stop then returns its existing `stopped with N undelivered entities` error. The
publisher's own budgets (`deliveryBudget`, `maxPublishAttempts`) are unchanged for normal operation.

Rejected: dropping the error so the exit code is 0. Undelivered entities are lost work, and the spec requires that to
be loud.

## Verification

- Unit: a trigger whose pass blocks is answered `accepted` without waiting; an identical pending request merges; a
  full queue is refused; Stop during a blocked pass returns before the pass ends, within its context.
- Unit: a stop flush against a publisher that never acks returns within half of Stop's remaining time, with the
  undelivered count reported.
- Integration: the two governance tests above pass with the wait-on-state change.
- e2e: `TestE2E_BootIntoFullGraphStream` stops with exit 0.
- The mini (#407): idle CPU at the default 60 s sweep, at least one completed pass logged, and an idle stop exits 0.
