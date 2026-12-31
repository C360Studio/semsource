# Dependencies in Gradle scripts under any file name are read

Approved-by:

Track: design (adds two Requirements to `config-dependency-extraction`). One handler (`handler/cfgfile`) changes. No
existing entity ID, setting or predicate changes, and no reseed is needed.

## Why

#845: only files named `build.gradle` are read, so what a script applied with `apply from:` declares is lost without a
word. In osh-core at `235c0eab` that is `common.gradle` (JUnit and XMLUnit for every module, and the bnd plugin) and
`release.gradle` (three build plugins). Reading public projects' files showed a larger loss from the same rule: builds
that name each module's file after the module, such as `spring-core/spring-core.gradle`.

| Repository | `build.gradle` files, declarations read today | Other scripts, declarations lost today |
| --- | --- | --- |
| osh-core `235c0eab` | 17 files, 44 | 2 files, 6 |
| spring-framework `afe0586` | 2 files, 19 | 30 files, 522 |
| spring-security `c09e55a` | 18 files, 23 | 45 files, 573 |
| kafka `2882ab6`, RxJava `73f8b12` | 6 files, 27 | 3 files, 0 |

The counts come from today's parser, unchanged, run over the files on disk. No stack was started.

## What Changes

- Every `*.gradle` file except `settings.gradle` is read, on the first pass and on a watched change.
- A script other than `build.gradle` gets its own project entity, titled with its file name (`common.gradle`).
- A Gradle file whose blocks or comments do not close fails its parse, `build.gradle` included.
- The new facts appear on the first run after the upgrade.

Consumers: agents over MCP `graph_search` (SemTeams, SemDragon, the OSH proving corpus).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Read every Gradle script, not only the applied ones (recommended).** It finds all 1,101 lost declarations above.
  Alternative: follow each `apply from:` line, which finds osh-core's 6 but misses Spring's modules, and has to work
  out paths that builds compute. Cost of the recommendation: a script that declares nothing still gets two small
  entities, as an empty `build.gradle` does today.
- **A script's dependencies belong to the script (recommended).** "What declares XMLUnit?" answers `common.gradle`. It
  does not answer "which modules use XMLUnit?", because only running Gradle can tell. Alternatives: attach them to the
  build that applies the script, or to every module. Both would state something the file does not say.
- **A file with an unclosed block or comment, or a stray closing brace, counts as unreadable (recommended).** Saved
  half-finished like that, it keeps its last good facts and a warning is logged. Today the shorter list is taken as
  complete and live dependencies are marked removed. A line saved with an unclosed quote is still skipped and marked
  until the next good save, as today. None of the 286 files checked fails this rule. Alternative: apply it to the new scripts
  only, which leaves `build.gradle` with the fault.
- **Version-catalog lines (`implementation libs.junit`) stay unread, as in `build.gradle` today (recommended).** Such a
  file still yields its other lines. Someone who moves a literal line into a catalog sees that dependency marked as no
  longer declared, although the build still uses it. Fixing it means reading `libs.versions.toml`, a new file type; I
  would file it as an issue for your placement. Alternative: add it here, at several times this change's size.

## Non-goals

Kotlin scripts (#844), version catalogs, scripts applied from a URL, a declaration split over
several lines or a `dependencies` block on one line (neither is read today; neither is in the files checked), `settings.gradle`, recording which build applies a
script, and any evaluation of the build.
