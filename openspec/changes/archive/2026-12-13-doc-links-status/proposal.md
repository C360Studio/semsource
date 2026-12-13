# Status reports whether doc-to-code links have landed

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:f8a3c4ef0830

Track: design (adds a Requirement to `ingestion-readiness`, adds a field to the status contract that consumers read,
and adds a request/reply subject to the supersession component).

## Why

#673, found in the #663 regrade on beta.17 (`scripts/scorecard/results/SUMMARY-beta17-regrade.md`, "At `ready`, the
doc links are not there yet"). Only the lifecycle pass writes doc-to-code links. For a source indexed once, it does
so in a links-only pass that, on a fresh store, succeeds only after `phase: ready`, `index.ready` and
`embedding.ready` all hold: it waits out the graph index's lag in 30-second retries. No status field says so. On the
relationship corpus, R07 scores wrong at the harness gate and right about two minutes after the last question, and
the settled score comes from a wait on a log line (`doc links reconciled` with `error: null`) that is not part of the
instrument.

Who hits it: any agent that asks `doc_context` or `code_context` about a doc right after ready, on a store with a
source indexed once (`watch: false`, no `index_interval`): `add_source` snapshots, and the scorecard's relationship
and Tier 0 configs.

## What Changes

- `/source-manifest/status`, and so the MCP `source_status` tool that serves it, gain a `doc_links` object with a
  `state`: `pending`, `retrying`, `reconciled`, `gave_up`, or `none_requested`, plus a `reason` while not
  reconciled. When the staleness service does not answer, it says `available: false` with a reason; the key is never
  left out.
- A source indexed once reports in its own status that it still owes its links request, so the object reads
  `pending`, not `none_requested`, in the window before the request reaches the staleness service.
- `scripts/scorecard/run.sh` waits for `doc_links.state` to be `reconciled` or `none_requested` beside the existing
  gate, and fails on `gave_up`. The log-based `linked` wait leaves the regrade recipe.
- The readiness notes consumers read (README, MCP quickstart, the status note) name the new field.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The staleness service answers a status question (recommended).** Status asks it over the same message bus the
  sources already use to request the pass, on each status read. Nothing is written to SemEngine's status bucket.
- **Sources indexed once report the request they still owe (recommended).** Without it, status could say "nothing
  requested" for the minutes between ready and the request, which is the gap this fixes.
- **A give-up stays visible (ruled by the judge on this PR).** When one source gives up on its links, status keeps
  saying so even after another source's links land, because that source's passage may never have been seen. When the
  service itself stops retrying, status says so until a new request arrives, and that request alone never counts as
  done.
- **Watched sources are not tracked (recommended).** Their doc links come from their ordinary passes, which later
  sweeps repeat; a deployment of only watched sources reads `none_requested`, and failing passes still degrade health
  as today.
- **`phase` keeps its meaning (recommended).** The new field sits beside `index` and `embedding`; ready waits no longer.
- **No revision number in the field (recommended).** `reconciled` means every links request the sources sent, each
  only after its own facts were visible, has been covered by a successful pass.

## Non-goals

- Making links land sooner, or changing the links-only retry bounds.
- Ordinary (watched or swept) passes' link outcome; a links count; GraphQL or WebSocket changes.

## Consumers

SemTeams and SemDragon agents through `source_status` (MCP) and `/source-manifest/status`; the scorecard harness.
