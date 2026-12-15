## ADDED Requirements

### Requirement: Documents go stale with their file even when the change was not observed

A watching doc source SHALL request a staleness pass for each configured root once its initial seed is published, and afterwards whenever the root's set of document paths differs from the set it last saw, whether or not its file watcher is running. It SHALL compare the sets at least once a minute. Each request SHALL name the system and owner the root's documents carry. A root directory that cannot be listed, or a source that is not watching, SHALL cause no such request.

#### Scenario: A document deleted while the service was down

- **GIVEN** a watched docs root whose `a.md` was ingested
- **WHEN** the service stops, `a.md` is deleted, and the service starts and its staleness pass completes
- **THEN** the document and its passages carry `entity.lifecycle.stale`

#### Scenario: A recreated document loses its marker

- **GIVEN** the entities of a deleted `a.md` carry `entity.lifecycle.stale`
- **WHEN** `a.md` is recreated and the next staleness pass completes
- **THEN** none of the entities for its current content carries the marker

#### Scenario: A change the watcher did not report

- **GIVEN** a watched docs root whose file watcher failed to start
- **WHEN** `a.md` is deleted
- **THEN** a staleness pass is requested for the root at the next comparison

#### Scenario: A multi-segment relative root

- **GIVEN** a watched docs root configured as `docs/guides` with no project
- **WHEN** `docs/guides/a.md` is deleted
- **THEN** the request names the system `docs-guides`, and the pass marks the document

#### Scenario: A root directory that is missing

- **WHEN** a docs root directory cannot be listed
- **THEN** the comparison requests no pass, and no document is marked because of it

#### Scenario: A source indexed once

- **GIVEN** a docs source with watching disabled
- **WHEN** one of its files is deleted
- **THEN** no marking pass is requested and the document stays unmarked

### Requirement: A doc source repeats a staleness request that may not have taken effect

A watching doc source SHALL send a refused staleness request again at its next comparison, and SHALL follow an accepted request with one more 30 minutes later, since acceptance does not say whether the pass succeeded. An idle root SHALL cause no request beyond that follow-up.

#### Scenario: A refused request is sent again

- **WHEN** the staleness service refuses a root's request
- **THEN** the source sends it again at the next comparison

#### Scenario: A pass that failed after it was accepted

- **WHEN** a root's request is accepted and nothing else changes under the root
- **THEN** exactly one more request is sent for it, 30 minutes later
