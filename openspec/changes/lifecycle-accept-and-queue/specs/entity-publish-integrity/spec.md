## ADDED Requirements

### Requirement: A stop flush leaves the shared stop deadline to later components

When the entity publisher is stopped, its flush of buffered entities SHALL end no later than half the time left on the stop context. Entities it could not deliver in that window SHALL be counted as undelivered and reported as the publisher's existing failure, never dropped silently.

#### Scenario: GRAPH refuses writes during a stop

- **WHEN** the publisher is stopped with buffered entities and every publish is refused
- **THEN** Stop returns within half of its stop context's remaining time
- **AND** its error names the number of undelivered entities
