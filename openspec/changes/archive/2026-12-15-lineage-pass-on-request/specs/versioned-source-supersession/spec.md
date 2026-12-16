## MODIFIED Requirements

### Requirement: Supersession edges
When a supersession pass is requested on `graph.supersession.run`, the system SHALL link each adjacent, comparable
pair of entities in the correspondence groups that pass listed, the newer superseding the older, without removing
any entity or triple. The default composition SHALL NOT run the pass by itself. Known limits (#756): a listing can
miss a version (#497), submodule pins are ordered by the text of their commit SHA, and a wrong link is never removed.

#### Scenario: Registering two versions alone writes no edge
- **WHEN** `Run` is indexed at `v1.9.0` and `v1.10.0` in the default composition and no pass is requested
- **THEN** neither entity carries a supersession relationship

#### Scenario: Newer version supersedes older
- **WHEN** a requested pass lists `Run` at `v1.9.0` and `v1.10.0` and at no other version
- **THEN** the newer entity carries a supersession relationship referencing the older entity ID, and the older carries the inverse relationship

#### Scenario: A version registered later leaves the skipping edge (known limit)
- **WHEN** a pass has linked `v1.2.0` to `v1.0.0`, `v1.1.0` is then registered, and a second pass lists all three
- **THEN** the edges through `v1.1.0` are added and the edge from `v1.2.0` to `v1.0.0` remains

#### Scenario: New symbol has no predecessor
- **WHEN** a symbol exists only in the newer version, with no corresponding entity in any older version
- **THEN** no supersession edge is emitted for it

#### Scenario: Re-running the pass is idempotent
- **WHEN** the supersession pass runs again over an unchanged graph
- **THEN** no duplicate edges are created and no existing entities or triples are removed

#### Scenario: Versions with no total order coexist without an edge
- **WHEN** two corresponding entities carry versions of which only one is valid semver, or semver versions that are equal
- **THEN** no supersession edge is emitted and both entities remain queryable

### Requirement: Historical version demotion
The supersession-superseded relationship SHALL be a negative ranking signal and never a filter: it SHALL NOT remove,
retract, or hide any historical entity or triple. No version of a symbol is guaranteed to rank first, with or
without a requested pass (#756).

#### Scenario: Superseded is a negative ranking signal
- **WHEN** a requested pass has recorded that `v1.10.0` of a symbol supersedes `v1.9.0`
- **THEN** the relationship on the `v1.9.0` entity has a negative ranking weight, and which version is listed first
  is not guaranteed

#### Scenario: Historical version stays retained and queryable
- **WHEN** the `v1.9.0` entity carries the superseded relationship
- **THEN** it and all its triples remain present and returnable by graph queries

#### Scenario: An entity without the relationship gets no penalty from it
- **WHEN** an entity carries no superseded relationship
- **THEN** supersession does not change its ranking

### Requirement: Version is declarable on every registration surface

Every source-registration surface SHALL accept an explicit version declaration (config file
entries, `add_source`, expanded repo/branch sources) (with a ref-derived default for
branch/tag-expanded sources where design so decides), so the existing version-triple emission —
gated on a non-empty version — is reachable by real deployments.

#### Scenario: add_source with a version

- **WHEN** a source is registered via `add_source` with a version argument and ingested
- **THEN** its code entities carry `code.artifact.project` and `code.artifact.version` triples

#### Scenario: End-to-end supersession reachability

- **WHEN** two versions of the same project are registered with distinct versions
- **THEN** `code_changes` compares that version pair without any pass, within its known limits (#761), and
  supersession edges are written only by a requested pass
