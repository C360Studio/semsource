# entity-staleness Specification

## Purpose
Keep the retention-first graph honest about time: entities whose source
artifact no longer exists stay retained and queryable but carry a governed,
negatively-weighted staleness marker — a hit is never silently a phantom, and
deletion remains the rare graph-aware exception gated upstream.
## Requirements
### Requirement: Stale facts are distinguishable from live facts

SemSource SHALL retain ordinary file-deletion, path-missing and passage-shrink staleness behavior using
its governed graph projection. Retained stale entities SHALL remain distinguishable from live entities.
Automatic whole-source removal marking and positive source reactivation SHALL be unavailable at the
frozen pin after retirement of private recovery authority. A desired removal receipt SHALL NOT imply
new `source_removed` markers or grant freshness to previously marked retained facts.

#### Scenario: Deleted file's entities are marked

- **WHEN** a watched/reindexed source file is deleted and the next index pass completes
- **THEN** its entities remain queryable with the existing staleness marker and ordinary query demotion

#### Scenario: Removed source projection is deferred

- **WHEN** a source is disabled through source management
- **THEN** desired configuration persists and graph history is retained
- **AND** the reply explicitly reports projection unavailable rather than claiming removal provenance was written

#### Scenario: Existing source-removal markers remain sticky

- **GIVEN** retained entities already have `source_removed` markers
- **WHEN** a path reappears, an empty absent-set sweep runs, or the source is re-added
- **THEN** those observations do not clear the markers or claim positive source reactivation
- **AND** ordinary file/passage staleness outside that deferred case remains supported

### Requirement: Document edits supersede instead of orphaning

Editing a document SHALL NOT mint an unrelated new entity while silently retaining the old one;
the document's identity SHALL be stable across edits (path-anchored), with content changes
expressed as supersession/staleness — the collision-prone content-hash-prefix instance is retired.

#### Scenario: Doc edit produces one live entity

- **WHEN** an indexed markdown file is edited and re-ingested
- **THEN** queries surface exactly one live entity for that document, with prior content
  demoted/superseded, not a second co-equal entity

### Requirement: The staleness pass accepts liveness evidence from sources whose artifacts are not files

The staleness lifecycle pass SHALL accept an explicit set of absent artifact paths from the source
that enumerated them, as an alternative to checking a filesystem root. A source whose artifacts are
not files has no path to stat, and its completed enumeration is authoritative evidence for ordinary
file/path and passage staleness only. It SHALL NOT authorize clearing or replacing `source_removed`.

A request carrying an absent set MUST NOT also carry a filesystem root: two liveness oracles that
disagree SHALL be rejected rather than resolved by precedence.

Every path the request does NOT name MUST be treated as present for ordinary file/path and passage
staleness. Those markers clear on that pass when the existing artifact/passage liveness rules establish
the entity is current, rather than waiting for a re-seed. Existing `source_removed` markers MUST remain
unchanged, including when the absent set is empty.

An empty absent set is a valid assertion that enumeration completed and nothing is gone. It MUST be
distinguishable, over the wire and in memory, from a request making no liveness claim. The former marks
no path absent and preserves passage-liveness checks; a supported scope-wide pass remains subject to
its declared reason and authority. A legacy
request for `source_removed` SHALL be refused rather than treated as ordinary liveness evidence.

#### Scenario: A source states which artifacts are gone

- **WHEN** a source supplies the paths its completed enumeration found absent
- **THEN** in-scope entities carrying those paths receive the ordinary staleness reason
- **AND** entities carrying other paths follow the ordinary artifact/passage liveness rules
- **AND** existing `source_removed` markers remain unchanged

#### Scenario: A document's passages are marked with it

- **WHEN** the absent set names the path of a document that has passage entities
- **THEN** ordinary staleness applies to the document and its passages together
- **AND** existing `source_removed` markers are not replaced

#### Scenario: An artifact reappears

- **WHEN** an entity's path is absent from the set a later completed pass supplies
- **THEN** its ordinary staleness marker clears if artifact/passage liveness rules establish it is current
- **AND** a `source_removed` marker is retained without claiming positive source reactivation

#### Scenario: An empty absent set is not a source removal

- **WHEN** a source supplies an absent set containing no paths
- **THEN** no path is treated as absent, and ordinary artifact/passage liveness checks still apply
- **AND** the pass does not remove the source or clear existing `source_removed` markers

#### Scenario: Two liveness oracles in one request

- **WHEN** a request carries both a filesystem root and an absent set
- **THEN** the request is rejected rather than resolved by precedence

### Requirement: A staleness sweep judges only the entities its own root produced

Every source that sweeps for staleness SHALL write an owner fact on each entity it publishes, naming the root or bucket that produced it, and a sweep carrying a liveness oracle SHALL judge only entities whose owner fact names that same root or bucket. A shared system slug SHALL NOT grant one root's sweep authority over another root's entities. A sweep request carrying a filesystem root or an absent set without an owner SHALL be refused. An entity with no owner fact SHALL NOT be marked or cleared by an oracle sweep.

#### Scenario: An AST sweep leaves a docs root's live document alone

- **GIVEN** an AST source at a root and a docs source at that root's `docs` directory, both configured with one project
- **WHEN** the AST source's periodic sweep runs while `docs/a.md` exists
- **THEN** the document and its passages carry no staleness marker

#### Scenario: A sweep still marks its own missing artifact

- **GIVEN** an entity whose owner fact names a root
- **WHEN** that root's sweep runs after the entity's file was deleted
- **THEN** the entity is marked stale with the request's reason

#### Scenario: An oracle sweep without an owner is refused

- **WHEN** a lifecycle request carries a root path or an absent set and no owner
- **THEN** the pass refuses it and marks nothing

### Requirement: Config-file entities go stale with their manifest
The config-file source SHALL give every entity it publishes a lifecycle owner fact and its declaring manifest's file path, and SHALL trigger the staleness pass for its root after the initial seed when watching, and on a watch delete or create. When a manifest is deleted, every entity it declared SHALL carry `entity.lifecycle.stale` once the pass completes, and re-creating the manifest SHALL clear the marker. A dependency removed from a manifest that still exists is retained live, without the marker.

#### Scenario: A deleted manifest's entities are marked stale
- **GIVEN** a watched config source has ingested `svc/go.mod` with one dependency
- **WHEN** `svc/go.mod` is deleted and the staleness pass completes
- **THEN** the module entity and the dependency entity both carry `entity.lifecycle.stale`

#### Scenario: Re-creating the manifest clears the marker
- **GIVEN** the entities of a deleted `svc/go.mod` carry `entity.lifecycle.stale`
- **WHEN** `svc/go.mod` is re-created and the staleness pass completes
- **THEN** none of them carries `entity.lifecycle.stale`

#### Scenario: A dependency removed from a live manifest is retained
- **GIVEN** `svc/go.mod` requires `github.com/a/b`
- **WHEN** that requirement is removed and the manifest re-ingested
- **THEN** the dependency entity remains without `entity.lifecycle.stale`, and the manifest no longer has a `requires` edge to it

### Requirement: A lifecycle request is accepted and queued, not run inside the request

The staleness service SHALL validate a lifecycle request synchronously and SHALL reply with an error to a request it refuses. It SHALL queue a valid request, reply that it was accepted without waiting for the pass, run queued passes on its own run context with no limit other than that context, and merge a new request identical to one still waiting when the request carries no absent set. A request with an absent set SHALL NOT merge, because its absent set is the source's state when it was sent.

#### Scenario: A long pass does not hold the request

- **WHEN** a source sends a valid lifecycle request and the pass takes longer than the request timeout
- **THEN** the source receives an accepted reply before the pass finishes
- **AND** the pass runs to completion and converges the markers

#### Scenario: An invalid request is still refused

- **WHEN** a lifecycle request has no reason, names another org, or carries reason `source_removed`
- **THEN** the reply is an error and no pass is queued

#### Scenario: Identical waiting requests merge

- **WHEN** a request without an absent set arrives that is identical to one still waiting in the queue
- **THEN** it is answered as accepted and no second pass runs for it

#### Scenario: Requests with an absent set keep their order

- **WHEN** a request with an absent set arrives that is identical to one still waiting, and a different request was queued between them
- **THEN** both are queued and every request runs in the order it arrived

### Requirement: Stop ends a running staleness pass

Stopping the staleness service SHALL cancel the pass that is running and discard the queued requests, and SHALL return within its stop context.

#### Scenario: Stop during a long pass

- **WHEN** the service is stopped while a pass is running
- **THEN** the pass ends on cancellation and Stop returns before its context ends

