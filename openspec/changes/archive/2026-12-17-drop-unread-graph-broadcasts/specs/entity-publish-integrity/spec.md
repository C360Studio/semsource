# Spec delta: entity-publish-integrity

## ADDED Requirements

### Requirement: The ingest transport stream captures only what graph-ingest consumes

The ingest transport stream SHALL capture `graph.ingest.entity` and no other subject, so an unconsumed message on it is
always an entity graph-ingest has not applied. A live stream that captures more SHALL be narrowed at start without
losing an unapplied entity.

#### Scenario: Only consumed subjects are captured

- **WHEN** the ingest transport stream configuration is resolved
- **THEN** its only subject is `graph.ingest.entity`

#### Scenario: A stream that captured more subjects is narrowed in place

- **GIVEN** a live ingest transport stream that also captures `graph.ingest.batch`, `graph.ingest.manifest`,
  `graph.ingest.status` and `graph.ingest.predicates`, and holds an entity graph-ingest has not applied
- **WHEN** SemSource starts on it
- **THEN** the stream captures only `graph.ingest.entity`
- **AND** graph-ingest applies that entity
