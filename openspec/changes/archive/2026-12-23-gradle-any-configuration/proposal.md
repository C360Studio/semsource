# Gradle dependencies are read under any configuration in a dependencies block

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:cce6a836f1a8

Track: design (adds a Requirement in a new capability, `config-dependency-extraction`, seeded lazily). One parser
(`handler/cfgfile/parsers.go`, `ParseGradle`) changes; no entity ID, predicate or setting changes.

## Why

#807: `gradleDepRE` (`handler/cfgfile/parsers.go:328`) reads five configuration names and only a quoted
`group:name:version`. In osh-core at `235c0eab`, 16 `embeddedApi`/`embeddedImpl` lines (Kryo, H2, Jetty, Lucene,
Vaadin) and every `compileOnly ... + vaadinVersion` line vanish without a word, so OR04 ("which Lucene does OSH
use?") and "which H2?" have no answer. The same silent loss hits `testFixturesImplementation`, `annotationProcessor`,
`kapt`, the parenthesised `implementation("g:n:v")`, BOMs and map notation in ordinary Groovy builds.

## What Changes

- A `build.gradle` line inside a `dependencies { }` block yields a dependency under any configuration name, which is
  kept as `dependency-configuration` (`embeddedApi`, `testFixturesImplementation`, `vaadin`, `classpath`).
- Argument shapes read: `'g:n:v'`, `"g:n:v"`, `('g:n:v')`, `platform(...)` / `enforcedPlatform(...)`, and map notation
  `group: 'g', name: 'n', version: 'v'`; the classifier/`@ext` handling is unchanged.
- A version that is not a literal (`'g:n:' + v`, `"g:n:$v"`, `"g:n:${v}"`) or absent (`'g:n'`) yields the dependency
  without a version fact. Identity is already version-free, so IDs do not move.
- Lines outside a `dependencies` block, and inside its `constraints { }` block, yield nothing. Today a coordinate-shaped
  string anywhere at a line start counts.
- New facts appear on each manifest's next publish; no reseed is needed.

Consumers: agents over MCP `graph_search` / config facts (SemTeams, the OSH proving corpus, scorecard OR04).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Only `dependencies` blocks count, any configuration name (recommended).** Without the block rule, any configuration
  name would also read `connection 'scm:git:git://github.com/...'` in a pom block as a dependency. Alternative: keep
  matching anywhere and list known names, which misses every project-defined configuration again.
- **A computed version gives a dependency with no version (recommended, the issue's ask).** "Which Vaadin modules does
  the web UI embed?" then answers; "which Vaadin version?" still does not, since `vaadinVersion` lives in
  `gradle.properties`. Alternative: record `$vaadinVersion` as the version, which reads as a version and is not one.
- **BOM and map-notation lines are read too (recommended).** Both are ordinary Groovy Gradle; leaving them out keeps
  the same silent loss this issue reports. Alternative: read only string notation and file a follow-up.
- **`build.gradle.kts` and applied scripts stay out (recommended), with follow-up issues filed for your placement.**
  Neither file is ingested today (osh's `common.gradle` holds its junit lines); adding them is a new file type, not
  this fix.

## Non-goals

- Kotlin DSL files, applied scripts (`apply from: 'common.gradle'`), version catalogs (`libs.x`), `gradle.properties`
  version resolution, and any Gradle evaluation (the judge's ruling on #807 leaves these out).
- A declaration split over several lines, or `dependencies { ... }` on one line: disclosed in the PR body.
- `project(':x')`, `files(...)` and `fileTree(...)`: not external dependencies.
