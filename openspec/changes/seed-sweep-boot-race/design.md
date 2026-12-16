# Design: passes wait for the graph; refused seed sweeps are sent again

## Context

Read at `d5d5fea`.

- cfgfile waits for its publishes to settle, then sends one request per root and only logs a refusal
  (`processor/cfgfile-source/component.go:490-499`, `:587-597`). Image, video and audio do the same through
  `Roots.Sweep`, which ignores `Run`'s result (`internal/rootlifecycle/roots.go:102-107`, `:140`).
- The service starts its worker in `Start` (`processor/supersession/component.go:218`). A failed ordinary pass is
  logged and dropped (`processor/supersession/links_deadlines.go`, `runQueuedPass`). Every pass starts with a listing
  (`processor/supersession/lifecycle.go`, `lifecycleAttempt` and `linksOnlyAttempt`).
- Measured order on one restart, from the failing test's log, in ms after 17:55:28: sources start 355; seeds complete
  356; the service listens 363; the image pass fails 368 (`enumerate entities: ... graph.ingest.query.prefix: nats: no
  responders available`); graph-ingest registers its query handlers 390.
- graph-ingest runs in the same process, so once it answers, "no responders" does not recur until the next start.
- Other senders: AST repeats every 30 minutes; docs probes the graph before each sweep (`processor/doc-source/roots.go`,
  `graphLists`) and repeats every 2 hours; a watch delete sends once.

## Goals / Non-Goals

Goals: the seed sweep of every config and media root runs against a graph that answers, also when its request is first
refused. Non-goals: in the proposal.

## Decisions

### D1 Where the boot race is closed

- **A (recommended): the service's worker waits once per start.** Before it takes the first request, it asks for one
  entity each second until the graph answers; a `response_too_large` reply counts as an answer. Requests are accepted
  and merged meanwhile, in order. After a minute without an answer it enters the existing failing condition, which the
  next successful pass clears. It keeps waiting until Stop, since no pass could succeed. About 25 lines in one place,
  covering every sender. Tried as a throwaway patch: the failing test passes in 14 s.
  Cost: a request accepted while waiting runs later, by as long as the graph takes.
- **B: each source probes before sending, as docs does.** Four components gain a graph client and a retry loop, and
  every future sender has to remember it.
- **C: the service repeats a failed pass.** Covers more failures, but needs rules for which errors repeat, for how long
  and in what order against later requests, and it overturns the scenario "Ordinary lifecycle requests are unchanged".
- **D: a recurring sweep per root, as docs.** Covers everything within its interval, but that interval is how long the
  reproduced case would stay wrong, and every root adds a 3-minute pass to the queue (#733).

### D2 A refused seed sweep

- **A (recommended): send again every 30 seconds until accepted or stopped.** One helper in `internal/rootlifecycle`,
  used by `Roots.Sweep` and by cfgfile's own loop. Roots go one after another: one service refuses them all alike. The
  existing failing condition still warns once. Watch triggers are unchanged (#461).
- **B: leave refusals logged.** Saves about 15 lines and leaves the 6 ms gap above open, and the issue asks for it.

**Adopter seam.** Nothing to configure. A new source gets D1 by sending a request, and D2 by using `Roots.Sweep`. Someone
who does nothing sees files deleted while semsource was down become marked on the first boot of the release.

## Risks / Trade-offs

- A pass that fails after the graph has answered is still not repeated for these sources.
- The wait shows the graph answers listings, not that the seed is applied. A restarted store already holds the entities
  the sweep must judge, so this does not matter for the cases here.
- The new end-to-end test is not in CI's named list, like the docs one; adding it edits a gate file. The unit tests
  below run in CI.

## Migration Plan

No storage change, reseed or setting. Rolling back leaves the markers as they are.

## Open Questions

None.
