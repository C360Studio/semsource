## ADDED Requirements

### Requirement: Documents go stale with their file even when the change was not observed

A watching doc source SHALL request a staleness pass for each available root once that root's seed is published and at least every 2 hours after, whether or not its watcher runs or anything changed, and SHALL request one when it observes a document deleted, created or shrunk. It SHALL send a refused request again within a minute. Each request SHALL name the system and owner the root's documents carry. A source that is not watching SHALL request no marking pass.

#### Scenario: A document deleted while the service was down

- **GIVEN** a watched docs root whose `a.md` was ingested
- **WHEN** the service stops, `a.md` is deleted, and the service starts and its staleness pass completes
- **THEN** the document and its passages carry `entity.lifecycle.stale`

#### Scenario: A recreated document loses its marker

- **GIVEN** the entities of a deleted `a.md` carry `entity.lifecycle.stale`
- **WHEN** `a.md` is recreated with the same content and the pass its creation requests completes
- **THEN** none of them carries the marker

#### Scenario: A file absent only while a pass ran

- **GIVEN** the root's watcher is not running
- **WHEN** a pass marks `x.md` while it is briefly absent, and `x.md` is restored with nothing else changing
- **THEN** the root's next recurring pass clears the marker

#### Scenario: Two passes fail

- **GIVEN** a document was deleted and the two passes requested since then both failed
- **WHEN** the root's next recurring pass succeeds
- **THEN** the document carries `entity.lifecycle.stale`

#### Scenario: A refused request is sent again

- **WHEN** the staleness service refuses a root's request
- **THEN** the source requests a pass for that root again within a minute

#### Scenario: A multi-segment relative root

- **GIVEN** a watched docs root configured as `docs/guides` with no project
- **WHEN** `docs/guides/a.md` is deleted
- **THEN** the request names the system `docs-guides`, and the pass marks the document

#### Scenario: A source indexed once

- **GIVEN** a docs source with watching disabled
- **WHEN** one of its files is deleted
- **THEN** no marking pass is requested and the document stays unmarked

### Requirement: An unavailable docs root does not hold back its siblings

A watching doc source SHALL index and sweep each available root, and watch each available directory root, without waiting for an unavailable one, which it SHALL retry until available. It SHALL NOT create a missing root or request a sweep of a missing directory, and SHALL report an incomplete seed. After the startup readiness wait it SHALL sweep a missing root as a deleted file only when the root's parent directory exists and the graph holds that root's own single-file document.

#### Scenario: A single-file root and a sibling's document deleted while down

- **GIVEN** the watched roots `README.md` and `docs` were ingested
- **WHEN** the service stops, `README.md` and `docs/a.md` are deleted, and the service starts and its passes complete
- **THEN** the documents of both carry `entity.lifecycle.stale`

#### Scenario: A missing directory that comes back

- **GIVEN** the watched roots `docs` and `guides` were ingested, and `guides` is missing at startup
- **WHEN** the service starts
- **THEN** `docs` is indexed and swept, no document of `guides` is marked, and `guides` is not created
- **AND** once `guides` is back, it is indexed and swept without a restart

#### Scenario: A directory that disappears before it is watched

- **GIVEN** the watched roots `docs` and `guides`, both indexed at startup
- **WHEN** `guides` is removed after it is indexed and before its watcher starts
- **THEN** `guides` is not recreated and no sweep is requested for it, while `docs` is watched and swept
- **AND** once `guides` is back, it is indexed, watched and swept without a restart

#### Scenario: A missing root of unknown kind

- **WHEN** a root is missing and the graph holds no single-file document for it, or cannot be read
- **THEN** the root is treated as unavailable and no pass is requested for it
