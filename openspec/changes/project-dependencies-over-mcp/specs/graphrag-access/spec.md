## ADDED Requirements

### Requirement: A project's declared dependencies are listed on request

`graph_search` SHALL accept `dependencies_of`, a project's name, manifest path or full ID, instead of `query`; both or
neither SHALL be a tool error. It SHALL return every current project that exactly matches, in any indexed repository,
with its repository, manifest path and the dependencies its stored edges name, each with its stored version and scope.
A manifest without a project SHALL list what it declares. Nothing SHALL be searched or ranked.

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

#### Scenario: A script that stands for no project

- **GIVEN** `common.gradle` declares `xmlunit:xmlunit:1.6`
- **WHEN** `dependencies_of` is `common.gradle`
- **THEN** that file returns with `xmlunit:xmlunit`

#### Scenario: Both arguments are sent

- **WHEN** `graph_search` is called with `query` and `dependencies_of`
- **THEN** the result has `isError: true` and its text says to send one of them

### Requirement: A dependency list says what it leaves out

Each listed project SHALL carry the total of its direct dependencies and how many are shown, and the count of Go
indirect ones, which SHALL NOT be listed. A reply SHALL show at most 10 projects and 100 dependencies and state how many
projects matched. It SHALL say once per manifest kind what that kind's reader does not record, and count dependencies it
could not read. A failed read of the list SHALL be a tool error.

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

When nothing matches `dependencies_of`, the result SHALL list no project and say that no indexed project has that name,
with up to 5 names that contain it, and that a miss is final only once ingest is ready. A project with no stored
dependency SHALL be returned with a total of 0 and a note saying so. A project or dependency marked stale, or a Maven
module entry standing in for its own project, SHALL NOT be returned.

#### Scenario: A name nothing has

- **GIVEN** an indexed project named `sensorhub-core` and none named `sensorhub`
- **WHEN** `dependencies_of` is `sensorhub`
- **THEN** no project returns, and the note says none has that name and suggests `sensorhub-core`

#### Scenario: A project with no dependencies

- **GIVEN** a `go.mod` with no requirement
- **WHEN** its module is asked for
- **THEN** the project returns with `total` 0 and a note that its `go.mod` declares none

#### Scenario: A Maven module is not an empty project

- **GIVEN** a parent `pom.xml` listing `<module>api</module>`, and `api/pom.xml` with artifact `api` and one dependency
- **WHEN** `dependencies_of` is `api`
- **THEN** one project returns, with that dependency

#### Scenario: A removed dependency is not listed

- **GIVEN** a dependency marked stale because its manifest no longer declares it
- **WHEN** its project is asked for
- **THEN** it is not listed
