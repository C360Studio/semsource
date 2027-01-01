## ADDED Requirements

### Requirement: A project's declared dependencies are listed on request

`graph_search` SHALL accept exactly one nonblank `query` or `dependencies_of`, otherwise return a tool error. `dependencies_of` SHALL list exact project matches across indexed repositories by name, relative manifest path or full project ID, subject to the reply limits. Each project SHALL include its ID, repository, path and direct dependencies from its stored edges with names and any stored versions and scopes. This mode SHALL bypass ranking.

#### Scenario: A Gradle project's dependencies

- **GIVEN** `h2/build.gradle` declares `com.h2database:h2-mvstore:1.4.200` under `implementation`
- **WHEN** `graph_search` is called with `{"dependencies_of": "h2"}`
- **THEN** one project returns with its repository, `declared_in` `h2/build.gradle`, and that dependency with version
  `1.4.200` and scope `implementation`

#### Scenario: Each manifest kind answers

- **GIVEN** a `go.mod`, a `package.json` and a `pom.xml`, each declaring one direct dependency
- **WHEN** each project is asked for by the last part of its name
- **THEN** each returns its one dependency

#### Scenario: Two repositories have the project

- **GIVEN** two repositories each hold a project named `core`
- **WHEN** `dependencies_of` is `core`
- **THEN** both return, each with its own repository, path and dependencies

#### Scenario: A file without a project

- **WHEN** an agent asks for a standalone `common.gradle` or Dockerfile
- **THEN** no project is returned

#### Scenario: Incomplete input

- **WHEN** a project listing still has a cursor at the read limit or a batch omits a required dependency
- **THEN** the tool returns an error without a list or totals

#### Scenario: Both arguments are sent

- **WHEN** `graph_search` is called with `query` and `dependencies_of`
- **THEN** the result has `isError: true` and its text says to send one of them

### Requirement: A dependency list says what it leaves out

The reply SHALL count all matches, show at most 10 projects and 100 rows overall, give direct totals and shown counts per project, count Go indirect dependencies separately and omit their rows. It SHALL state reader limits once per kind. A failed or truncated input listing, failed batch, missing target or declared dependency without its project edge SHALL return a tool error without a list. A project edge its manifest does not declare SHALL be left out.

#### Scenario: A long list is cut

- **GIVEN** a `package.json` declaring 130 dependencies
- **WHEN** its package is asked for
- **THEN** 100 are listed, with `total` 130 and `shown` 100

#### Scenario: Indirect Go dependencies are counted

- **GIVEN** a `go.mod` with 2 direct and 3 indirect requirements
- **WHEN** its module is asked for
- **THEN** the 2 are listed, `total` is 2 and `indirect` is 3

#### Scenario: A Gradle list does not claim to be whole

- **GIVEN** a `build.gradle` declaring `project(':core')` and `com.google.guava:guava:33.0.0-jre`
- **WHEN** its project is asked for
- **THEN** guava is listed, and the note says other modules of the build, version-catalog entries and applied scripts
  are not

#### Scenario: The list cannot be read

- **WHEN** the listing of projects or the read of their dependencies fails
- **THEN** the result has `isError: true` and carries no list

### Requirement: An unknown project and an empty one answer differently

Every reply with results or a miss SHALL describe the indexed state read and warn that ingest may be incomplete. A miss SHALL return `projects: []` and say no match was found in that read. A project with no recorded direct dependencies SHALL return `total: 0` and say none were recorded. Stale projects, Maven module placeholders and files without projects SHALL NOT be listed.

#### Scenario: A name nothing has

- **GIVEN** an indexed project named `sensorhub-core` and none named `sensorhub`
- **WHEN** `dependencies_of` is `sensorhub`
- **THEN** no project returns and the note says this read found no match

#### Scenario: A project with no dependencies

- **GIVEN** a `go.mod` with no requirement
- **WHEN** its module is asked for
- **THEN** the project returns with `total` 0 and a note that no direct dependencies were recorded

#### Scenario: A Maven module is not an empty project

- **GIVEN** a parent `pom.xml` listing `<module>api</module>`, and `api/pom.xml` with artifact `api` and one dependency
- **WHEN** `dependencies_of` is `api`
- **THEN** one project returns, with that dependency

#### Scenario: A removed dependency is not listed

- **GIVEN** a `go.mod` read again after one of its requirements was removed, so neither its manifest nor its project
  names that dependency, whose entity is marked stale
- **WHEN** its project is asked for
- **THEN** it is not listed

#### Scenario: A dependency put back is listed

- **GIVEN** a dependency that its manifest and its project both name again, still marked stale until the next staleness pass
- **WHEN** its project is asked for
- **THEN** it is listed, and the result is not an error

#### Scenario: A source that is not watched lost its last dependency

- **GIVEN** a `watch: false` source whose `go.mod` no longer declares its only requirement, and a stored project that
  still has the old edge
- **WHEN** its module is asked for
- **THEN** the project returns with `total` 0, and the result is not an error
