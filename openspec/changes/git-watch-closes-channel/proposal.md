# A git watch closes its channel when its context ends

Approved-by:

Track: design (adds one Requirement to `typed-source-change-events`). No production code changes: the poll loop
already closes its channel (`handler/git/handler.go:416`); this change states the guarantee and cites it.

## Why

#572 (follow-up from #570, option C): `TestGitHandler_Watch_ClosesOnContextCancel`
(`handler/git/handler_integration_test.go:448`) checks that a cancelled git watch closes its change channel, but no
spec requirement says so; only the `SourceHandler.Watch` comment does (`handler/handler.go:73-75`). Review on #570
rejected citing `entity-publish-integrity` / *A cancelled producer stops publishing*, which covers publish loops, not
the watch. `processor/git-source` depends on the closure: its stop joins the watch with `workerjoin.Channel`
(`processor/git-source/component.go:376`), which waits for the channel to close.

## What Changes

- One Requirement and one scenario in `typed-source-change-events`: once the context given to `Watch` or
  `WatchSeeded` is cancelled, the poll loop starts no further poll and closes its change channel once any poll in
  progress has stopped; an event handed to the channel before it closed stays readable.
- `TestGitHandler_Watch_ClosesOnContextCancel` cites it, keeps its 2 s closure assertion, calls
  `stopWatch(t, cancel, ch)` so its cleanup drains to closure, and runs once through `Watch` and once through
  `WatchSeeded` (design D2).
- No ID, graph or config change; no reseed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The Requirement covers the git watch only (recommended).** It names the git handler's `Watch` and
  `WatchSeeded`, the case #570 hit. Alternative: state it for every `SourceHandler.Watch` (doc, ast, cfgfile, url,
  media), which needs a closure test per handler and is a larger change than #572 asks.
- **No deadline in the Requirement (recommended).** It says the channel closes once the poll in progress stops; the
  git commands that poll runs take the cancelled context, so it stops promptly. The test keeps 2 s as a regression
  bound. Alternative: write a fixed bound such as "within two seconds" into the spec, which a slow fetch on a loaded
  host could miss without any defect.
- **Both entry points are tested (recommended).** `Watch` and `WatchSeeded` share `pollLoop`, but the Requirement
  names both, so the test runs both. Alternative: test `Watch` only, as today, and rely on the shared loop.

## Non-goals

- Closure guarantees for other handlers' watches; any change to `pollLoop` or `processor/git-source`.
- Whether events buffered at cancellation are delivered or discarded by the processor (its own stop path decides).
