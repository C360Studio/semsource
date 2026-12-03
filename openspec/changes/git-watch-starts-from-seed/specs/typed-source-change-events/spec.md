## ADDED Requirements

### Requirement: A git source's watch starts from the commit its seed published

A watched git source SHALL start polling from the HEAD its last successful ingest published, so a commit that lands after that ingest and before the watch starts produces a change event on the first poll. Starting the watch of a source that has been ingested MUST NOT contact its remote; a remote that cannot be reached at that moment SHALL be an ordinary failed poll, counted and retried, with the poll loop running.

#### Scenario: A commit made between the seed and the watch start is published

- **GIVEN** a git source whose ingest published commit A
- **WHEN** commit B is made on its branch, locally for a path source or on the remote for a URL source, before its watch starts
- **THEN** the first change event after the watch starts carries B's commit entity state

#### Scenario: A remote unreachable at watch start leaves a running poll loop

- **GIVEN** a URL-only git source whose ingest succeeded, and whose remote is then removed
- **WHEN** its watch starts
- **THEN** the watch starts without error and each poll adds one to the source's error count
- **AND** once the remote is restored and a commit is pushed to it, a change event carries that commit's entity state
