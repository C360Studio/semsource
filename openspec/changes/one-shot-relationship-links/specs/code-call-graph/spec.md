# Delta: code-call-graph

## ADDED Requirements

### Requirement: A Go path indexed once re-links when another path's first view arrives after its peer read

A Go path with neither watching nor `index_interval` SHALL coalesce first view installs by other paths that its
last peer read missed, including installs during its seed, into one more walk that republishes, reconciled, each
file whose resolved calls changed. A lone path SHALL complete in one walk. If the seed's resolution inputs cannot be
shown unchanged, it SHALL publish nothing and keep its view.

#### Scenario: Parallel one-shot seeds link both ways

- **GIVEN** semengine and semsource are added as separate sources with `watch: false` and no `index_interval`, and
  both walks begin before either view installs
- **WHEN** both seeds complete, in either order
- **THEN** semsource's `buildBodyResolver` has a `calls` edge to semengine's admitted `NewBodyResolver`, and the
  `external:` target its seed published for that call is gone

#### Scenario: Sibling paths of one frozen source link to each other

- **WHEN** one frozen AST source indexes the consumer and semengine as two watch paths, walked in sequence or
  overlapping
- **THEN** the consumer's call links to semengine's admitted ID

#### Scenario: A lone frozen path walks once

- **WHEN** a frozen source with one Go path seeds and no other path installs a view
- **THEN** it walks its checkout exactly once

#### Scenario: A changed snapshot is not re-linked

- **GIVEN** a one-shot consumer has seeded, and then a `.go` file is edited, added or deleted, or only its `go.mod`
  changes (a covering `replace` removed)
- **WHEN** a peer installs its first view
- **THEN** the consumer publishes nothing, keeps its seed's call targets and its view, and logs a WARN

#### Scenario: A watched source waits for its sweep

- **WHEN** a peer installs its first view while a watched consumer is running
- **THEN** the consumer does not walk again until its next sweep
