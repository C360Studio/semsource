# entity-publish-integrity Specification

## Purpose
The publish boundary (`internal/entitypub`) never loses entities silently: the
producer enforces the substrate ID contract (semstreams ValidateEntityID), the
buffered publisher applies bounded backpressure and drops LOUDLY (real counters,
WARN logs), and per-source status reflects delivery truth — parse failures,
rejections, drops, and terminal publish failures are all visible in error counts.
## Requirements
### Requirement: Publish gate enforces the downstream contract

The publish boundary (`internal/entitypub`) SHALL validate entity IDs with the substrate's own
validator (semstreams `ValidateEntityID`) before publishing, so an entity that graph-ingest would
reject is rejected at the producer with an error attributing the source and the offending segment.

#### Scenario: Invalid segment rejected at the producer

- **WHEN** a payload carries an entity ID with a segment violating the graph-ingest alphabet
- **THEN** publish fails with an error naming the entity ID and source instance, the entity is not
  sent, and the source's error count increments

### Requirement: The publisher never drops silently

The buffered entity publisher SHALL NOT discard entities silently. On buffer overflow it SHALL
apply bounded backpressure; if the bound is exceeded it SHALL drop loudly: increment a real drop
counter, log the entity ID and source at WARN, and surface the counter in source status.

#### Scenario: Sustained overflow is visible

- **WHEN** the publisher's buffer remains full beyond the bounded backpressure window
- **THEN** the drop counter surfaced in source status increments by exactly the number of dropped
  entities and a WARN log names each dropped entity ID

#### Scenario: Transient overflow loses nothing

- **WHEN** the buffer fills transiently and drains within the backpressure bound
- **THEN** every entity is delivered and the drop counter does not increment

### Requirement: Source status reflects delivery truth

Per-source status SHALL count an entity as ingested only once it is confirmed onto the graph stream,
never at acceptance into the send buffer and never provisionally with a later correction. Parse
failures and publish rejections SHALL appear in `error_count` with `last_error` detail, and buffer
drops and terminal publish failures in `error_count` and the loss figures, so a healthy-looking
status implies entities reached the graph substrate.

#### Scenario: Parse failure is visible

- **WHEN** a source file fails to parse during seed or reindex
- **THEN** the source's `error_count` is greater than zero and `last_error` describes the failure

#### Scenario: Rejected entities are not counted as ingested

- **WHEN** entities are rejected by the publish gate or dropped by the publisher
- **THEN** they are excluded from the ingested/confirmed count and reflected in error/drop counts

#### Scenario: Acceptance is not confirmation

- **GIVEN** an entity accepted into the publisher's send buffer whose delivery is not yet confirmed
- **WHEN** the status surface is polled
- **THEN** the entity is absent from the confirmed count, and present in the offered count

#### Scenario: A terminal failure after acceptance is never counted

- **GIVEN** an entity that was accepted for publication and then failed terminally after retries
- **WHEN** the status surface is polled
- **THEN** the entity is absent from the confirmed count at every point in its lifetime, and is
  reflected in the loss figures

#### Scenario: A terminal failure after admission is resent only on an input change or a restart

- **GIVEN** an entity that was accepted for publication and then failed terminally, for example
  because NATS stayed unreachable past the delivery budget
- **WHEN** its source reindexes later and the entity's input is unchanged
- **THEN** the entity is not guaranteed to be published again, and stays reflected in the loss
  figures and the source's `error_count`
- **AND** it is published again when its input changes or the source restarts, and restarting the
  source is the remedy (an automatic resend is tracked in #894)

### Requirement: The ingest transport stream refuses rather than evicts

The JetStream stream carrying SemSource's `graph.ingest.*` publications SHALL declare a finite age
bound, a finite byte bound, an explicit discard policy that refuses writes at the ceiling rather
than evicting undelivered messages, and a fixed retention policy that removes a message once
graph-ingest has acknowledged it and retains one published before graph-ingest's consumer exists.
The stream SHALL use file storage unless the operator selects the `ephemeral` posture, which uses
memory storage. Only the posture and the byte bound SHALL be configurable; the subjects, age bound,
replicas, discard policy and retention policy SHALL NOT be.

#### Scenario: Transport pressure is visible to the producer

- **GIVEN** the ingest transport stream holds unconsumed messages up to its byte bound
- **WHEN** a source publishes an entity
- **THEN** the publish is retried within the publisher's bounded delivery budget and then fails rather than succeeding
- **AND** the failure is counted and surfaced on the owning source's status, not discarded

#### Scenario: Bounds and policy are declared, not inherited

- **WHEN** the ingest transport stream configuration is validated
- **THEN** it declares a positive age bound, a positive byte bound, a discard policy, and a retention policy
- **AND** validation fails if any of the bounds or the discard policy is absent, rather than falling back to a server
  default

#### Scenario: An applied entity frees its space

- **GIVEN** graph-ingest has applied and acknowledged every published entity
- **WHEN** the stream's state is read
- **THEN** it holds no `graph.ingest.entity` message

#### Scenario: A restart within the age bound republishes without refusal

- **GIVEN** a completed seed whose stream bytes exceed half the byte bound
- **WHEN** SemSource alone restarts within the age bound and republishes the corpus
- **THEN** no publish is refused and status reaches `ready` with no dropped or failed entities

#### Scenario: A publish before the consumer binds is not lost

- **GIVEN** a freshly created ingest transport stream with no consumer bound
- **WHEN** a source publishes an entity and graph-ingest binds afterwards
- **THEN** graph-ingest applies that entity

#### Scenario: The durable posture survives a NATS restart

- **GIVEN** a deployment with the default posture and messages published but not yet applied
- **WHEN** NATS restarts before graph-ingest applies them
- **THEN** the messages are still in the stream and graph-ingest applies them after it reconnects

#### Scenario: The ephemeral posture uses memory storage

- **GIVEN** a configuration whose `graph_stream.posture` is `ephemeral`
- **WHEN** the stream configuration is resolved
- **THEN** the stream uses memory storage and every other fixed property is unchanged

#### Scenario: An operator sizes the byte bound

- **GIVEN** a configuration that sets `graph_stream.max_bytes`
- **WHEN** the stream configuration is resolved
- **THEN** the configured bound replaces the default and nothing else changes

#### Scenario: The raw stream overrides are gone

- **GIVEN** a configuration with a top-level `streams` key
- **WHEN** the configuration loads
- **THEN** loading fails and the error names `streams`

#### Scenario: An unknown posture is refused

- **GIVEN** a configuration whose `graph_stream.posture` is neither `durable` nor `ephemeral`
- **WHEN** the configuration loads
- **THEN** loading fails and the error names the posture

### Requirement: Backpressure is visible even when nothing is lost

The publisher already drops loudly. Backpressure that does NOT drop — the bounded
retry path taken when the transport refuses a publish — SHALL also be observable,
because a publisher retrying every entity is functionally stalled while reporting
no drops, no failures, and no errors.

Sustained retrying SHALL raise a `Warn` naming the condition, on entering that
state rather than per attempt, and SHALL clear when publishing recovers. The
cumulative retry count SHALL be exported as a metric and surfaced in source
status alongside the existing published, failed, and dropped counts.

#### Scenario: A retrying publisher is not silent

- **GIVEN** a transport applying sustained backpressure so that publishes are
  retried rather than refused outright
- **WHEN** the instance runs at the default log level
- **THEN** a `Warn` names the backpressure condition, and the retry count is
  visible in metrics and source status

#### Scenario: Retrying does not log per attempt

- **WHEN** backpressure persists across many entities and many retry attempts
- **THEN** the condition is logged on entry and on recovery, not once per attempt

#### Scenario: Recovery is reported

- **WHEN** the transport accepts publishes again after a period of backpressure
- **THEN** the recovery is recorded and the condition is no longer reported as active

### Requirement: Publish errors are classified by kind, and only terminal kinds fail an entity

The publisher SHALL classify every publish error as retryable or terminal by
error class, never by string comparison. Retryable classes are the transient
transport conditions: circuit-open, not-connected, timeout/deadline expiry,
no-responders, and stream-capacity refusal (the ingest stream's documented
refuse-rather-than-evict posture). Terminal classes are conditions retrying
cannot cure (marshal failure, invalid subject) and shutdown cancellation.

A retryable error SHALL be retried within a bounded per-entity delivery
budget. An entity SHALL be marked failed only on budget exhaustion or a
terminal class. Failure messages SHALL state what actually happened: an
entity failed on first attempt is never described as having failed "after
retries", and budget exhaustion states the attempt count.

#### Scenario: A transient broker outage loses nothing within the budget

- **GIVEN** a seed publishing entities and a broker unreachable for a period
  shorter than the delivery budget
- **WHEN** the broker returns
- **THEN** every entity published during the outage window is delivered,
  the failed count is zero, and the retries counter reflects the outage

#### Scenario: A full ingest stream is retried, not abandoned

- **GIVEN** the ingest stream at its capacity ceiling refusing writes
- **WHEN** capacity frees within the delivery budget
- **THEN** refused entities deliver on retry rather than having been
  terminally failed on first refusal

#### Scenario: A dead transport still fails loudly, after the budget

- **GIVEN** a transport that never recovers
- **WHEN** an entity's delivery budget is exhausted
- **THEN** the entity is marked failed, and the failure names the attempt
  count and final error class

### Requirement: Retried publishes are idempotent

Because the ingest consumer applies entity merges by APPENDING triples, and a
timed-out publish may have succeeded server-side, every publish that can be
retried SHALL carry a deterministic per-payload message ID (derived from the
entity identity and content) so the stream's duplicate-detection window
collapses ambiguous retries to a single stored message. The retry budget's
total wall-clock SHALL fit within the stream's duplicate window, so a retry
can never land outside the window that makes it safe.

#### Scenario: An ambiguous timeout does not double-apply

- **GIVEN** a publish that times out after the server stored the message
- **WHEN** the publisher retries it
- **THEN** the stream stores one copy and downstream merge applies once

### Requirement: Failure logging aggregates; floods never spray

Terminal publish failures SHALL be reported edge-triggered: one entry at the
default level on entering a failing state (naming the first entity and the
error class) and one on recovery, with counts carried by the failed counter
and the seed-end summary. A flood of N failing entities SHALL NOT produce N
log lines.

#### Scenario: A failure flood is one entry, not thousands

- **GIVEN** thousands of entities failing terminally in one window
- **WHEN** the window elapses
- **THEN** the default-level log carries one entering-failure entry and one
  recovery entry, and the exact count is available on the metrics and status
  surfaces

### Requirement: A republish leaves exactly the statements the source last emitted
When a reconcile-enabled publisher republishes an entity ID whose producer knows the source content changed, its `semsource` statements in contract group `source` SHALL converge to exactly what that publish carried. Each successful stream publish not marked `SkipReconcile` MUST be followed by one reconcile of group `source`, touching no other group or source. Producers SHALL mark `SkipReconcile` when change is unknown, even on the first pass after a start, except a watched cfgfile manifest root.

#### Scenario: A dropped call and doc comment are removed
- **GIVEN** ast-source has published function `Run` with `code.relationship.calls` and `code.doc.comment`
- **WHEN** the file is edited to drop both and `Run` is republished
- **THEN** the stored entity in `ENTITY_STATES` carries neither predicate
- **AND** it carries the republished `code.metric.start-line`

#### Scenario: A restart over an unchanged corpus makes no reconcile calls
- **GIVEN** ast-source starts over a retained store and an unchanged corpus
- **WHEN** its first pass and any unchanged reindex republish every entity
- **THEN** the publisher sends no reconcile request

#### Scenario: An edit made while semsource was down is the known gap
- **GIVEN** a file edited to drop a predicate while semsource was not running, on an entity other than a watched cfgfile manifest root
- **WHEN** semsource starts and its first pass republishes the file
- **THEN** the dropped predicate stays until the file's next edit, which reconciles it

#### Scenario: Other sources and non-group predicates survive
- **GIVEN** an entity carrying a `supersession` lineage edge, a `lifecycle` stale marker and `entity.ontology.class`
- **WHEN** it is republished with fewer `code.*` predicates
- **THEN** the lineage edge, the stale marker and `entity.ontology.class` are unchanged

#### Scenario: A birth is reconciled once its write applies
- **GIVEN** an entity ID that is absent from `ENTITY_STATES` when its reconcile first reads it
- **WHEN** the read reports `entity_not_found`
- **THEN** the publisher counts no error and reads again until the stream write applies, within the reconcile budget
- **AND** the reconcile then commits without removing any statement the publish carried

#### Scenario: A reconcile failure is visible but does not fail delivery
- **GIVEN** a stream publish that succeeded
- **WHEN** its reconcile fails, or its stream write is not applied within the reconcile budget
- **THEN** a reconcile-failure counter moves and the entity still counts as published
- **AND** every re-read is bounded by that budget, and no replace is sent over state the reconcile has not read

#### Scenario: An older queued write cannot restore a dropped predicate
- **GIVEN** two publishes of one entity acknowledged but not yet applied, the newer dropping predicate P
- **WHEN** both apply and the newer publish's reconcile runs
- **THEN** the reconcile waits until the stored state shows the newer write before replacing the group
- **AND** the stored entity does not carry P

#### Scenario: A later publish's statements are never removed by an older reconcile
- **GIVEN** a publish whose reconcile has not committed
- **WHEN** a later publish of the entity is sent, whether or not it reconciles itself
- **THEN** the older reconcile commits only if the later publish carries the same group statements
- **AND** no statement the later publish carried is removed by it

### Requirement: Reconcile is enabled only for handlers proven to publish complete sets
A publisher SHALL reconcile only when its handler opts in, and a handler MUST opt in only after a test proves that each of its publishes carries the entity's complete `semsource` statement set for group `source` (one writer per entity ID). The supersession publisher SHALL NOT reconcile. A publish that may share its entity ID with another writer (#348) or that omits a statement after a store fault SHALL be marked `SkipReconcile`.

#### Scenario: A handler without the completeness test does not reconcile
- **GIVEN** a handler whose publisher was built without the reconcile option
- **WHEN** it republishes an entity with fewer predicates
- **THEN** no reconcile request is sent for that entity

#### Scenario: A shared or faulted publish is not reconciled
- **GIVEN** a reconcile-enabled handler
- **WHEN** it publishes an entity whose ID another manifest can also write, or whose store write failed
- **THEN** no reconcile request is sent for that entity

### Requirement: AST folder and repo publishes carry their complete contains set
Every ast-source publish of a `folder` or `repo` entity SHALL carry that entity's complete `code.structure.contains` set, built from every file the watch path has indexed. Two live folders whose paths sanitize to one entity ID (an existing identity limit) are excluded likewise: a watch event SHALL NOT publish that ID, and a full pass publishes each path's set without reconcile. A watch event MUST NOT publish a folder from the event's file alone. A watch event that adds or removes an indexed path SHALL republish the repo and each ancestor folder of that path, and an ancestor left with no indexed file SHALL be published with no `contains`. A watch modify of an already indexed path SHALL NOT republish any folder.

#### Scenario: A watch edit keeps the folder's other children
- **GIVEN** ast-source has indexed `a/one.go`, `a/b/x.go` and `a/c/y.go`
- **WHEN** `a/b/x.go` is modified and the watcher delivers the event
- **THEN** folder `a` in `ENTITY_STATES` still contains `a/b`, `a/c` and `a/one.go`

#### Scenario: A watch create adds the new file to its folder
- **GIVEN** ast-source has indexed `a/one.go`, `a/b/x.go` and `a/c/y.go`
- **WHEN** `a/new.go` is created and the watcher delivers the event
- **THEN** folder `a` contains `a/new.go` as well as its earlier children

#### Scenario: A watch delete removes the file and clears an emptied folder
- **GIVEN** ast-source has indexed `a/one.go`, `a/b/x.go` and `a/c/y.go`
- **WHEN** `a/c/y.go` is deleted and the watcher delivers the event
- **THEN** folder `a` no longer contains `a/c`
- **AND** folder `a/c` carries no `code.structure.contains`

#### Scenario: A deleted directory's folder is cleared
- **GIVEN** ast-source has indexed `a/one.go` and `a/b/x.go`
- **WHEN** directory `a/b` is removed and the watcher delivers the event
- **THEN** folder `a` no longer contains `a/b`
- **AND** folder `a/b` carries no `code.structure.contains`

### Requirement: A periodic reindex does not rewrite unchanged folder and repo entities
A periodic ast-source reindex SHALL NOT send a merge-only publish of a `folder` or `repo` entity whose statements, apart from `dc.terms.created`, equal those this process last had admitted by the publisher for that ID. A publish the publisher refused MUST NOT count as admitted, so the next pass publishes it again. A reconcile target (the repo and each ancestor of a changed path) SHALL always be published. The initial seed and watch-event publishes are not gated.

#### Scenario: An idle reindex publishes no containers
- **GIVEN** ast-source has seeded `a/one.go` and `a/b/x.go`
- **WHEN** a periodic reindex runs and no file changed
- **THEN** no `folder` or `repo` entity is published

#### Scenario: A changed tree republishes the affected containers
- **GIVEN** ast-source has seeded `a/one.go` and `a/b/x.go`
- **WHEN** `a/b/y.go` is added and the next periodic reindex runs
- **THEN** folder `a/b` is published with `a/b/y.go` in its `contains` set
- **AND** folder `a` and the repo, reconcile targets of the changed path, are published too

#### Scenario: A refused container publish is retried
- **GIVEN** the publisher refused folder `a`'s publish on one reindex
- **WHEN** the next periodic reindex runs with no file changed
- **THEN** folder `a` is published

### Requirement: A stop flush leaves the shared stop deadline to later components

When the entity publisher is stopped with a context that carries a flush cutoff, its flush of buffered entities SHALL end no later than that cutoff, or at once if the cutoff has passed; with no cutoff, no later than the context's deadline. The composition root SHALL give every publisher the same cutoff, ahead of the stop deadline. Entities it could not deliver in that window SHALL be counted as undelivered and reported as the publisher's existing failure, never dropped silently.

#### Scenario: GRAPH refuses writes during a stop

- **WHEN** the publisher is stopped with buffered entities and every publish is refused
- **THEN** Stop returns no later than its flush cutoff
- **AND** its error names the number of undelivered entities

#### Scenario: Several publishers share one cutoff

- **WHEN** several publishers holding buffered entities are stopped one after another under one stop context with a flush cutoff, and every publish is refused
- **THEN** the last of them returns no later than that cutoff
- **AND** the time between the cutoff and the stop deadline is left to the components stopped afterwards

### Requirement: A cancelled producer stops publishing

A source's seed, reindex, and container publish loops SHALL stop at the next entity once their context is cancelled, and a `Send` waiting for buffer space SHALL return when its context ends. A `Send` refused because its context ended SHALL NOT be counted as a drop. A source's Stop SHALL stop its publisher even when an earlier stop step failed or the stop context has ended.

#### Scenario: Stop during a seed while GRAPH refuses writes

- **WHEN** a source is stopped while its seed is publishing and its publisher's buffer is full
- **THEN** the seed ends without waiting out the send timeout
- **AND** the source's publisher is stopped and reports its undelivered entities

### Requirement: A stop reports only what its own settlement lost

The publisher's Stop SHALL fail only for entities lost after that Stop began. Entities lost earlier SHALL remain counted in the publisher's lifetime totals.

#### Scenario: A publisher that lost an entity earlier stops cleanly

- **WHEN** a publisher dropped an entity before Stop and everything it holds at Stop is delivered
- **THEN** Stop returns no error
- **AND** the lifetime lost count still includes the earlier drop

### Requirement: A git commit entity states only the files it changed, within a bounded path count and size

A git commit entity SHALL still be published when its changed paths are omitted. When the commit is a shallow boundary of the repository it MUST carry no `source.git.commit-touches` triple and exactly one `source.git.commit-touches-omitted` triple with the object `shallow-boundary`, whatever its size. For every other commit, a genuine root included, whose changed paths number at most 1,000 and total at most 262,144 bytes, it MUST carry every changed path as `source.git.commit-touches` and no `source.git.commit-touches-omitted` triple; when either limit is exceeded it MUST carry no `touches` triple and exactly one `source.git.commit-touches-omitted` triple with the object `over-limit`. Each `touches` object SHALL be the path as git stores it when that path is valid UTF-8 with no `"`, `\` or control byte, and otherwise git's C-quoted form of it; the limits count the bytes git stores.

#### Scenario: A shallow clone's boundary commit does not claim its whole tree

- **GIVEN** a repository of three commits, each adding one file, cloned with `--depth 1`
- **WHEN** the git source ingests the clone
- **THEN** the boundary commit's entity has no `source.git.commit-touches` triple and one `source.git.commit-touches-omitted` triple with the object `shallow-boundary`
- **AND** the entity still carries its SHA, subject and authored-by triples

#### Scenario: A shallow boundary takes precedence over size

- **GIVEN** a repository whose latest commit modifies one file in a tree of 1,001 files, cloned with `--depth 1`
- **WHEN** the git source ingests the clone
- **THEN** the boundary commit's entity has no `source.git.commit-touches` triple and exactly one `source.git.commit-touches-omitted` triple, with the object `shallow-boundary`

#### Scenario: A commit with more paths than the bound is published without them

- **GIVEN** a full repository whose second commit adds 1,001 files
- **WHEN** the git source ingests it
- **THEN** that commit's entity has no `source.git.commit-touches` triple and one `source.git.commit-touches-omitted` triple with the object `over-limit`
- **AND** its marshalled entity message is smaller than 1,048,576 bytes

#### Scenario: A commit at the bound keeps its complete set

- **GIVEN** a full repository whose second commit adds exactly 1,000 files with short names
- **WHEN** the git source ingests it
- **THEN** that commit's entity has 1,000 `source.git.commit-touches` triples naming exactly those files and no `source.git.commit-touches-omitted` triple

#### Scenario: Paths totalling exactly the byte bound keep their complete set

- **GIVEN** a commit whose changed paths number fewer than 1,000 and total exactly 262,144 bytes
- **WHEN** the git source ingests it
- **THEN** its entity carries every one of those paths as `source.git.commit-touches` and no `source.git.commit-touches-omitted` triple

#### Scenario: Long paths reach the byte bound before the count bound

- **GIVEN** a commit whose changed paths number fewer than 1,000 but total 262,145 bytes
- **WHEN** the git source ingests it
- **THEN** its entity has no `source.git.commit-touches` triple and is marked `over-limit`

#### Scenario: An ordinary commit is unchanged

- **GIVEN** a full repository whose genuine root commit adds two files and whose second commit modifies one
- **WHEN** the git source ingests it
- **THEN** the root commit touches both files, the second touches the one file, and neither carries `source.git.commit-touches-omitted`

#### Scenario: Paths are counted and published as git stores them

- **GIVEN** a root commit adding 400 files, each named three digits and 60 copies of `日` (73,200 bytes in all), in a repository with `core.quotePath` on
- **WHEN** the git source ingests it
- **THEN** that commit's entity carries those 400 names, unquoted, as `source.git.commit-touches` and no `source.git.commit-touches-omitted` triple
- **AND** a commit adding 1,000 files and one named a single space is marked `over-limit`

#### Scenario: Git display configuration does not change a commit's paths

- **GIVEN** a full repository with `log.showRoot` off and rename detection on, whose genuine root adds `a.go` and `b.go` and whose later commit renames `b.go` to `c.go`
- **WHEN** the git source ingests it
- **THEN** the root touches `a.go` and `b.go`, and the rename touches `b.go` and `c.go`
- **AND** with `diff.ignoreSubmodules` set to `all`, a commit adding a gitlink `module` touches exactly `module`

#### Scenario: A boundary that moves during the walk is not mixed with it

- **GIVEN** a clone whose shallow boundary a fetch moves while the git source walks its history, including a fetch that makes a full clone shallow just before the walk and another that unshallows it just after
- **WHEN** the git source ingests it
- **THEN** each commit's paths are classified against the boundary the walk itself saw: a boundary commit carries only the `shallow-boundary` marker, or, once deepened, exactly the paths it changed

#### Scenario: The bounds govern raw path bytes, not the message

- **GIVEN** a commit within both bounds whose paths JSON escapes heavily, or whose subject is longer than about 500 KiB
- **WHEN** the git source publishes its entity
- **THEN** the entity carries its complete path set, and its message can still exceed NATS `max_payload`; this residual loss is recorded, not prevented

#### Scenario: Names that are not valid UTF-8 stay distinct and recoverable

- **GIVEN** a commit whose tree adds three files named by the single byte `FE`, the single byte `FF`, and the literal six characters `"\376"`
- **WHEN** the git source publishes its entity and the message is decoded from JSON
- **THEN** its `source.git.commit-touches` objects are exactly `"\376"`, `"\377"` and `"\"\\376\""`, three distinct strings, each of which unquotes to the bytes git stores
- **AND** a commit adding `日本.txt` and `a b` touches exactly those two strings, unquoted

### Requirement: The ingest transport stream captures only what graph-ingest consumes

The ingest transport stream SHALL capture `graph.ingest.entity` and no other subject, so an unconsumed
`graph.ingest.entity` message on it is always an entity graph-ingest has not applied. A live stream that captures more
SHALL be narrowed at start without losing an unapplied entity. Messages on other subjects that the stream captured
before it was narrowed are never read and MAY remain until the stream's age bound expires them; they are not
unapplied entities.

#### Scenario: Only consumed subjects are captured

- **WHEN** the ingest transport stream configuration is resolved
- **THEN** its only subject is `graph.ingest.entity`

#### Scenario: A stream that captured more subjects is narrowed in place

- **GIVEN** a live ingest transport stream that also captures `graph.ingest.batch`, `graph.ingest.manifest`,
  `graph.ingest.status` and `graph.ingest.predicates`, and holds an entity graph-ingest has not applied and messages
  on those other subjects
- **WHEN** SemSource starts on it
- **THEN** the stream captures only `graph.ingest.entity`
- **AND** graph-ingest applies that entity
- **AND** once it has, the stream holds no `graph.ingest.entity` message and still holds the messages on the other
  subjects

### Requirement: A watched cfgfile manifest root reconciles its first publish after a start
On a watching config-file source, the first publish after a start of each manifest root (the `config.manifest` entity and the module, package or project entity) SHALL be reconciled on every successful parse, even with no declarations. Other cfgfile entities, other sources and `watch: false` sources SHALL keep the first-pass skip.

#### Scenario: A requirement removed while down loses its edge at start
- **GIVEN** a watched `svc/go.mod` whose only requirement `github.com/a/b` was ingested, and the source stopped
- **WHEN** that requirement is removed and the source starts
- **THEN** the stored module and manifest entities carry no edge to `github.com/a/b` once the publisher settles

#### Scenario: A child's first publish after a start is not reconciled
- **GIVEN** a watched config source restarting over an unchanged `svc/go.mod`
- **WHEN** its first pass republishes the dependency entities
- **THEN** the publisher sends no reconcile request for them

#### Scenario: A frozen config source keeps the skip
- **GIVEN** a config source with `watch: false` over a retained store
- **WHEN** it starts and publishes its manifests
- **THEN** the publisher sends no reconcile request

