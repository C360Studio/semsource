# Gradle dependencies are read under any configuration in a dependencies block — tasks

## 0. Approval


## 1. Repro (each fails on main)

- [x] 1.1 `handler/cfgfile` `ParseGradle` table test, expected values hand-written: project configurations
  (`embeddedApi`, `testFixturesImplementation`, `vaadin`), `+ var` / `$var` / `${var}` / no version → empty version,
  parens, `platform`/`enforcedPlatform`, map notation with and without version, classifier and `@ext` unchanged,
  `project(':x')` and `files(...)` absent, `attributes 'K': v` and a pom `connection 'scm:git:...'` outside the block
  absent, `constraints { }` absent, `//` and `/* */` commented lines absent, `buildscript { dependencies { classpath } }`.
- [x] 1.2 Entity test: the OSH `sensorhub-datastore-h2` and `sensorhub-webui-core` dependency blocks give
  `embeddedApi` Lucene with `8.11.2` and versionless `embeddedImpl` Vaadin entities; IDs of already-read lines unchanged.
  The existing identity check (`version_free_identity_test.go`) gains the property-based variants: `"org.lwjgl:lwjgl:$lwjglVersion"`
  and `"org.lwjgl:lwjgl:$lwjglVersion:natives-linux"` stay two entities, as do `"...:${v}"` and `"...:${v}@zip"`, each
  with the ID its literal-version form has.

## 2. Implementation

- [x] 2.1 `ParseGradle` block scanner and line grammar (design D1, D2); `// spec:` citations on the new tests.
- [x] 2.2 File the Kotlin DSL and applied-script follow-up issues, unplaced, linked in the PR body.
- [x] 2.3 `openspec validate --all --strict`, `task lint` (exit code), `go test ./handler/cfgfile/...`,
  `go test -tags=integration ./handler/cfgfile/...`, `scripts/ateam test-spec --base origin/main`.

## 3. Review round 1 (REQUEST CHANGES at d9d619b; coordinator routing under the owner's real-world filter)

- [x] 3.1 Map notation reads only its own argument list, not a trailing closure or comment
  (`TestParseGradle_ReviewRound1Shapes/map_reads_only_its_arguments`).
- [x] 3.2 `components`, `modules` and `capabilities` closures declare nothing; control-flow blocks still count
  (`.../rule_closures_declare_nothing`, `TestIngestEntityStates_GradleRuleClosuresDeclareNothing`).
- [x] 3.3 A computed classifier after a literal version keeps the version, in GString, `+` and map forms
  (`.../computed_classifier_after_a_literal_version`, `TestIngestEntityStates_GradleComputedClassifierStaysItsOwnArtifact`).
- [x] 3.4 Symbolic group and name (`scala-xml_${scalaBinaryVersion}`) are kept as the base parser kept them
  (`.../symbolic_group_and_name_are_kept`).
- [x] 3.5 Disclose `${findProperty('x')}`, `versions['x']` concatenation and Elvis/ternary inside a coordinate.

## 4. Review round 2 (REQUEST CHANGES at eafc771; coordinator routing under the owner's real-world filter)

- [x] 4.1 Map arguments track nested parentheses, so `version: project.property('v'), classifier: 'natives-linux'`
  keeps its classifier (and `ext:`), with and without outer parentheses
  (`.../map_values_with_calls_and_concatenated_qualifiers`, `TestIngestEntityStates_GradleMapCallVersionKeepsItsQualifier`).
- [x] 4.2 Map `classifier: 'natives-' + platform` keeps its variable, one ID with the string form
  (`TestIngestEntityStates_GradleComputedClassifierStaysItsOwnArtifact/natives-$platform`).
- [x] 4.3 Disclose a block comment inside a map declaration's arguments.

## 5. Archive

- [x] 5.1 Archive the change after the approving review record.
