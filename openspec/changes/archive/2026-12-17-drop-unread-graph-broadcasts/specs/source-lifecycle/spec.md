# Spec delta: source-lifecycle

## ADDED Requirements

### Requirement: A registration reply names a status subject that answers

The `status_subject` in a source-add reply and in a source handle SHALL be a NATS subject that answers a request with
SemSource's current ingestion status.

#### Scenario: A caller polls the subject it was given

- **GIVEN** a caller added a source and received `status_subject`
- **WHEN** it sends a NATS request to that subject
- **THEN** it receives the current status, including `phase` and the per-source entries
