## MODIFIED Requirements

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
