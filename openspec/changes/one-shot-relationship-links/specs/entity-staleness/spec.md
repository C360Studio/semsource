# Delta: entity-staleness

## ADDED Requirements

### Requirement: A links-only lifecycle request links without judging

A `links_only` request SHALL carry only an org; a reason or any scope refuses it. Its pass SHALL make no marker
decision and SHALL run the doc linker. A pass failing only on an index behind SHALL run again every 30 seconds,
without holding the queue, until one succeeds, which ends it, or 30 minutes after arrival, when it SHALL be logged
and degrade health.

#### Scenario: A links-only pass leaves markers alone

- **GIVEN** an owner whose file is missing on disk, an entity marked `path_missing`, and a passage mentioning a live
  function
- **WHEN** a links-only request runs
- **THEN** no marker is added or cleared, and the passage links to that function

#### Scenario: A links-only request with scope or a reason is refused

- **WHEN** a links-only request carries a reason, systems, a root path, an absent set, an owner or deleted paths
- **THEN** the reply is an error and no pass is queued

#### Scenario: A links-only pass waits for the index

- **GIVEN** the graph index is behind the revision the linker asks for
- **WHEN** a links-only pass fails for that reason alone
- **THEN** it runs again 30 seconds later without holding the queue, and links once the index has caught up

#### Scenario: A success ends the request

- **WHEN** a links-only pass succeeds and unrelated entities are written afterwards
- **THEN** the request runs no further pass

#### Scenario: A pass still failing at the end is visible

- **WHEN** a links-only pass still fails on an index behind 30 minutes after the request arrived
- **THEN** the service logs a WARN and its health is degraded until a pass succeeds

#### Scenario: Stop drops a waiting retry

- **WHEN** the service is stopped while a links-only request waits to run again
- **THEN** no further pass runs
