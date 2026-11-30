# Publishers share one stop-flush cutoff; a cancelled producer stops publishing; Stop reports only its own losses

Approved-by: Coby Leuschke (2026-11-30) sha256:521dfe8964cb
Track: design (changes the stop contract of entitypub and of every source; tag blocker for beta.12).

## Why

The mini's re-measure of main `32050d2` (#481): a stop during a warm reseed, with GRAPH refusing writes, takes 30.3 s
and exits 1. Three faults in one stop path:

1. **#481: the stop-flush bound compounds.** #448 gave each publisher's flush half of the time left on the stop
   context (`internal/entitypub/publisher.go:282-286`). `StopAll` stops components one after another under one 30 s
   context (`cmd/semsource/run.go:219`), so successive flushes end at 30·(1−2⁻ᵏ) s: +15.6, +22.8, +26.4, +28.2.
   Every component stopped after them finds the deadline spent.
2. **#451: a cancelled seed keeps publishing.** The seed and reindex loops never check `ctx.Err()` (ast
   `component.go:556-566`, `:809-832`, `:1019-1042`, `fileset.go:162`; doc `:325-349`; cfgfile `:289-310`), and
   `Send` waits up to 5 s on a full buffer with no context (`publisher.go:324-337`). `seed.Stop` holds until the
   shared deadline is gone, and each source then returns at its `ctx.Err()` check before `publisher.Stop`
   (ast `:1264-1266`, doc `:733-735`, cfgfile `:646-648`, git `:575-577`, and the url, objectstore and three media
   sources alike), so its buffered entities are never counted.
3. **#450: Stop reports lifetime losses.** Stop errors when `Lost() > 0` (`publisher.go:301-303`), a lifetime total,
   so a long-running instance that ever lost one entity can never stop with exit 0.

## What Changes

- **One shared cutoff.** The composition root marks the stop context with a flush cutoff 20 s after the stop begins
  (`entitypub.WithFlushCutoff`), leaving 10 s of the 30 s for everything stopped later. Every publisher's flush ends
  at that same instant, or at once if it has passed. A stop context with no cutoff bounds the flush by its own
  deadline. The half-of-remaining rule is removed.
- **Send takes a context.** `Send(ctx, payload)` waits for buffer space until the send timeout or ctx ends, whichever
  is first. The seed, reindex and container loops check `ctx.Err()` per entity.
- **All nine sources always stop their publisher.** An expired stop context no longer skips `publisher.Stop`; the error from the
  seed join is joined with whatever the publisher reports.
- **Stop reports its own losses.** Stop records `Lost()` when it begins and errors only on entities lost after that.
- supersession's Stop no longer returns before stopping its publisher when a subscription drain fails.

## Capabilities

`entity-publish-integrity`: one MODIFIED requirement (the stop flush), two ADDED (a cancelled producer stops
publishing; Stop reports only its own settlement's losses).

## Decisions you are making by approving

- The flush cutoff is a fixed 20 s into the 30 s stop. Publishers stopped after it get no flush time; their buffered
  entities are counted as lost and the stop exits 1 (still loud, as #448 ruled).
- A `Send` refused because its context ended is **not** counted as a drop: the producer was cancelled, and the
  entity is re-emitted by the next start's seed. A `Send` refused by the send timeout still is.
- Entities lost before a stop began (oversized, earlier drops) stay visible in status and metrics but no longer fail
  that stop.

## Non-goals

Raising the 30 s `StopAll` budget; making the cutoff configurable; stopping publishers in parallel; per-entity
`ctx.Err()` checks in the url, git, objectstore and media loops (they get the context-aware `Send` only).
