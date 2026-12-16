## MODIFIED Requirements

### Requirement: Supersession edges
When a supersession pass is requested on `graph.supersession.run`, the system SHALL emit, for corresponding
entities whose versions are adjacent and comparable, a directional relationship in which the newer supersedes the
older, without removing any entity or triple. The default composition SHALL NOT run the pass by itself. Known limits (#756):
submodule pins are ordered by the text of their commit SHA, and a relationship that skips a version is never
removed.

#### Scenario: Registering two versions alone writes no edge
- **WHEN** `Run` is indexed at `v1.9.0` and `v1.10.0` in the default composition and no pass is requested
- **THEN** neither entity carries a supersession relationship

#### Scenario: Newer version supersedes older
- **WHEN** a pass is requested, `Run` corresponds between `v1.9.0` and `v1.10.0`, and `v1.10.0` is the newer version
- **THEN** the newer entity carries a supersession relationship referencing the older entity ID, and the older carries the inverse relationship

#### Scenario: A version registered later leaves the skipping edge (known limit)
- **WHEN** a pass has linked `v1.2.0` to `v1.0.0`, `v1.1.0` is then registered, and a second pass is requested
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
Retrieval SHALL down-rank entities that carry a supersession-superseded relationship, as a bounded reordering
only: it SHALL NOT remove, retract, or hide any historical entity or triple. The current version is not
guaranteed to rank first (#756): without a requested pass no version is demoted, and with three or more versions
a demoted one can still be listed first.

#### Scenario: Current version ranks above its historical version
- **WHEN** a symbol exists at exactly `v1.9.0` and `v1.10.0`, a requested pass has recorded that `v1.10.0`
  supersedes `v1.9.0`, and the two are adjacent in the resolved order and otherwise score alike
- **THEN** the `v1.10.0` entity (which carries no superseded relationship) ranks above the `v1.9.0`
  entity (which is superseded) for a query matching the symbol

#### Scenario: Demoted historical version stays retained and queryable
- **WHEN** the `v1.9.0` entity is demoted as historical
- **THEN** it and all its triples remain present and returnable by graph queries — the demotion lowers
  its rank without excluding it

#### Scenario: A version-independent entity is not demoted
- **WHEN** an entity carries no superseded relationship (it is the newest, or the only, version of its
  symbol)
- **THEN** it is not demoted and ranks at its normal salience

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
- **THEN** `code_changes` answers for that version pair without any pass, and a requested pass links
  corresponding entities only when their versions are adjacent in the group and comparable under the ordering rules.
