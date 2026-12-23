# Gradle dependencies are read under any configuration in a dependencies block — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main)

- [ ] 1.1 `handler/cfgfile` `ParseGradle` table test, expected values hand-written: project configurations
  (`embeddedApi`, `testFixturesImplementation`, `vaadin`), `+ var` / `$var` / `${var}` / no version → empty version,
  parens, `platform`/`enforcedPlatform`, map notation with and without version, classifier and `@ext` unchanged,
  `project(':x')` and `files(...)` absent, `attributes 'K': v` and a pom `connection 'scm:git:...'` outside the block
  absent, `constraints { }` absent, `//` and `/* */` commented lines absent, `buildscript { dependencies { classpath } }`.
- [ ] 1.2 Entity test: the OSH `sensorhub-datastore-h2` and `sensorhub-webui-core` dependency blocks give
  `embeddedApi` Lucene with `8.11.2` and versionless `embeddedImpl` Vaadin entities; IDs of already-read lines unchanged.
  The existing identity check (`version_free_identity_test.go`) gains the property-based variants: `"org.lwjgl:lwjgl:$lwjglVersion"`
  and `"org.lwjgl:lwjgl:$lwjglVersion:natives-linux"` stay two entities, as do `"...:${v}"` and `"...:${v}@zip"`, each
  with the ID its literal-version form has.

## 2. Implementation

- [ ] 2.1 `ParseGradle` block scanner and line grammar (design D1, D2); `// spec:` citations on the new tests.
- [ ] 2.2 File the Kotlin DSL and applied-script follow-up issues, unplaced, linked in the PR body.
- [ ] 2.3 `openspec validate --all --strict`, `task lint` (exit code), `go test ./handler/cfgfile/...`,
  `go test -tags=integration ./handler/cfgfile/...`, `scripts/ateam test-spec --base origin/main`.

## 3. Archive

- [ ] 3.1 Archive the change after the approving review record.
