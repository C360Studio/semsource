# Delta: code-call-graph

## ADDED Requirements

### Requirement: A Go path indexed once re-links when another path indexes after its walk began

A Go path with neither watching nor `index_interval` SHALL, once another path under its authority installs its first
declaration view after this path's last walk began, walk its checkout again and republish, reconciled, each file
whose resolved calls changed. If its file set or any file's content differs from its seed's, it SHALL publish nothing.

#### Scenario: Parallel one-shot seeds link both ways

- **GIVEN** semengine and semsource are added with `watch: false` and no `index_interval`, and both walks begin
  before either view installs
- **WHEN** both seeds complete
- **THEN** semsource's `buildBodyResolver` has a `calls` edge to semengine's admitted `NewBodyResolver`, and the
  `external:` target its seed published for that call is gone

#### Scenario: A changed snapshot is not re-linked

- **GIVEN** a one-shot consumer has seeded, and a file in its checkout is then edited, added or deleted
- **WHEN** a peer installs its first view
- **THEN** the consumer publishes nothing and keeps its seed's call targets

#### Scenario: A watched source waits for its sweep

- **WHEN** a peer installs its first view while a watched consumer is running
- **THEN** the consumer does not walk again until its next sweep
