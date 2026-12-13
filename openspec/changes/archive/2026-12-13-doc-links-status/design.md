# Design: status reports whether doc-to-code links have landed

## Context

- The links-only work is one authority-wide record in the staleness (supersession) service: `linksOwed`
  (`processor/supersession/links_deadlines.go:17-34`). `admit` records a request owed (`:55`), `take` starts a pass
  (`:77`), `covered` settles a success (`:91`), `failed` schedules a retry (`:105`), and `tick` stops retrying at
  the bound and forgets the record (`:128`, `clearLocked` `:168`). `Start` resets it (`:173`). Nothing reads it from
  outside; the only outward signal is degraded health (`processor/supersession/component.go:491-496`) and log lines
  (`doclinks.go:354`, `links_deadlines.go:216-232`, `:248-258`).
- A source indexed once records its link facts while seeding, then `linkvis.Waiter.Run` lists until they are visible
  and sends one links-only request (`internal/linkvis/linkvis.go:174-229`); a failed settlement returns without
  sending (`:234-239`), and a wait past `Bound` sends nothing. Callers: `processor/ast-source/component.go:1353`,
  `processor/doc-source/component.go:511`. Watched sources send none.
- Sources report status as `sourcestatus.Report` (`internal/sourcestatus/report.go:21`), republished every 30 s
  (`processor/ast-source/component.go:470`); source-manifest aggregates them (`processor/source-manifest/component.go:390`).
- `/source-manifest/status` adds `index` and `embedding` on each read (`processor/source-manifest/component.go:830-862`),
  and the MCP `source_status` tool serves that endpoint (`workbench_capabilities.go:171`); the parity requirement is
  `openspec/specs/ingestion-readiness/spec.md:57`.
- Supersession already serves request/reply subjects (`processor/supersession/component.go:250-275`), listed for the
  subject-ownership guard by `RequestSubjects` (`:513`).
- `scripts/scorecard/run.sh:43-57` gates on `phase`, `index.ready` and `embedding`; the regrade recipe's `linked`
  greps container logs (`scripts/scorecard/results/SUMMARY-beta17-regrade.md:176-186`).

## Goals / Non-Goals

Goals: a consumer can tell from status alone whether doc links for the sources indexed once have landed, are
retrying, or were given up; the scorecard waits on it. Non-goals: in the proposal.

## Decisions

### D1 Status asks the staleness service on each read (recommended)

- **A (recommended).** Supersession serves `graph.lifecycle.links.status` (request/reply, empty request) and answers
  from `linksOwed` under its lock. source-manifest asks it in `handleStatus` with the readiness timeout, as it reads
  `index`. Cost: one subject and one small handler; one round trip per status read. Forecloses nothing.
- **B.** Supersession writes the state to a `GRAPH_STATUS` key. That bucket is SemEngine's; rejected by the product
  boundary.
- **C.** Hand source-manifest a pointer to the record at the composition root. Couples two components into one
  process; rejected.

Adopter seam: consumers see only the new `doc_links` object; nothing to configure. If supersession is down or not
composed, the object is `available: false` with a reason, the same contract `index` has.

### D2 Sources indexed once report the request they still owe (recommended)

- **A (recommended).** `sourcestatus.Report` gains `doc_links,omitempty`: a frozen AST or doc source reports
  `awaiting` from its first report until its request is accepted, then `requested`; `gave_up` when its visibility
  wait passes its bound or settlement fails. Watched sources leave it empty. The source publishes a report at each
  change, not only on the 30 s tick, so the gap is not widened.
- **B.** Supersession alone. Before the request arrives it holds nothing and would read `none_requested` at ready;
  the regrade's request came 70 s before ready, but nothing orders the two. Rejected: it is the gap #673 names.

### D3 The fold (ruled: judge on PR #693, 2026-12-13)

Supersession reports one of `pending`, `retrying`, or its idle outcome, under the existing `linksOwed` lock:

- work owed (`owedSince` set): `retrying` when a failed pass waits for its retry (`retryAt` set), else `pending`;
- nothing owed: the one retained idle outcome. It is `none_requested` on Start, `gave_up` when `tick` reports the
  stop, and `reconciled` when `covered` leaves nothing owed. A new admission makes work owed again, so it takes
  precedence over the prior outcome; it reopens work and does not itself establish reconciliation.

No last error, no separate flags: the reason is fixed per state (for `retrying`, "links pass failed, waiting for
retry"); the log already records the error.

source-manifest folds that with the sources' reports, first match wins:

1. supersession did not answer → `available: false`, `reason`.
2. any source reports `gave_up` (settlement failed, or its visibility/send wait ran out) → `gave_up`. It holds while
   that source reports it, even when another source's request is accepted and its pass succeeds: that pass cannot
   cover a passage that was never visible.
3. supersession reports `gave_up` → `gave_up`, until the next accepted request.
4. any source reports `awaiting` → `pending`.
5. otherwise supersession's state: `pending`, `retrying`, `reconciled`, or `none_requested`.

### D4 Watched sources are not tracked (recommended)

- **A (recommended).** The field covers the links-only work only. Watched sources' ordinary passes link and their
  sweeps repeat; a failure there already degrades health. The status note says that `none_requested` says nothing about ordinary
  passes.
- **B.** Also fold the ordinary passes' link outcome. A watched deployment has no "done" moment (every edit owes a
  pass), so `reconciled` would flicker; more state for no measured consumer.

### D5 No revision in the field (recommended)

DoD bullet 1 says "for the current index revision". The links-only pass already fences on the index revision it
read; `reconciled` means a pass covered every request sent after each source's facts were visible. A revision
number would invite comparing it with `index.indexed_revision`, which keeps rising after links land. Alternative:
add `covered_revision`; cheap, but no consumer reads it.

## Risks / Trade-offs

- A status read waits up to the readiness timeout when supersession is slow; the same bound `index` has.
- A source report is up to one publish late, so `pending` can outlast `reconciled` briefly; the error is on the
  safe side.
- A restart resets the record; frozen sources reseed and request again, so the state goes back through `pending`.

## Migration Plan

Additive: a new top-level key and a new optional source-report field. Consumers that ignore it are unaffected.
The strict report decoder (`internal/sourcestatus/report.go:5`) means producer and aggregator ship together, which
one binary does.

## Open Questions

None beyond the recommended options above.
