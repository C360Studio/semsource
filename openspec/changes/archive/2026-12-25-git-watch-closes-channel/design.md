# Design

Drafted by the developer run for #572 at `1a2f1abd` (`claude`, `claude-opus-5-5`, `medium`).

## Context

- **The loop.** `Watch` (`handler/git/handler.go:375`) and `WatchSeeded` (`:397`) each make a 4-slot buffered
  channel and start `pollLoop` (`:415`), whose first statement is `defer close(ch)`. The loop returns on
  `ctx.Done()` between ticks (`:441`), when a remote fetch fails because the context ended (`:446`), and
  when a send blocks and the context ends (`:521-535`). Every git command a poll runs (`followRemote`,
  `rootedHeadRef`, `ingestStates`) takes the same context, so a poll in progress stops when it is cancelled.
- **The races.** At `:439-445` cancellation and a tick can both be ready; Go may pick the tick and start one more
  poll with the cancelled context, whose git commands then fail and return. The send at `:521` selects between
  `ch <- ev` and `ctx.Done()` the same way, so one event may still be handed off after cancellation, and events
  already in the buffer stay readable after the close. The Requirement therefore promises closure only: no poll
  order and no "nothing after cancel".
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

- **D1. Requirement wording** (judge ruling on #871, comment 8072846140). "When the context passed to the git
  handler's `Watch` or `WatchSeeded` is cancelled, the poll loop SHALL exit and close its change channel. Events
  buffered before closure MAY still be read." Git-specific; no time bound (proposal decision 2); no poll-order
  guarantee, since the two-second assertion could not detect a breach of one.
- **D2. Test shape.** One test, two subtests: `Watch` on a local repository, and `WatchSeeded` on the seed
  `IngestSeed` returns for the same repository (as `freshness_integration_test.go:71` does). Each calls
  `stopWatch(t, cancel, ch)` right after the watch starts, cancels, and reads until the channel closes or 2 s pass.
  Oracle: the channel's closed state, read directly; no production logic repeated.
- **D3. Mutation evidence.** With `defer close(ch)` withheld (a `go test -overlay` copy, never an edit undone in
  the tree), the closure assertion fails after 2 s and `stopWatch` then ranges forever in cleanup
  (`handler/git/remote_poll_integration_test.go:333-343`), so one invocation cannot reach the second subtest. Run each
  mutated subtest separately (`-run 'TestGitHandler_Watch_ClosesOnContextCancel/<name>'`) with a finite
  `go test -timeout` and `-v`, and require the explicit `watch channel did not close after context cancellation`
  failure from each before cleanup blocks. A process timeout alone does not count as detection. No production change
  or new helper.

## Risks / Trade-offs

- A slow host could exceed the 2 s bound on a poll in progress; the poll interval is 50 ms on a local repository with
  no fetch, so the bound has wide headroom.

## Migration Plan

None: spec and test only.

## Open Questions

None beyond the proposal's three decisions, each with a recommended option.
