## ADDED Requirements

### Requirement: Version diff reads only the requested versions and names the registered ones

A version diff SHALL enumerate only entities whose system segment is the version-scoped
system of `project` at `from` or at `to`, within the configured enumeration prefix. When
either version has no entities, the answer SHALL carry `registered_versions`, every
`{project, version}` the running ast-source configuration declares, and a note saying
versions come from a source's `version` field, not git tags or commits.

#### Scenario: A diff lists only the two versions it compares

- **GIVEN** a graph holding versions `v1` and `v2` of project `p` and entities of other sources
- **WHEN** a version diff is requested for `p`, `v1`, `v2`
- **THEN** the entity listings name only the systems of `p` at `v1` and at `v2`, and the
  counts are those of the two versions alone

#### Scenario: An unknown version names the registered ones

- **GIVEN** ast-source watch paths declaring project `a` at versions `v1` and `v2`
- **WHEN** a version diff is requested for `a`, `v1`, `v9`
- **THEN** the answer has no changes, a note naming `v9` as missing and saying versions
  come from a source's `version` field, and `registered_versions` listing `a` at `v1`
  and at `v2`

#### Scenario: A diff answer carries no registered versions

- **WHEN** both `from` and `to` have entities for the project
- **THEN** the answer carries no `registered_versions` field
