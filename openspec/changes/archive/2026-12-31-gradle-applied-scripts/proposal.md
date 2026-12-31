# Dependencies in Gradle scripts under any file name are read

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:e0095f8a32ed

Track: quick. It widens one existing Requirement of `config-dependency-extraction` to more file names. It adds no
Requirement, exported surface, vocabulary, setting or gate-file change, and touches no boot or durability path. No
existing entity ID or fact changes, and no reseed is needed.

## Why

#845: only files named `build.gradle` are read, so what a script applied with `apply from:` declares is lost without a
word. In osh-core that is JUnit and XMLUnit for every module, and four build plugins. Builds that name each module's
file after the module, such as `spring-core/spring-core.gradle`, lose far more to the same rule.

| Repository | `build.gradle` files, declarations read today | Other scripts, declarations lost today |
| --- | --- | --- |
| osh-core `235c0eab` | 17 files, 44 | 2 files, 6 |
| spring-framework `afe0586` | 2 files, 19 | 30 files, 522 |
| spring-security `c09e55a` | 18 files, 23 | 45 files, 573 |

Counts are from today's parser, unchanged, run over the files.

## What Changes

- Every `*.gradle` file except `settings.gradle` is read, on the first pass and on a watched change.
- A script not named `build.gradle` publishes its dependencies and the manifest entity every config file already has,
  titled with its path and declaring them. It gets no project entity, and nothing says which module applies it.
- The untyped `Ingest` path returns a script's dependencies alone, with instances that include the script's path.
- A Gradle file the line reader cannot finish (a line over 64 KiB) fails its parse. Today it yields a silently short list.

## Can an agent find the declaring file?

Yes, and as well as for `build.gradle`. Checked with `graph_search` over MCP on a real graph (Tier 0, one temporary NATS
container). The script's facts were simulated by reshaping today's handler output, since nothing is implemented yet:

- "Which file declares the dependency X?" returned the dependency with its file path in both cases. The path is a fact on
  the dependency itself. Neither the project's `requires` edge nor the manifest's `declares` edge is used.
- No MCP reply showed either edge, and asking what is connected to a dependency's ID started no walk. This is so today.
- Asking for `common.gradle` returned its manifest entity, but not the list of what it declares. A `build.gradle`
  project's row does not list its dependencies either.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Read every Gradle script, not only the applied ones (recommended).** Following `apply from:` would miss Spring's
  modules and need paths that builds compute.
- **A script is a file, not a project (recommended, the judge's ruling).** Listing Gradle projects stays correct.
- **Version-catalog lines (`libs.junit`) stay unread, as today (recommended).** I file that as its own issue.

## Existing limits, now also true of scripts

- A file saved half-finished (an unclosed block, comment or quote) can read as a shorter list, so live dependencies are
  marked removed until the next good save. Rejecting such files waits for a scanner that knows literal text: a shell
  line `cp build/libs/*.jar dist/` in a valid build looks like an unclosed comment to this one.
- Moving a literal line into a version catalog marks that dependency removed, although the build still uses it.

## Non-goals

Kotlin scripts (#844), catalogs, `settings.gradle`, scripts applied from a URL, new notations, evaluating the build.
