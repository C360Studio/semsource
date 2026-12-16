# versioned-source-supersession Specification

## Purpose
Versioned source is **retained and related, never deleted** (ADR-0008). Each
version of a code symbol coexists as a distinct subgraph, carrying version + source
identity triples; the `supersession` component deterministically corresponds "the
same logical symbol across versions" (version-independent identity, tier-0, no
model). `code_changes` compares two versions at query time. A pass that runs only
when requested on `graph.supersession.run` emits directional supersession lineage
edges with a changed/unchanged body-hash marker. Being superseded is a negative
ranking signal; no version is guaranteed to rank first (#756).
Everything stays retained and queryable. All of it
is additive and retention-safe — reads via graph.query.prefix, appends lineage via
the entity-publish path, and never retracts or overwrites.

## Requirements
### Requirement: Version and source identity on code entities
Code entities SHALL carry a version-independent source identity, and — when a version is configured —
the version, as triples, because neither is recoverable from the folded and length-capped `system`
segment of the entity ID.

#### Scenario: Entity indexed at a version
- **WHEN** a code entity is indexed from a source configured with project `semstreams` and version `v1.9.0`
- **THEN** the entity carries a source-identity triple with value `semstreams` and a version triple with value `v1.9.0`

#### Scenario: Entity indexed without a version (backward compatible)
- **WHEN** a code entity is indexed from a source with no version configured
- **THEN** the entity carries no version triple and its other triples are byte-identical to prior behavior

### Requirement: Deterministic cross-version correspondence
The system SHALL identify corresponding code entities across versions of the same source by matching
version-independent facts — source identity, path, name, type, and package — and the entity ID apart from its
system segment. An entity ID shortened for length is matched as it would be shortened at the other version. It
MUST NOT derive the source or the version from the system segment, which is folded and length-capped.

#### Scenario: Same symbol across two versions corresponds
- **WHEN** function `Run` at `pkg/run.go` exists under source `semstreams` at both `v1.9.0` and `v1.10.0`
- **THEN** the two entities are recognized as corresponding (the same logical symbol across versions)

#### Scenario: Same path and name across different sources do not correspond
- **WHEN** two sources `alpha` and `beta` each have a function `Run` at `pkg/run.go`
- **THEN** the two entities are NOT corresponded, because grouping is scoped to a single source identity

#### Scenario: Same-named methods of two types do not correspond
- **WHEN** `A.Get` and `B.Get` are in one file at `v1.9.0` and `v1.10.0`
- **THEN** `A.Get` corresponds only to `A.Get` and `B.Get` only to `B.Get`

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

### Requirement: Changed-versus-unchanged classification
A supersession relationship SHALL record whether the symbol changed, determined by comparing the
corresponding entities' verbatim-body hash (`code:<sha>`).

#### Scenario: Body differs marks the relationship changed
- **WHEN** corresponding entities across two versions have different body hashes
- **THEN** the supersession relationship is classified as changed

#### Scenario: Body identical marks the relationship unchanged
- **WHEN** corresponding entities across two versions have identical body hashes
- **THEN** the supersession relationship is classified as unchanged

### Requirement: Retention-safe supersession
The supersession pass SHALL NOT retract, delete, or overwrite any existing entity or triple; superseded
versions remain fully queryable.

#### Scenario: Superseded version survives the pass
- **WHEN** `v1.10.0` supersedes `v1.9.0`
- **THEN** the `v1.9.0` entities and all their triples remain present and queryable after the pass completes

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
- **THEN** `code_changes` compares that version pair without any pass, and supersession edges are written only by a
  requested pass

### Requirement: Non-semver ordering is restart-stable

Cross-version ordering for non-semver versions SHALL derive from a stable, source-anchored input
(never a predicate rewritten on restart or re-ingest), so supersession direction cannot invert or
become cyclic across restarts.

#### Scenario: Restart preserves lineage direction

- **WHEN** the stack restarts and re-ingests two non-semver versions
- **THEN** the supersedes/superseded_by direction between them is unchanged
