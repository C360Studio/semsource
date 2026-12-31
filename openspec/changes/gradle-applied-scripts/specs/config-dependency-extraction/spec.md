## MODIFIED Requirements

### Requirement: Gradle dependencies are read under any configuration in a dependencies block

The config-file source SHALL read each external dependency that a `*.gradle` file other than `settings.gradle` declares
inside a `dependencies` block, under any configuration name, which it keeps, in string, parenthesised,
`platform`/`enforcedPlatform` and map notation. A version that is absent or not a literal SHALL yield no version. Lines
outside every such block, or inside its `constraints`, MUST NOT yield a dependency. A Gradle script not named `build.gradle` MUST
NOT yield a project.

#### Scenario: A project-defined configuration is kept

- **GIVEN** a `build.gradle` whose `dependencies` block holds `embeddedApi 'org.apache.lucene:lucene-analyzers-common:8.11.2'`
- **WHEN** it is ingested
- **THEN** a `config.dependency` entity `org.apache.lucene:lucene-analyzers-common` carries configuration `embeddedApi` and version `8.11.2`

#### Scenario: A computed version gives a dependency without a version

- **GIVEN** a `dependencies` block holding `embeddedImpl 'com.vaadin:vaadin-server:' + vaadinVersion` and `implementation "io.acme:core:$coreVersion"`
- **WHEN** it is ingested
- **THEN** `com.vaadin:vaadin-server` (configuration `embeddedImpl`) and `io.acme:core` (configuration `implementation`) each exist with no version fact

#### Scenario: Other notations are read

- **GIVEN** a `dependencies` block holding `implementation("com.google.guava:guava:32.1.3-jre")`, `implementation platform('org.springframework.boot:spring-boot-dependencies:3.2.0')` and `testImplementation group: 'commons-io', name: 'commons-io', version: '2.15.1'`
- **WHEN** it is ingested
- **THEN** all three dependencies exist with those versions and configurations

#### Scenario: Coordinate-shaped strings outside a dependencies block are not dependencies

- **GIVEN** a `build.gradle` with `connection 'scm:git:git://github.com/acme/app.git'` in a pom block and `implementation 'org.slf4j:slf4j-api:2.0.9'` inside `dependencies { constraints { } }`
- **WHEN** it is ingested
- **THEN** neither yields a `config.dependency` entity

#### Scenario: Dependencies of an applied script reach the graph

- **GIVEN** a `build.gradle` with `apply from: 'common.gradle'`, and a `common.gradle` declaring `testImplementation 'xmlunit:xmlunit:1.6'` inside `subprojects { dependencies { } }`
- **WHEN** the source is ingested
- **THEN** a `config.dependency` entity `xmlunit:xmlunit` exists with version `1.6`, configuration `testImplementation` and the path of `common.gradle`
- **AND** the `config.manifest` entity titled `common.gradle` declares it, no `config.project` entity exists for that file, and the `build.gradle` project does not require it

#### Scenario: Settings are not a script

- **GIVEN** a `settings.gradle` whose `buildscript` block declares `classpath 'org.acme:settings-plugin:1.0'`
- **WHEN** the source is ingested
- **THEN** it yields no entity

#### Scenario: A watched script edit is seen

- **GIVEN** a watched source holding `common.gradle`
- **WHEN** it is saved with a dependency added
- **THEN** a `config.dependency` entity exists for it, with the ID a fresh ingest gives

#### Scenario: A file the reader cannot finish is no evidence

- **GIVEN** a `common.gradle` already ingested with `junit:junit`
- **WHEN** it is saved with a line longer than the reader accepts above that declaration
- **THEN** the parse fails and `junit:junit` is not marked `declaration_removed`
