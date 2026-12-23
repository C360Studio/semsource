# config-dependency-extraction Specification

## Purpose
Which dependency declarations the config-file source reads from a manifest as written, without
evaluating the build. Gradle declarations are read line by line inside `dependencies` blocks
(`handler/cfgfile/parsers.go`, `ParseGradle`); a computed version is left out, never resolved.
## Requirements
### Requirement: Gradle dependencies are read under any configuration in a dependencies block

The config-file source SHALL read each external dependency a `build.gradle` declares inside a `dependencies` block,
under whatever configuration name declares it, in string, parenthesised, `platform`/`enforcedPlatform` and map
notation, and SHALL keep that name as the dependency's configuration. A version that is absent or not a literal SHALL
yield the dependency without a version. Lines outside every `dependencies` block, and inside its `constraints` block,
MUST NOT yield a dependency.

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

