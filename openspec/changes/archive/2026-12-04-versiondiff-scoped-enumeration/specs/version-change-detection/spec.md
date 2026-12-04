## ADDED Requirements

### Requirement: Version diff reads only the requested versions and names the versions to try

A version diff SHALL list each distinct pattern of the version-scoped systems of
`project` at `from` and `to`, within the configured prefix, once, under one
`max_entities` budget. On a miss the note SHALL name the missing input and the
configured versions to try (scenarios); these come from the source's `version`
setting, never veto a diff, and git tags and commit IDs have no automatic meaning.

#### Scenario: A diff lists only the two versions it compares

- **GIVEN** a graph holding versions `v1` and `v2` of project `p` and entities of other sources
- **WHEN** a version diff is requested for `p`, `v1`, `v2`
- **THEN** the entity listings name only the systems of `p` at `v1` and at `v2`, and the
  counts are those of the two versions alone

#### Scenario: Versions with the same system are listed once

- **GIVEN** project `p` at version `v1.0`, whose system equals that of `v1-0`
- **WHEN** a version diff is requested for `p`, `v1.0`, `v1-0`
- **THEN** that system is listed once and no entity ID enters the diff twice

#### Scenario: The listings share one budget and say when it ran out

- **GIVEN** `max_entities` smaller than the entities of `from` and `to` together
- **WHEN** a version diff is requested
- **THEN** the listings together return no more than `max_entities` entities and the note
  says the enumeration hit `max_entities`

#### Scenario: An unknown project costs at most two scoped listings

- **GIVEN** a project with no indexed entities at `from` or `to`, whose two systems differ
- **WHEN** a version diff is requested
- **THEN** at most two scoped listings run and no exact read is made

#### Scenario: A miss on a known project names its configured versions

- **GIVEN** ast-source watch paths declaring project `a` at versions `v2` and `v1`
- **WHEN** a version diff is requested for `a`, `v1`, `v9`
- **THEN** the answer has no changes and its note names `v9` as missing, lists `v1, v2`
  in that order, and says the values come from the source's `version` setting and that
  git tags and commit IDs have no automatic meaning here

#### Scenario: A miss on an unrecognised project names the configured projects

- **GIVEN** ast-source watch paths declaring project `a` at version `v1`
- **WHEN** a version diff is requested for `semengine`, `v0.1.0-alpha.8`, `v0.1.0-alpha.9`
- **THEN** the note names `semengine` as unrecognised and names `a` as the configured
  project with versions

#### Scenario: A miss with no configured versions says so

- **GIVEN** no ast-source watch path declares a version
- **WHEN** a version diff is requested
- **THEN** the note says no source declares a version

#### Scenario: The configured list never vetoes a diff

- **GIVEN** retained entities of project `r` at `v1` and `v2`, and no watch path declaring `r`
- **WHEN** a version diff is requested for `r`, `v1`, `v2`
- **THEN** the diff is computed over the retained entities
