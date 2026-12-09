# Delta: entity-staleness

## ADDED Requirements

### Requirement: A links-only lifecycle request links without judging

A request with `links_only` SHALL carry an org and a reason and no systems, root path, absent set, owner or deleted
paths, or be refused. Its pass SHALL mark and clear nothing and SHALL run the doc linker. A pass that fails only
because the index is behind SHALL be queued again 30 seconds later, until one succeeds or 30 minutes have passed.

#### Scenario: A links-only pass leaves markers alone

- **GIVEN** an owner whose file is missing on disk, an entity marked `path_missing`, and a passage mentioning a live
  function
- **WHEN** a links-only request runs
- **THEN** no marker is added or cleared, and the passage links to that function

#### Scenario: A scoped links-only request is refused

- **WHEN** a links-only request names systems, a root path, an absent set, an owner or deleted paths
- **THEN** the reply is an error and no pass is queued

#### Scenario: A links-only pass waits for the index

- **GIVEN** the graph index is behind the revision the linker asks for
- **WHEN** a links-only pass fails for that reason alone
- **THEN** it is queued again 30 seconds later without holding the queue, and links once the index has caught up

#### Scenario: Stop drops a waiting re-queue

- **WHEN** the service is stopped while a links-only request waits to be queued again
- **THEN** no further pass runs
