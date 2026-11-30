## MODIFIED Requirements

### Requirement: A stop flush leaves the shared stop deadline to later components

When the entity publisher is stopped with a context that carries a flush cutoff, its flush of buffered entities SHALL end no later than that cutoff, or at once if the cutoff has passed; with no cutoff, no later than the context's deadline. The composition root SHALL give every publisher the same cutoff, ahead of the stop deadline. Entities it could not deliver in that window SHALL be counted as undelivered and reported as the publisher's existing failure, never dropped silently.

#### Scenario: GRAPH refuses writes during a stop

- **WHEN** the publisher is stopped with buffered entities and every publish is refused
- **THEN** Stop returns no later than its flush cutoff
- **AND** its error names the number of undelivered entities

#### Scenario: Several publishers share one cutoff

- **WHEN** several publishers holding buffered entities are stopped one after another under one stop context with a flush cutoff, and every publish is refused
- **THEN** the last of them returns no later than that cutoff
- **AND** the time between the cutoff and the stop deadline is left to the components stopped afterwards

## ADDED Requirements

### Requirement: A cancelled producer stops publishing

A source's seed, reindex, and container publish loops SHALL stop at the next entity once their context is cancelled, and a `Send` waiting for buffer space SHALL return when its context ends. A `Send` refused because its context ended SHALL NOT be counted as a drop. A source's Stop SHALL stop its publisher even when an earlier stop step failed or the stop context has ended.

#### Scenario: Stop during a seed while GRAPH refuses writes

- **WHEN** a source is stopped while its seed is publishing and its publisher's buffer is full
- **THEN** the seed ends without waiting out the send timeout
- **AND** the source's publisher is stopped and reports its undelivered entities

### Requirement: A stop reports only what its own settlement lost

The publisher's Stop SHALL fail only for entities lost after that Stop began. Entities lost earlier SHALL remain counted in the publisher's lifetime totals.

#### Scenario: A publisher that lost an entity earlier stops cleanly

- **WHEN** a publisher dropped an entity before Stop and everything it holds at Stop is delivered
- **THEN** Stop returns no error
- **AND** the lifetime lost count still includes the earlier drop
