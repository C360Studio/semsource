# Spec delta: ingestion-readiness

## MODIFIED Requirements

### Requirement: A full ingest transport stream SHALL NOT stop SemSource from starting

SemSource SHALL start and serve its status, source and predicate surfaces whatever the state of the ingest transport
stream, so graph-ingest can drain it. SemSource SHALL NOT publish its status, source manifest or predicate schema to that
stream: they are answered on request, over NATS and HTTP. A refusing stream SHALL NOT produce a log line or status
saying those surfaces are failing or stale while they answer.

#### Scenario: Boot into a full stream stays up and drains

- **GIVEN** the ingest transport stream holds unconsumed entity messages up to its byte bound
- **WHEN** SemSource starts
- **THEN** the process keeps running and the status surface answers
- **AND** graph-ingest drains the stream
- **AND** no log line says that status, liveness, the source manifest or the predicate schema is failing

#### Scenario: Status, sources and predicates are answered, not broadcast

- **GIVEN** SemSource has started and every configured source has completed its initial seed with no loss
- **WHEN** a consumer requests the status, the configured sources and the predicate schema
- **THEN** each request is answered with the current facts and the status phase is `ready`
- **AND** nothing has been published on `graph.ingest.status`, `graph.ingest.manifest` or `graph.ingest.predicates`

#### Scenario: The served status stays current on a quiet system

- **GIVEN** every source has seeded and none is reporting
- **WHEN** the status refresh interval passes
- **THEN** the served status carries a later timestamp
