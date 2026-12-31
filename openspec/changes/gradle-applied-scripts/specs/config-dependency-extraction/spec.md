## ADDED Requirements

### Requirement: Gradle scripts under any name are read

The config-file source SHALL read every `*.gradle` file except `settings.gradle` by the rules it applies to
`build.gradle`. A script not named `build.gradle` SHALL yield one `config.project` entity of its own, titled with its
file name, holding the `requires` edges to what that file declares, and MUST NOT carry a project artifact name. The
source MUST NOT attribute a script's dependencies to another file's project.

#### Scenario: Dependencies of an applied script reach the graph

- **GIVEN** a `build.gradle` with `apply from: 'common.gradle'`, and a `common.gradle` declaring `testImplementation 'xmlunit:xmlunit:1.6'` inside `subprojects { dependencies { } }`
- **WHEN** the source is ingested
- **THEN** a `config.dependency` entity `xmlunit:xmlunit` exists with version `1.6` and configuration `testImplementation`
- **AND** the project entity titled `common.gradle` requires it, and the `build.gradle` project does not

#### Scenario: A module's build file named after the module

- **GIVEN** `spring-core/spring-core.gradle` declaring `api("org.jspecify:jspecify")`
- **WHEN** the source is ingested
- **THEN** the project entity titled `spring-core.gradle` requires `org.jspecify:jspecify`

#### Scenario: Settings are not a script

- **GIVEN** a `settings.gradle` whose `buildscript` block declares `classpath 'org.acme:settings-plugin:1.0'`
- **WHEN** the source is ingested
- **THEN** it yields no entity

#### Scenario: A watched script edit is seen

- **GIVEN** a watched source holding `common.gradle`
- **WHEN** `common.gradle` is saved with a dependency added
- **THEN** a `config.dependency` entity exists for it, with the ID a fresh ingest gives

### Requirement: A Gradle file that cannot be read whole fails its parse

The config-file source SHALL fail a Gradle file's parse, and publish nothing for it, when a block or comment is still
open at the end of the file, when a closing brace matches no open block, or when a line cannot be read. It MUST NOT
publish the shorter list, which would mark live dependencies `declaration_removed`.

#### Scenario: A half-finished edit removes nothing

- **GIVEN** a `common.gradle` already ingested with `junit:junit` and `xmlunit:xmlunit`
- **WHEN** it is saved with a `/*` that is never closed above both lines
- **THEN** the parse fails with a warning naming the file, and neither dependency is marked `declaration_removed`
