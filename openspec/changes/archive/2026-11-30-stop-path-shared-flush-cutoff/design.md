## Context

semengine's `StopAll` passes one context to every component's `Stop`, in reverse start order, and calls each `Stop`
even after that context has ended (`service/component_manager_lifecycle.go:177-200` at the pinned `b4def72`). The
context reaches `Stop` unchanged, so values on it survive. The composition root creates it with a 30 s timeout
(`cmd/semsource/run.go:219`). Ten components own an `entitypub.Publisher`: the nine sources and supersession.

## D1 One flush cutoff for every publisher (#481)

`entitypub.WithFlushCutoff(ctx, t) context.Context` stores an absolute time on the context; `run.go` sets it to
`now + 20s` on the stop context (`stopFlushCutoff = 20 * time.Second`, next to the 30 s budget). In `Publisher.Stop`:

- cutoff present: `time.AfterFunc(time.Until(cutoff), p.cancel)`, which fires at once when the cutoff has passed;
- no cutoff but a deadline: the same at the deadline;
- neither: unbounded, as today.

Because every publisher reads the same instant, the bound cannot compound: the last flush ends at +20 s however many
publishers stop. Cancelling `p.cancel` keeps #448's D6 semantics (the batch in flight and the flush both end; what they
hold counts as failed).

Rejected: deadline minus a fixed reserve with no context value. A test or caller with a deadline shorter than the
reserve would get no flush at all, and the composition root is the only place that knows the budget's shape.
Rejected: a fraction of the original budget. `Stop` sees only the absolute deadline, not when the stop began.

## D2 A cancelled producer stops publishing (#451)

`Send(ctx context.Context, payload *graph.EntityPayload) error`. With the Block policy it calls
`WriteWithContext(sendCtx, owned)` where `sendCtx` is `ctx` bounded by `sendTimeout` (semengine
`pkg/buffer/circular.go:381`). If the write fails and `ctx.Err() != nil`, the admission is undone, nothing is counted
as dropped, and `ctx.Err()` is returned wrapped. A timeout with ctx still live is a drop, as today. Callers already
have a context in hand (ast `publishEntity(_ context.Context, …)` at `component.go:1074`). The ast, doc and cfgfile
seed, reindex and container loops return `ctx.Err()` at the top of each entity iteration.

## D3 Sources always stop their publisher (#451)

In all nine sources, `Stop` keeps the order (seed join, cancel, watchers, worker join, publisher) but no step's error
returns early: each is collected with `errors.Join`, and `publisher.Stop(ctx)` always runs. An expired context makes
the publisher's bound fire at once, so this costs no time, and any buffered entity is counted as failed. A seed still
running after its join timed out can at worst `Send` into a closed buffer, which is a counted drop. `running` is set
false only when the joined error is nil, as now.

supersession's `Stop` likewise joins the subscription-drain error and continues to the worker join, gate and
publisher stop (`processor/supersession/component.go:372-388`).

## D4 Stop reports only its own losses (#450)

`Stop` reads `base := p.Lost()` before sealing the buffer and errors only when `p.Lost() - base > 0`, naming that
difference. `Lost()`, `Dropped()` and `Failed()` stay lifetime totals for status and metrics.

## Tests

- Several publishers stopped in sequence under one context with a cutoff, each against a transport that refuses
  every publish: the last `Stop` returns by the cutoff plus a small margin (replaces `TestStopFlushLeavesHalfTheDeadline`).
- A publisher that lost an entity before Stop, then stops cleanly: no error.
- `Send` blocked on a full buffer returns when its context is cancelled; nothing counted as dropped.
- An ast source cancelled mid-seed against a refusing transport: `Stop` returns before the cutoff and still stops its
  publisher, and the undelivered count is reported (the #451 done-when).
- Every wait synchronizes on channels; no sleeps. `-race`.
