## MODIFIED Requirements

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
