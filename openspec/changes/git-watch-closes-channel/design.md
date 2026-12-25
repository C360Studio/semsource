# Design

Drafted by the developer run for #572 at `1a2f1abd` (`claude`, `claude-opus-5-5`, `medium`).

## Context

- **The loop.** `Watch` (`handler/git/handler.go:375`) and `WatchSeeded` (`:397`) each make a 4-slot buffered
  channel and start `pollLoop` (`:415`), whose first statement is `defer close(ch)`. The loop returns on
  `ctx.Done()` between ticks (`:441`), when a remote fetch fails because the context ended (`:446`), and
  when a send blocks and the context ends (`:521-535`). Every git command a poll runs (`followRemote`,
  `rootedHeadRef`, `ingestStates`) takes the same context, so a poll in progress stops when it is cancelled.
- **The race.** The send at `:521` selects between `ch <- ev` and `ctx.Done()`; when both are ready Go picks one at
  random, so one event may still be handed off after cancellation. Events already in the buffer stay readable after
  the close. The Requirement therefore promises closure and no further poll, not that nothing arrives after cancel.
- **The consumer.** `processor/git-source` registers `workerjoin.Channel(joinCtx, changeCh)` on stop
  (`processor/git-source/component.go:376`), which waits for the channel to close; without closure its stop waits
  for the join deadline.
- **The test.** `TestGitHandler_Watch_ClosesOnContextCancel` (`handler/git/handler_integration_test.go:448`) has no
  `// spec:` line and no cleanup drain; `stopWatch` (`handler/git/remote_poll_integration_test.go:333`) is the drain
  the other watch tests use since #570. Removing `defer close(ch)` fails it (#572).

## Goals / Non-Goals

Goals: the closure guarantee is a cited Requirement, and its test covers both entry points. Non-goals: as in the
proposal.

## Decisions

- **D1. Requirement wording.** "Once the context passed to the git handler's `Watch` or `WatchSeeded` is cancelled,
  its poll loop SHALL start no further poll and SHALL close its change channel once any poll in progress has
  stopped. An event handed to the channel before it closed MAY still be read." No time bound (proposal decision 2).
- **D2. Test shape.** One test, two subtests: `Watch` on a local repository, and `WatchSeeded` on the seed
  `IngestSeed` returns for the same repository (as `freshness_integration_test.go:71` does). Each calls
  `stopWatch(t, cancel, ch)` right after the watch starts, cancels, and reads until the channel closes or 2 s pass.
  Oracle: the channel's closed state, read directly; no production logic repeated.
- **D3. Mutation evidence.** `scripts/ateam mutate` (or an overlay removing `defer close(ch)`) must fail both
  subtests; reported as detection or survivor in the PR.

## Risks / Trade-offs

- A slow host could exceed the 2 s bound on a poll in progress; the poll interval is 50 ms on a local repository with
  no fetch, so the bound has wide headroom.

## Migration Plan

None: spec and test only.

## Open Questions

None beyond the proposal's three decisions, each with a recommended option.
