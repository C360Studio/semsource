# Design: drop unread GRAPH broadcasts

Drafted by claude (opus, medium) at `b83f5d5`. Line numbers are from that commit.

## Context

- Publishers, all in `processor/source-manifest`: start-time manifest (`component.go:218`) and predicate schema (`:278`)
  through `broadcast`/`retryBroadcast` (`:291`, `:304`); status at start (`:343`), on recovery (`:446`), on seed complete
  (`:453`), on the heartbeat (`:475`), on seed timeout (`:524`) and on source removal (`ingest.go:279`).
- Captured by GRAPH: `cmd/semsource/run.go:1007-1013`. The only consumer is graph-ingest, filtered to
  `graph.ingest.entity`. `graph.ingest.batch` has no publisher in SemSource.
- The served copies do not depend on the publishes: each is stored before it is published (`:203`, `:264`, `:342`,
  `:432`, `:517`), and request/reply and HTTP read the stored copy.
- The spec currently requires the retry (`ingestion-readiness`, "A full ingest transport stream SHALL NOT stop SemSource
  from starting", from #399). That change left "moving or dropping them" for later; this is that change.
- `status_subject` in the add reply (`ingest.go:173`) and the source handle (`http_sources.go:179`) is
  `graph.ingest.status`. It has no responder; `graph.query.status` does (`component.go:357`).
- Readers, by GitHub code search of the organization (default branches only): none. semspec `cmd/semspec/main.go:760` and
  semdragon `config/semdragons.json:140` declare their own GRAPH streams with these subjects. semteams
  `cmd/semteams/tools/addsource/executor.go:225` copies `status_subject` into a tool result.

## Goals / Non-Goals

Goals: GRAPH captures only what graph-ingest consumes; no log line reports lost liveness while the liveness surfaces
answer; every subject a reply names answers. Non-goals: entity backpressure, a push channel for status.

## Decisions

### D1. Remove the broadcasts

- **(a) Remove them (recommended).** The publishes, `broadcast`, `retryBroadcast`, the three `degraded.Condition` fields,
  the output ports, the `manifest`/`status`/`predicates` registrations and their envelope methods go. Forecloses
  nothing: a push channel can be added when someone asks.
- (b) Publish on core NATS outside any stream. No queue cost and no refusal, but still no reader, and a new subject to document.
- (c) Give them a stream of their own. Adds storage and bounds for data nobody reads.

Adopter seam: a developer who does nothing sees no difference. Someone subscribed to the old subjects goes silent; the
consumer guide says to request `graph.query.status` or poll HTTP.

### D2. Narrow the live stream in place

- **(a) Declare `graph.ingest.entity` only and let boot reconcile (recommended).** SemEngine overlays the declared subjects
  on the live stream (`config/stream_drift.go:168-174`), unlike storage or retention, which refuse boot.
  Trial against a real NATS server at `b83f5d5` (throwaway test, not committed): five status messages and one unapplied
  entity on a five-subject stream; boot narrowed it without error; graph-ingest applied and acknowledged the entity; the
  five leftovers stayed, to expire by `MaxAge`; the old declaration widened it again without error.
- (b) Also purge the leftovers at boot. Frees at most one hour of small messages, for a destructive call on the boot path.
- (c) Narrow only after a reseed. Costs operators a reset for nothing.

Adopter seam: nothing to do. `nats stream info GRAPH` shows one subject.

### D3. `status_subject` becomes `graph.query.status`

- **(a) Same field, new value (recommended).** The caller's documented action is to poll (`payload_ingest.go:94-95`), and a
  request there answers. It is a value change in a public reply, recorded as a dated amendment to ADR-0003.
- (b) Drop the field. Breaks SemTeams' relay for no gain.
- (c) Leave it. The reply would then name a subject that nothing publishes to.

Adopter seam: send a NATS request, do not subscribe. External callers keep using HTTP (ADR-0007 §6).

### D4. Keep the periodic refresh

- **(a) Keep the ticker, without its publish (recommended).** It restamps the served `timestamp`, which the workbench shows
  (`WorkbenchShell.svelte:168`). `heartbeat_interval` keeps its name, and its description says what it now does.
- (b) Remove it. The timestamp then moves only when a source reports.
- (c) Stamp at request time. Cleaner, but changes what the timestamp means.

## Risks / Trade-offs

- A reader on an unindexed branch or outside the organization is not visible to the search. It loses messages it could
  only receive by ignoring the guide.
- The e2e test for booting into a full stream now has to prove the boot met a full stream without the broadcast
  refusal line. It asserts the stream's own state just before boot and that an entity publish is refused then.

## Migration Plan

Upgrade in place, no reseed. Roll back by running the previous version, which widens the stream again.

## Open Questions

None. D1 to D4 each have a recommended option above.
