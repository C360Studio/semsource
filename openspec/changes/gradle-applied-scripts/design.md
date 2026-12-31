# Design: Gradle scripts under any file name

## Context

- `configFileNames` (`handler/cfgfile/handler.go:26`) admits a file by exact base name at three places: both walks
  (`:119`, `:181`) and the watcher (`:283`). The watcher already receives every `.gradle` event (`:223`).
- Two switches dispatch on `"build.gradle"`: `handler.go:336` and `entities.go:707`.
- `gradleEntityStates` (`entities.go:819`) names the project after its folder, or after the source for a root file. The
  untyped twin `gradleEntities` (`handler.go:565`) uses the folder name alone as the instance.
- Every typed entity's instance already carries a hash of the file's relative path (`declared`, `entities.go:861`), so entities of two
  scripts in one folder cannot share an ID.
- `ParseGradle` never returns an error. Each successful parse publishes a manifest entity listing what it declared
  (`entities.go:39`), and the staleness pass marks anything unlisted `declaration_removed`.
- `gradleBlockScanner` tracks brace depth and comments, and ignores a `}` it has no open block for.

Measured with today's parser on osh-core, osh-addons, spring-framework, spring-security, kafka, RxJava, eureka and
retrofit (286 files): no file ends with an open block or comment, and none has an extra closing brace.

## Goals / Non-Goals

Every literal declaration in a Groovy Gradle script reaches the graph once, under an entity whose claim is true, and
losing the scanner's place is never taken as a removal. D3 and D4 name what stays. Non-goals are the proposal's.

## Decisions

### D1. Admit by extension

| Option | Finds | Cost |
| --- | --- | --- |
| **`*.gradle` except `settings.gradle` (recommended)** | all 1,101 | one predicate at the three sites, which needs a name before `.gradle` so the `.gradle` cache folder never matches; two entities per script that declares nothing |
| Follow `apply from:` | osh-core's 6 and 4 of Spring's | cross-file parsing, a path evaluator (`"$rootDir/…"`, `file(…)`, `gradle.oshCoreDir + …` all occur), and a re-parse when the applying file changes |

`settings.gradle` declares the project layout; its `buildscript` plugins are left out, as #845 asks.
**Adopter seam:** nothing to configure. Doing nothing gives the new facts after the upgrade.

### D2. The script is its own project entity

Identity rule 1 wants an ID from the file alone. Under every option a dependency is keyed by its declaring file, which
the `entity-identity-safety` requirement already fixes; the choice is who holds the `requires` edges.

| Option | Consequence |
| --- | --- |
| **The script's own `config.project` entity (recommended)** | ID is `slug(file name)` plus the path hash. Its edges, its manifest listing and its staleness all follow one file |
| The applying build's project | The entity's facts depend on two files, so editing one rewrites facts read from the other. Spring's `publications.gradle` has four appliers |
| Every module it configures | `subprojects { }` and conditions need Gradle to run |
| No project, only the manifest entity | Smallest, but these dependencies would be the only ones no `requires` edge reaches |

The title is the file name with its extension. The folder name would title osh-core's three root files alike, and call
`gradle/spring-module.gradle` "gradle". The script entity carries no `project-artifact-id`, which means the Gradle
project name: a script does not state one. `build.gradle` entities keep their IDs, titles and facts.

The type stays `project` instead of a new `script` type: it needs no vocabulary, and for `spring-core.gradle` it is
exact. The untyped twin uses the same name, so three files in one folder no longer share its instance.

### D3. Losing the place is a parse error

`ParseGradle` returns an error when, at the end of the file, a block or `/*` comment is open, when a `}` closes nothing,
or when the line reader itself fails. The caller already logs a warning and publishes nothing, so the last listing stands.

- **For every Gradle file (recommended).** A watched save in mid-edit is the ordinary case. The risk is a valid file the
  scanner misreads (a lone brace in a multi-line string), which would go from partly read to unread, with a warning. None
  occurs in the files measured.
- Limit: quotes reset on each line, so a declaration saved with an unclosed quote is skipped without an error and marked
  until the next good save. Failing on any open quote would reject valid `'''` strings.
- For the new scripts only: no such risk, but two rules for one parser and `build.gradle` keeps its false removals.

### D4. Lines the grammar does not know

`implementation libs.x`, `project(':x')` and `files(…)` are skipped, as today, and stay out of the error rule: failing on
them would drop nearly every Spring, Kafka and Retrofit file. Reading catalogs is the alternative, with its own file type,
alias rules and bundles.

## Risks / Trade-offs

- A build sample kept as a test resource is read like any script, as its `build.gradle` already is.
- More entities on large Gradle repositories: up to about 580 more on spring-framework, before repeated coordinates fold.

## Migration Plan

Upgrade; no reseed. After a rollback the new entities stay in the graph and are no longer refreshed.

## Open Questions

None beyond the proposal's decisions, each with its recommended option.
