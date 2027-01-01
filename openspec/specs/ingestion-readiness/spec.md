# ingestion-readiness Specification

## Purpose
The aggregate ingestion phase, per-source phases, readiness sub-signals, and
entity counts tell the truth on every surface (NATS, HTTP, MCP): `ready` means
every configured source finished its initial seed; index/embedding readiness is
present on HTTP and MCP alike (one shared composer) with explicit
{available:false, reason} on failure; counts are distinct-entity cardinality,
invariant under periodic republication (audit 2026-07-19).
## Requirements
### Requirement: Ready means seeded

The aggregate ingestion `phase` SHALL be `ready` only when every configured source has completed
its initial seed AND no source lost an entity it offered during that seed; while any source is
still seeding the phase SHALL be observably `seeding`; any errored source — and any source whose
seed lost entities it had offered — SHALL yield `degraded`.

The documented consumer gate (poll until `ready`) therefore guarantees that no source silently
dropped part of the corpus it ingested. It does not guarantee that every entity has finished
landing at the instant `ready` is first observed: publishing is asynchronous and continues after a
source finishes walking its inputs. The guarantee is against silent loss, which is permanent, not
against in-flight delivery, which resolves on its own.

Completing a seed is necessary but not sufficient for `ready`. A `degraded` phase arising from
delivery loss SHALL be sticky: it SHALL NOT return to `ready` on the strength of continued activity
alone, but only once a subsequent pass completes with no loss.

#### Scenario: Mid-seed window is observable

- **WHEN** at least one configured source has reported but not yet completed its initial seed
- **THEN** `phase` is `seeding` on every status surface

#### Scenario: Ready after the last source completes

- **GIVEN** no configured source has lost an offered entity
- **WHEN** the final configured source reports initial-seed completion
- **THEN** `phase` transitions to `ready`, without waiting for entities still in flight

#### Scenario: Errored source degrades the aggregate

- **WHEN** any source reports phase `errored`
- **THEN** the aggregate phase is `degraded`, not `ready`

#### Scenario: A seed that completed with loss does not report ready

- **GIVEN** a source whose initial seed completed after entities it offered failed to be delivered
- **WHEN** the status surface is polled
- **THEN** the aggregate phase is `degraded`, not `ready`, and that source reports a non-zero loss
  figure

#### Scenario: Loss-degraded phase is sticky

- **GIVEN** the aggregate is `degraded` because a seed completed with loss
- **WHEN** sources continue watching and report no further errors
- **THEN** the phase remains `degraded` until a subsequent pass completes with no loss

### Requirement: Readiness sub-signals are present and honest on every surface

The structural-index and embedding readiness objects SHALL be present on the MCP `source_status`
tool AND the HTTP `/source-manifest/status` endpoint, composed by one shared assembly. When a
readiness sub-query fails, the corresponding object SHALL state `available: false` with a reason —
the key SHALL NOT be silently omitted.

#### Scenario: HTTP parity with the MCP tool

- **WHEN** a consumer fetches HTTP `/source-manifest/status`
- **THEN** the response carries the same `index` and `embedding` readiness objects (shape and
  values) as the MCP `source_status` tool at that instant

#### Scenario: Responder failure is explicit

- **WHEN** the index or embedding status responder is unavailable
- **THEN** the corresponding object reports `available: false` and a reason, and the remainder of
  the status payload is returned normally

#### Scenario: Legacy status fields are not re-emitted

- **GIVEN** a graph index or embedding status reply that still carries the legacy `phase`,
  `revision`, or `last_synced` fields
- **WHEN** SemSource assembles the readiness object on any status surface
- **THEN** the object carries only `available`, `ready`, `state`, `indexed_revision`,
  `target_revision`, `lag`, and `reason`
- **AND** read-your-write freshness is compared against the numeric `indexed_revision` alone

### Requirement: Entity counts are distinct-entity truth

`entity_count`, `type_counts`, and `total_entities` SHALL report the cardinality of distinct
confirmed entities per source, invariant under republication of unchanged entities (periodic
reindex, restarts). Throughput counters, if exposed, SHALL be separately named.

#### Scenario: Periodic reindex does not inflate counts

- **WHEN** the periodic reindex republishes unchanged folder/repo/file entities
- **THEN** `entity_count` and `total_entities` are unchanged

### Requirement: Starting a source SHALL NOT prevent the service surfaces from becoming reachable

Bringing a source up SHALL NOT block the service's HTTP status surface or its
metrics endpoint from binding. A source's start SHALL complete promptly, doing
only fast deterministic setup, and SHALL perform its initial seed — and any work
sequenced after it, such as watcher startup — without holding the runtime's
startup path.

This is the availability precondition for every other guarantee in this
capability: a readiness signal that cannot be reached reports nothing, and a
consumer polling it cannot distinguish "still seeding" from "process is gone".

#### Scenario: Status is reachable while a long seed is still running

- **GIVEN** a source seeding a corpus large enough to take many minutes
- **WHEN** the status surface is polled shortly after process start
- **THEN** it answers, reporting the source in its seeding phase — rather than
  refusing the connection

#### Scenario: Metrics are reachable while a long seed is still running

- **WHEN** the metrics endpoint is scraped during a long initial seed
- **THEN** it answers and serves the publish counters for that source

#### Scenario: Unreachable source paths do not black out the surfaces

- **GIVEN** a source whose configured paths do not exist yet, so it is retrying
- **THEN** the status and metrics surfaces are still reachable throughout the
  retry window, and the source reports the condition rather than the process
  appearing dead

#### Scenario: Readiness gating is unchanged

- **WHEN** a consumer gates on the aggregate phase being `ready`
- **THEN** the gate behaves exactly as before — `ready` still means every
  configured source finished its initial seed, and a source that has started but
  not finished seeding does NOT report ready

### Requirement: A failed initial seed is reported, not swallowed

Because the initial seed no longer completes within the source's start, a seed
failure SHALL be surfaced through the source's own error reporting — its error
count and last-error detail, and a log at `Warn` or above — rather than being
silently lost when the start path returns successfully.

Failures that are immediate and deterministic — invalid configuration, or an
inability to construct the publisher — SHALL continue to fail the start itself,
so genuine misconfiguration still fails fast rather than becoming a runtime
surprise.

#### Scenario: Seed failure is visible on the status surface

- **GIVEN** a source whose initial seed fails after start has returned
- **WHEN** the status surface is polled
- **THEN** the source's error count is greater than zero, `last_error` describes
  the failure, and the source does not report itself as ready

#### Scenario: Invalid configuration still fails the start

- **GIVEN** a source configured with values that fail validation
- **THEN** the failure occurs during start, not asynchronously

### Requirement: Shutdown during a seed is safe

Stopping a source while its initial seed is still running SHALL cancel that seed
and wait for it to finish before tearing down the delivery path, so that no seed
work publishes into a stopped publisher and shutdown does not race the seed.

#### Scenario: Stop during an in-flight seed

- **GIVEN** a source whose initial seed is in progress
- **WHEN** the component is stopped
- **THEN** the stop returns only after the seed has stopped, and no entity is
  published after the publisher has been shut down

### Requirement: A seeding source reports progress, not just its endpoints

A source performing its initial seed SHALL report progress on an interval for the
duration of that seed, so that a stalled seed is distinguishable from a slow one.
Reporting SHALL NOT be limited to the transitions into and out of seeding.

Each progress report SHALL carry the source's cumulative confirmed-delivery count
so far, so a consumer or operator can observe whether it is advancing. "Confirmed
delivery" carries the meaning fixed by *Source status reflects delivery truth*:
acceptance for publication is not confirmation. Progress reporting SHALL be
interval-based and independent of entity volume, so a large corpus does not turn
observability into its own load.

Progress reporting is not itself a gate. It is visible *before* readiness and does not alter it;
readiness semantics are defined solely by *Ready means seeded*.

#### Scenario: A long seed shows movement

- **GIVEN** a source seeding a corpus large enough to take many minutes
- **WHEN** the status surface is polled repeatedly during the seed
- **THEN** the source's phase remains the seeding phase and its reported count
  increases between polls

#### Scenario: A stalled seed is distinguishable from a slow one

- **GIVEN** a source that is seeding but making no forward progress
- **WHEN** the status surface is polled repeatedly
- **THEN** the reported count does not advance between polls, while a slow-but-
  progressing source's count does

#### Scenario: Readiness gating is unchanged

- **WHEN** a consumer gates on the aggregate phase being `ready`
- **THEN** progress reporting during seeding does not cause the gate to report ready early, and
  does not alter the gate's conditions, which are governed entirely by *Ready means seeded*

### Requirement: Pre-publish seed work is visibly alive

A source whose seed performs substantial work before publishing — parsing a
watch path, resolving references, offloading verbatim bodies — SHALL advance at
least one externally visible progress counter during that work, so a plateau in
the delivery count is distinguishable from a hang. The counters SHALL be
visible on the same status surface as the delivery count and mirrored on the
metrics endpoint, per source instance.

This closes the residual gap recorded as `async-source-seed` task 5.7: the
delivery count alone proved a seed was not failing (no retries, no drops, no
errors) but could not separate "parsing, not yet publishing" from "hung".

#### Scenario: A parse or offload window reads as work, not a hang

- **GIVEN** a seed in a window where files are being parsed or bodies offloaded
  but no entities are being published
- **WHEN** the status surface is polled repeatedly
- **THEN** a pre-publish counter (files parsed, bodies offloaded) increases
  between polls while the delivery count stays flat

#### Scenario: A genuinely wedged seed shows no movement anywhere

- **GIVEN** a seed making no forward progress of any kind
- **WHEN** the status surface is polled repeatedly
- **THEN** neither the delivery count nor any pre-publish counter advances
  between polls

### Requirement: Publisher distress is visible per source

A source whose entity publisher is in sustained backpressure — retrying
against a refusing or saturated transport without yet dropping or failing —
SHALL report that condition as a per-source boolean on every status surface
(HTTP status, MCP `source_status`). A publisher in this state reports no
drops, no failures, and no errors while being functionally stalled; the flag
is what separates "slow" from "stalled" without reading logs.

#### Scenario: A retrying-but-stalled publisher is visible

- **GIVEN** a source whose publisher is in sustained backpressure
- **WHEN** the status surface is polled
- **THEN** that source's entry reports `backpressure: true` while its error
  count remains unchanged

#### Scenario: Recovery clears the flag

- **WHEN** the transport recovers and the publisher drains
- **THEN** subsequent status reports show `backpressure: false` (or omit the
  field) without operator intervention

### Requirement: The internal status report is a single shared contract

Every source component SHALL construct the one shared status-report type when
reporting to the aggregator, and the aggregator SHALL decode reports into
that same type strictly: a report carrying fields unknown to the shared type
is a defect and SHALL be rejected loudly (error log), never leniently decoded
with fields silently dropped. Re-declaring the report's wire shape (inline
structs, mirrored types) SHALL NOT appear in source components.

#### Scenario: A producer-side field addition reaches the surfaces

- **WHEN** a field is added to the shared report type and populated by a
  producer
- **THEN** the aggregator decodes it without consumer-side re-declaration,
  and dropping it silently is impossible by construction

#### Scenario: A bypassing producer is loud, not lossy

- **GIVEN** a report published with fields the shared type does not declare
- **WHEN** the aggregator decodes it
- **THEN** the report is rejected with an error log naming the decode
  failure, rather than accepted with the unknown fields discarded

### Requirement: Offering, delivery, and loss are separately named on every status surface

Per-source status SHALL carry the number of entities offered for publication, the number confirmed
delivered, and the number lost as three separately named figures, on every status surface that
carries per-source counts.

The offered figure SHALL count every entity the source handed to its publisher, including those the
publisher refused rather than buffered. A refused entity is counted as lost, so excluding it from
the offered figure would place it on one side of the arithmetic only.

No status surface SHALL publish a single figure that conflates offering with delivery. Such a figure
cannot answer the only question a consumer asks of it — whether the corpus actually arrived — and
reads as throughput while overstating delivery.

Each figure SHALL be independently meaningful: the delivered figure SHALL never exceed the number
of entities confirmed onto the graph stream, and the loss figure SHALL count every entity that was
offered and did not arrive.

No arithmetic relationship between the figures is required to hold at any instant. Status is a
sample of a live asynchronous system, and entities legitimately sit between offered and delivered
while publishing continues. Requiring the figures to reconcile exactly would demand a moving system
hold still, and would make a routine in-flight window indistinguishable from loss.

#### Scenario: A lossy seed reports all three figures

- **GIVEN** a seed in which some offered entities were never delivered
- **WHEN** the status surface is polled after that seed completes
- **THEN** the source reports a non-zero loss figure and a delivered figure equal to the number
  confirmed onto the stream

#### Scenario: A clean seed reports zero loss

- **GIVEN** a seed in which every offered entity was delivered
- **WHEN** the status surface is polled after that seed completes
- **THEN** the loss figure is zero

#### Scenario: No conflated figure is published

- **WHEN** any status surface carrying per-source counts is polled
- **THEN** no field in the response reports offering and delivery as a single number

### Requirement: A full ingest transport stream SHALL NOT stop SemSource from starting

SemSource SHALL start and serve its status, source and predicate surfaces whatever the state of the ingest transport
stream, so graph-ingest can drain it. SemSource SHALL NOT publish its status, source manifest or predicate schema to that
stream: they are answered on request, over NATS and HTTP. A refusing stream SHALL NOT produce a log line or status
saying those surfaces are failing or stale while they answer.

#### Scenario: Boot into a full stream stays up and drains

- **GIVEN** the ingest transport stream holds unconsumed entity messages up to its byte bound
- **WHEN** SemSource starts
- **THEN** the process keeps running and the status surface answers
- **AND** graph-ingest drains the stream
- **AND** no log line says that status, liveness, the source manifest or the predicate schema is failing

#### Scenario: Status, sources and predicates are answered, not broadcast

- **GIVEN** SemSource has started and every configured source has completed its initial seed with no loss
- **WHEN** a consumer requests the status, the configured sources and the predicate schema
- **THEN** each request is answered with the current facts and the status phase is `ready`
- **AND** nothing has been published on `graph.ingest.status`, `graph.ingest.manifest` or `graph.ingest.predicates`

#### Scenario: The served status stays current on a quiet system

- **GIVEN** every source has seeded and none is reporting
- **WHEN** the status refresh interval passes
- **THEN** the served status carries a later timestamp

### Requirement: A git source reports the commit and fetch its graph rests on

Every status surface SHALL report, for each git source, `head_commit`: the full SHA used to build the git states it last handed to publication. A git source that fetches SHALL report `last_fetch_at`, set by its seed's clone or pull and by each poll whose fetch and tip check succeed; a source that never fetches omits it. A failed poll SHALL set `last_error` with code `WATCH_FAILED` until a fully successful poll, and MUST NOT change the source's phase or the aggregate phase.

#### Scenario: A pushed commit advances both fields

- **GIVEN** a watched git source whose only configured location is the URL of another repository
- **WHEN** a commit is added to that repository and a poll hands off its change event
- **THEN** the source's `head_commit` is that commit's full SHA
- **AND** its `last_fetch_at` is not earlier than the time the commit was added

#### Scenario: An unchanged poll advances only the fetch time

- **GIVEN** a seeded URL-only git source whose remote has not changed
- **WHEN** a poll fetches successfully
- **THEN** `last_fetch_at` has advanced and `head_commit` is the seed's commit

#### Scenario: A failed fetch keeps both fields

- **GIVEN** a seeded URL-only git source
- **WHEN** a poll fails to fetch, to fast-forward, or finds the checkout is not the remote tip because the remote rewound
- **THEN** `head_commit` and `last_fetch_at` keep their prior values
- **AND** `last_error` has code `WATCH_FAILED`, a message naming the cause, and the failure's timestamp
- **AND** the source's phase and the aggregate phase are unchanged

#### Scenario: A failed rebuild after a successful fetch keeps the commit

- **GIVEN** a seeded URL-only git source whose remote gained a commit
- **WHEN** a poll fetches it and then fails to read HEAD or to build the new states
- **THEN** `last_fetch_at` has advanced, `head_commit` keeps its prior value, and `last_error` has code `WATCH_FAILED`

#### Scenario: A checkout that moves during a rebuild hands off one revision

- **GIVEN** a watched git source whose poll found commit B
- **WHEN** the checkout moves to a later commit C before the rebuild of B completes
- **THEN** the change event carries B's commit and branch states and not C's
- **AND** `head_commit` is B until a later poll hands off C

#### Scenario: A branch switch during a rebuild hands off one branch and its commit

- **GIVEN** a watched git source whose poll found branch `main` at commit B
- **WHEN** the checkout switches to branch `other` at a sibling commit C before the rebuild completes
- **THEN** the change event's branch state is `main` at B, and `head_commit` is B
- **AND** a later event's branch state is `other` at C

#### Scenario: A seed whose build fails after a successful clone reports the fetch

- **GIVEN** a URL-only git source whose seed clones its remote and then fails to build its states
- **THEN** `last_fetch_at` is the time of that clone and `head_commit` is absent

#### Scenario: Seed error, seed success, poll failure and recovery

- **GIVEN** a git source whose first seed attempt failed, so `last_error` is the seed's error
- **WHEN** a later seed attempt succeeds, then a poll fails, then the next poll succeeds fully with HEAD unchanged
- **THEN** `last_error` is absent after the seed succeeds, is `WATCH_FAILED` after the failed poll, and is absent after the recovering poll

#### Scenario: A path source does not report a fetch

- **WHEN** a git source configured with a local path, other than a remote multi-branch source's branch, has seeded
- **THEN** it reports `head_commit` for the commit its seed built from and no `last_fetch_at`

#### Scenario: A remote branch's git source reports only its own fetches

- **GIVEN** a watched remote multi-branch source matching `main` and `feature/*` whose boot admitted `main`, the default branch, and `feature/b`
- **WHEN** both branch git sources have seeded and then feature/b's git source polls and fetches successfully
- **THEN** feature/b's `last_fetch_at` is absent after its seed and is that poll's time after it
- **AND** main's branch git source reports no `last_fetch_at`, and the clone's reports the clone's own fetches

### Requirement: Status reports whether doc-to-code links have landed

`/source-manifest/status`, and so MCP `source_status`, SHALL carry a `doc_links` object whose `state` is
`pending`, `retrying`, `gave_up`, `reconciled` or `none_requested` for the links-only work owed by sources indexed
once, with a `reason` unless `reconciled` or `none_requested`. When the staleness service does not answer, the
object SHALL state `available: false` with a reason; the key SHALL NOT be omitted. `phase` SHALL keep its meaning.

#### Scenario: Links not yet landed at ready

- **GIVEN** a fresh store with a source indexed once whose links-only pass has not yet succeeded, and no source or
  retry bound has given up
- **WHEN** a consumer reads status after `phase` is `ready`
- **THEN** `doc_links.state` is `pending` or `retrying` with a `reason`

#### Scenario: The request not yet sent is still owed

- **GIVEN** a source indexed once whose seed has settled but whose links request has not been accepted, and no
  terminal failure has been reported
- **WHEN** a consumer reads status
- **THEN** `doc_links.state` is `pending`, not `none_requested` or `reconciled`

#### Scenario: Links landed

- **GIVEN** every source indexed once has had its links request accepted
- **WHEN** a successful links-only pass has covered every accepted request
- **THEN** `doc_links.state` is `reconciled` and `doc_context` answers carry the passages' links

#### Scenario: The service's retry bound gives up until the next accepted request

- **GIVEN** the staleness service's links-only retrying has passed its bound, and no source reports `gave_up`
- **WHEN** a consumer reads status
- **THEN** `doc_links.state` is `gave_up` with a reason
- **AND WHEN** a later links request is accepted
- **THEN** the state is `pending` or `retrying`, and becomes `reconciled` only once a pass covers it

#### Scenario: A source's terminal failure holds the aggregate

- **GIVEN** a source indexed once whose settlement failed or whose visibility or send wait ran out, so it reports
  `gave_up`
- **WHEN** another source's links request is accepted and its pass succeeds, and the staleness service answers
- **THEN** `doc_links.state` stays `gave_up` while that source reports it

#### Scenario: Only watched sources

- **GIVEN** a deployment whose sources are all watched or swept
- **WHEN** a consumer reads status
- **THEN** `doc_links.state` is `none_requested`

#### Scenario: Staleness service unavailable

- **WHEN** the staleness service does not answer within the readiness timeout
- **THEN** `doc_links` reports `available: false` with a reason, and the rest of the status payload is returned

### Requirement: Every surface judges sources by the aggregate phase

`/source-manifest/capabilities` and `/source-manifest/health` SHALL derive source readiness and `healthy` from the aggregate `phase` that `/source-manifest/status` reports. While a source has a `last_error`, both SHALL flag it beside that value, without the error's detail: capabilities in the source `reason`, health in its `Sources` row. An error count alone SHALL NOT change readiness or raise the flag.

#### Scenario: A file is skipped because it does not parse

- **GIVEN** every source has seeded and one has a nonzero error count but no `last_error`
- **WHEN** a client requests status, capabilities and health
- **THEN** the phase is `ready`, source readiness is `ready` without a reason, and health is healthy in every row
- **AND** status still reports the error count

#### Scenario: A seeded source's polls fail and recover

- **GIVEN** the phase is `ready` and a git, s3, url or code source has the last error `WATCH_FAILED`
- **WHEN** a client requests capabilities and health
- **THEN** source readiness is `ready` with reason `source_errors_present`
- **AND** health is healthy with its `Sources` row unhealthy
- **AND** both flags are gone once the source has reported without a `last_error`

#### Scenario: A source's seed keeps failing

- **GIVEN** a source that was configured at boot has not seeded and carries its seed's `last_error`
- **WHEN** a client requests capabilities and health
- **THEN** the source state is `seeding`, and `degraded` after the seed timeout, with reason `source_errors_present`
- **AND** health's `Sources` row is unhealthy, and health is not healthy once the phase is `degraded`

#### Scenario: A seed lost entities

- **GIVEN** every source has seeded and one reports lost entities
- **THEN** the phase and the source state are `degraded`, and health is not healthy

### Requirement: A url source reports that none of its pages can be fetched

A url source SHALL set `last_error` with code `WATCH_FAILED` while the latest fetch of every configured page has failed, during its seed or a later poll, and SHALL clear it once a fetch succeeds. Its error count SHALL include the pages whose latest fetch failed. The message SHALL name the failing page's host and a fixed cause or HTTP status, and MUST NOT contain the configured URL or the client's error. A fetch ended by a stop is not a failure.

#### Scenario: The only page cannot be fetched

- **GIVEN** a url source with one page whose host refuses the connection
- **WHEN** its seed has finished
- **THEN** the source reports phase `watching`, a nonzero error count and `last_error` with code `WATCH_FAILED`
- **AND WHEN** a later poll fetches the page
- **THEN** `last_error` is absent and the page no longer counts as an error

#### Scenario: A page fails after it was fetched

- **GIVEN** a seeded url source with one page
- **WHEN** a poll fails
- **THEN** `last_error` has code `WATCH_FAILED` until a poll succeeds, including one answered `304`

#### Scenario: One of several pages is dead

- **GIVEN** a url source with two pages, one fetched and one answered `404`
- **THEN** the error count is 1 and `last_error` is absent
- **AND WHEN** the other page's poll fails too
- **THEN** the error count is 2 and `last_error` is set

#### Scenario: The URL carries a credential

- **GIVEN** a page URL with user info and a signed query whose fetch fails, directly or after a redirect
- **THEN** the serialized status report contains neither, and `last_error` names the host

### Requirement: A code source reports that a folder cannot be reindexed

A code source SHALL set `last_error` with code `WATCH_FAILED` when a periodic reindex fails for one of its configured folders, and SHALL clear it after a pass in which none fails. The message SHALL name the configured folder and a fixed cause, and MUST NOT contain the underlying error. A file that is skipped because it does not parse is not a failed reindex, and a pass ended by a stop changes nothing.

#### Scenario: The folder is deleted and comes back

- **GIVEN** a seeded code source that reindexes periodically
- **WHEN** its folder is deleted and a pass runs
- **THEN** `last_error` has code `WATCH_FAILED` and names the folder, and the source's phase is unchanged
- **AND WHEN** the folder is back and a pass succeeds
- **THEN** `last_error` is absent

#### Scenario: One of two folders is gone

- **GIVEN** a code source with two folders, one of them deleted
- **WHEN** a pass reindexes the other folder successfully
- **THEN** `last_error` names the deleted folder

#### Scenario: A file does not parse

- **WHEN** a pass finds a file that does not parse
- **THEN** the error count rises and `last_error` is absent

