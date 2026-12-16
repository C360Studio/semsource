# Design: passes wait for the graph; refused or failed seed sweeps are tried again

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
- The attempt loop runs a pass again only when every failure is a revision mismatch or an index behind, at most
  `lifecycleAttempts` (3) times, holding the run gate (`lifecycle.go:154-189`, `:202-210`). A listing error returns at once.
- The errors arrive classified. graph-query answers a failed inner request as transient
  (semengine `processor/graph-query/query.go:200`), which is what the reproduction hit; a timeout matches
  `errs.IsTransient`; a marker write returns a `MutationError` with a class. Truncation is a plain error.
- The service cannot tell a seed sweep from another: AST, docs, config and media all send `root_path` with reason
  `path_missing`.
- graph-ingest runs in the same process, so once it answers, "no responders" does not recur until the next start.
- Other senders: AST repeats every 30 minutes; docs probes the graph before each sweep (`processor/doc-source/roots.go`,
  `graphLists`) and repeats every 2 hours; a watch delete sends once.

## Goals / Non-Goals

Goals: the seed sweep of every config and media root runs against a graph that answers, also when its request is first
refused, and survives a transient failure. Non-goals: in the proposal.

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
- **C: the service replays any failed pass.** Needs rules for how long and in what order against later requests, and it
  overturns the scenario "Ordinary lifecycle requests are unchanged".
- **D: a recurring sweep per root, as docs.** Covers everything within its interval, but that interval is how long the
  reproduced case would stay wrong, and every root adds a 3-minute pass to the queue (#733).

### D2 A refused seed sweep

- **A (recommended): send again every 30 seconds until accepted or stopped.** One helper in `internal/rootlifecycle`,
  used by `Roots.Sweep` and by cfgfile's own loop. Roots go one after another: one service refuses them all alike. The
  existing failing condition still warns once. Watch triggers are unchanged (#461).
- **B: leave refusals logged.** Saves about 15 lines and leaves the 6 ms gap above open, and the issue asks for it.

### D3 A seed sweep that fails transiently (ruled by the judge)

If the first config or media seed sweep fails transiently while listing or applying markers, retry from fresh state
within the existing three-attempt budget. Stop on success or cancellation. Keep the existing failure report on
exhaustion. Do not retry permanent errors such as max_entities truncation.

- **A (recommended): the sender marks the request.** The lifecycle request gains one optional field, set only by the two
  seed sweep senders of D2. For such a request the existing loop also runs again when every listing or marker failure
  is a revision mismatch or transient. Every failure in a joined error is checked, not only the first. Attempts are the
  existing 2 seconds apart (`indexRetryWait`). The queue, the cap and links-only requests are unchanged, and a
  failure of the doc linker, which runs after the markers, keeps today's rule. About 30 lines.
- **B: treat every filesystem sweep this way.** No field, but the recurring AST and docs sweeps, which repeat anyway,
  could each spend two more 3-minute passes on a failure (#733), and the ruling names config and media only.

A marker write whose outcome is unknown is safe to run again: the next attempt lists and decides afresh, and sets the
marker to a wanted value rather than adding one.

**Adopter seam.** Nothing to configure. A new source gets D1 by sending a request, and D2 and D3 by using `Roots.Sweep`. Someone
who does nothing sees files deleted while semsource was down become marked on the first boot of the release.

## Risks / Trade-offs

- A fault that outlasts three attempts still leaves the marker wrong until another event or restart, with a WARN.
- A seed sweep that keeps failing holds the queue for up to three passes: about 9 minutes on the mini, instead of 3.
- The wait shows the graph answers listings, not that the seed is applied. A restarted store already holds the entities
  the sweep must judge, so this does not matter for the cases here.
- The new end-to-end test is not in CI's named list, like the docs one; adding it edits a gate file. The unit tests
  below run in CI.

## Migration Plan

No storage change, reseed or setting. Rolling back leaves the markers as they are.

## Open Questions

None.
