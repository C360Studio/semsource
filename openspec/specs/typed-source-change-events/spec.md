# typed-source-change-events Specification

## Purpose
Typed source change events are the contract between a source handler's `Watch` channel and its
owning processor for deciding what may reach the graph on a file-system change. The doc and URL
handlers (`handler/doc`, `handler/url`) populate `handler.ChangeEvent.EntityStates` — fully-typed
entities carrying vocabulary-predicate triples — for every create/modify watch event, and their
processors' initial ingest pass (`doc-source`, `url-source`) calls the same `IngestEntityStates`
method rather than the package's older `RawEntity`-returning `Ingest`, which the ast, cfgfile,
image, video, and audio handlers still use for their own ingest. A delete event carries only the
changed path and `OperationDelete`, with `EntityStates` intentionally empty. A non-delete watch
event that reaches a doc-source or url-source processor without valid `EntityStates` is a contract
violation: the processor must refuse to publish and must surface the failure through its existing
error/health counters rather than accept the event or fall back to `RawEntity`. Watch and
periodic-reindex loops (ast-source's `handleWatchEvent`/`performFullIndex`, doc-source's watch
path) additionally treat a detected deletion or rename as a first-class event that triggers the
staleness-lifecycle pass (`graph.PublishLifecycleTrigger`) instead of one silently dropped.
## Requirements
### Requirement: Doc and URL watch changes publish typed entity state

Doc and URL handlers used by their source processors MUST emit canonical EntityStates for create and
modify watch events. Delete events MUST carry the changed path and delete operation and MAY omit
EntityState. These watch paths MUST NOT use RawEntity fallback events or dual-populate
`ChangeEvent.Entities`. RawEntity use by other active handlers and synchronous ingest is unaffected.

#### Scenario: A document or URL is created or modified

- **WHEN** a watched document or URL produces changed content
- **THEN** its handler emits canonical typed EntityStates
- **AND** the processor publishes them without inspecting RawEntity fallback data
- **AND** the event contains no RawEntity values

#### Scenario: A watched path is deleted

- **WHEN** a document delete is observed
- **THEN** the event carries the path and delete operation
- **AND** typed or raw entity content is not required

### Requirement: Missing typed state is an observable contract error

A non-delete doc or URL event without valid EntityState MUST publish nothing and MUST report the
contract failure through existing error/health evidence. The processor MUST NOT normalize RawEntity,
silently accept the event, or use a mixed-version fallback.

#### Scenario: Non-delete event has no typed state

- **WHEN** a doc or URL processor receives create or modify without EntityStates
- **THEN** it records a bounded contract error and publishes no entity
- **AND** the failure is observable through existing health or metrics evidence

### Requirement: Delete and rename events publish typed state changes

Watch and periodic-reindex paths SHALL treat file deletion and rename as first-class typed change
events that publish the staleness marker for affected entities — never silently discarded
(the audit found OpDelete events dropped on the floor).

#### Scenario: Delete event reaches the graph

- **WHEN** a watcher or reindex pass observes that a previously indexed file is gone
- **THEN** a typed change event publishes staleness markers for that file's entities within one
  index interval

### Requirement: Object-store changes publish typed entity state without a filesystem watcher

An object-store source SHALL populate canonical typed EntityStates for every object it ingests or
re-ingests, on the same contract the doc and URL handlers follow: no RawEntity fallback, no
dual-population, and a non-delete event lacking valid EntityStates is a contract violation that
publishes nothing and is reported through existing error and health evidence.

Change events here originate from comparing enumeration passes rather than from a filesystem
watcher, so the trigger differs while the published contract does not.

#### Scenario: An object is added or replaced

- **WHEN** an enumeration pass observes a new object, or an existing object with changed metadata
- **THEN** the source emits canonical typed EntityStates for it
- **AND** the event carries no RawEntity values

#### Scenario: A non-delete event without typed state

- **WHEN** an object-store change event for a new or replaced object carries no valid EntityStates
- **THEN** nothing is published for that object
- **AND** the contract failure is observable through existing health or metrics evidence

### Requirement: Object absence retracts only against a complete enumeration

An object-store source SHALL treat an object's absence as a deletion ONLY when observed in an
enumeration pass that completed successfully and covered the full configured prefix. A failed,
partial, or unauthorized listing MUST NOT be interpreted as absence, and MUST NOT publish staleness
or retraction for any entity.

Without this, one transient listing error retracts an entire corpus — the failure mode is total
rather than proportional, and it looks exactly like a legitimate empty bucket.

#### Scenario: An object is genuinely removed

- **WHEN** a completed enumeration pass covering the full prefix no longer contains a previously
  ingested object
- **THEN** a typed change event publishes staleness markers for that object's entities

#### Scenario: A listing fails partway through

- **WHEN** an enumeration pass fails after partial results
- **THEN** no staleness or retraction is published for any entity
- **AND** the failed pass is reported on the source's status surface

#### Scenario: Credentials stop working

- **WHEN** enumeration begins failing authentication against a previously readable bucket
- **THEN** no entity is retracted
- **AND** the source reports the failure rather than an empty corpus

#### Scenario: The prefix is legitimately emptied

- **WHEN** a completed pass over a reachable bucket returns no objects under the prefix, having
  previously returned many
- **THEN** staleness markers publish for the entities of every object that is gone

### Requirement: Git watch changes carry typed entity state

When the git handler's watch observes a new HEAD, its change event MUST carry the commits' typed
entity state, identified under the configured deployment authority.

#### Scenario: A commit is made after startup

- **GIVEN** a watched git source with a configured authority
- **WHEN** a commit is added to the repository
- **THEN** the next change event carries commit entity states
- **AND** every commit state's ID is under the configured authority

### Requirement: A watched file emits one change after it goes quiet
The shared file watcher SHALL emit a change for a path only once the path has had no filesystem event for the configured debounce delay, or once five times that delay has passed since the path's first pending event. A burst of writes to one file whose gaps are each shorter than the delay MUST produce one change event.

#### Scenario: A spread-out burst produces one event
- **GIVEN** a watched directory with a 300 ms debounce delay
- **WHEN** a file is written five times, 100 ms apart
- **THEN** the watcher emits one change event for that file, after the last write

#### Scenario: A continuously written file still flushes
- **GIVEN** a watched directory with a 100 ms debounce delay
- **WHEN** a file is written every 50 ms for one second
- **THEN** the watcher emits at least one change event for that file before the writes stop

### Requirement: A remote git source follows its remote on every poll

A watched git source with a URL and either no local path or a remote multi-branch branch's own checkout SHALL, on every poll, fetch from its remote and fast-forward its checkout before reading HEAD, so a pushed commit produces a change event within one poll interval. A failed fetch or fast-forward MUST add one to the source's error count and skip that poll, logging `Warn` when failures start and `Info` when they recover, not on every poll. Any other source with a local path MUST NOT fetch.

#### Scenario: A commit pushed to the remote after startup is ingested

- **GIVEN** a watched git source whose only configured location is the URL of another repository
- **WHEN** a commit is added to that repository after the watch has started
- **THEN** a later change event carries that commit's entity state

#### Scenario: A remote that cannot be fetched is counted and logged once

- **GIVEN** a watched git source whose remote repository has been removed after the watch started
- **WHEN** three polls fail to fetch
- **THEN** the source's error count has risen by at least three
- **AND** exactly one `Warn` names the failing fetch, and no change event is emitted
- **AND** once the remote is restored, one `Info` reports the recovery

#### Scenario: A remote that rewinds or diverges is a failed poll

- **GIVEN** a watched git source, on its remote's default branch or an explicit one, whose last change event carried the branch's latest commit
- **WHEN** the remote branch is moved back to an ancestor of that commit, or to a commit that does not descend from it
- **THEN** each poll adds one to the error count and emits no change event, and the checkout keeps its HEAD
- **AND** exactly one `Warn` names the failing fetch, and once the remote tip is that commit again one `Info` reports the recovery

#### Scenario: A local git source with a URL does not fetch

- **GIVEN** a watched git source configured with both a local path and a URL, outside any multi-branch source
- **WHEN** a commit is added to the URL's repository
- **THEN** the source fetches nothing and emits no change event for it

### Requirement: A repo source's poll interval governs its git child

When a `repo` source declares `poll_interval`, every `git` source it expands into SHALL carry that interval, for single-branch, per-branch and parent-clone expansion alike. A repo source that leaves `poll_interval` unset MUST leave it unset on the `git` child, so the spawn default applies.

#### Scenario: A declared interval survives expansion

- **WHEN** a `repo` source declares `poll_interval: 5m` and is expanded single-branch, per-branch, or as a parent clone
- **THEN** every `git` source it expands into has `poll_interval` `5m`

#### Scenario: An unset interval keeps the spawn default

- **WHEN** a `repo` source does not declare `poll_interval`
- **THEN** the `git` source it expands into has no `poll_interval` and is spawned with the default

### Requirement: A git source's watch starts from the commit its seed built from

A git source whose seed succeeded SHALL start its poll loop on the seed's checkout and make its first comparison against the HEAD the seed used to build the branch state, handed over by the seed, so a commit landing between the seed and the watch start produces a change event on the first poll. Starting that watch MUST NOT contact the remote; an unreachable remote is then an ordinary failed poll, counted and retried. A watch started without a seed resolves its checkout as before.

#### Scenario: A commit made between the seed and the watch start is published

- **GIVEN** a git source whose seed built its branch state from commit A
- **WHEN** commit B is made on its branch, locally for a path source or on the remote for a URL source, before its watch starts
- **THEN** the first change event after the watch starts carries B's commit entity state

#### Scenario: A remote unreachable at watch start leaves a running poll loop

- **GIVEN** a URL-only git source whose seed succeeded, and whose remote is then removed
- **WHEN** its watch starts
- **THEN** the watch starts without error and each poll adds one to the source's error count
- **AND** once the remote is restored and a commit is pushed to it, a change event carries that commit's entity state

### Requirement: A burst of file changes loses none of them

The shared file watcher SHALL NOT discard a pending change because its consumer is behind: the change SHALL stay pending, and its content SHALL NOT be recorded as seen, until it can be delivered. It MUST keep reading filesystem events meanwhile. When the system reports that its own event queue overflowed, the watcher SHALL read its root again and report every watched file whose content it has not already reported.

#### Scenario: A checkout changes more files than the watcher can hand over at once

- **GIVEN** a watched root and a consumer slower than the burst
- **WHEN** 1,001 files are created, then changed, then deleted
- **THEN** each step reports each file exactly once

#### Scenario: The system's event queue overflows

- **GIVEN** a watched root holding a file whose change produced no event
- **WHEN** the system reports an event overflow
- **THEN** the watcher reports that file

### Requirement: Files already in a new directory are reported

When a directory appears under a watched root, the shared file watcher SHALL watch it and every directory below it, and SHALL report the watched files already in them. Excluded directories and nested repositories MUST NOT be entered.

#### Scenario: A checkout adds a directory of documents

- **WHEN** a directory holding `a.md`, `deep/er/b.md`, `vendor/d.md` and `.hidden/e.md` appears under a watched root
- **THEN** each of the four is reported once
- **AND** nothing under its `node_modules` or a nested repository is reported

### Requirement: A source watches the directories it seeds

A watched docs or config source SHALL report a change to every file its seed would read, whatever the root and the directories above the file are named. Seeding and watching SHALL skip the same directories: those named exactly `node_modules` or `.git`, nested repositories, and for docs the root's `openspec/changes`. An image, video or audio source SHALL watch by the same rule. When a root ends up with no watch, the watcher MUST log a warning naming it.

#### Scenario: A document in a hidden or vendor directory is edited

- **GIVEN** a watched docs root whose seed read `.github/a.md`, `vendor/dep/a.md` and `myvendor/a.md`
- **WHEN** each is edited
- **THEN** each edit is reported

#### Scenario: The root itself has a hidden or vendor name

- **GIVEN** a watched docs, config or image root named `.hidden` or `vendor`
- **WHEN** a seeded file under it is edited
- **THEN** the edit is reported

#### Scenario: A skipped directory stays out

- **WHEN** a file under `node_modules` or a nested repository is edited in a watched docs or config root
- **THEN** it is neither seeded nor reported

#### Scenario: Media below a directory that is not watched

- **GIVEN** an image root whose seed read `node_modules/a.png` and an image in a nested repository, since media seeding skips no directory
- **WHEN** one of them is edited
- **THEN** no change is reported, and the next start reads it again

#### Scenario: Nothing under the root can be watched

- **WHEN** a watcher starts on a root and no watch could be registered
- **THEN** it logs a warning that names the root, and the source's other roots are still watched

### Requirement: A git watch closes its channel when its context ends

When the context passed to the git handler's `Watch` or `WatchSeeded` is cancelled, the poll loop SHALL exit and
close its change channel. Events buffered before closure MAY still be read.

#### Scenario: A cancelled watch closes its channel

- **GIVEN** a running watch on a git source, started through `Watch` or `WatchSeeded`
- **WHEN** its context is cancelled
- **THEN** its change channel closes

