# code_changes reads only the two versions it compares, and a miss names the versions to try

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:ada482f0bd52
Track: design (adds a spec Requirement and changes the boot wiring of the supersession component).

## Why

`code_changes` (`graph.query.versionDiff`) lists and fetches every entity under supersession's prefix before it
filters by project (`processor/supersession/versiondiff_serve.go:80`). The prefix is empty by default
(`cmd/semsource/run.go:713`), so every call reads the whole graph. On the mini (#535, beta.12, `indexed_revision`
135215) every call, valid or not, ran into the 30 s deadline (`versiondiff_serve.go:26`) and returned
`version diff failed: context deadline exceeded`. Nothing told the caller what a valid `project` or `version` is:
versions come only from a source's configured `version` (`config/source.go:85`), never from git tags or commits, and
the mini registers none.

## What Changes

- **The diff reads only the two versions it names.** A code entity's system segment is
  `ScopedSystemSlug(project, version)` (`processor/ast-source/component.go:342`), so the query lists each distinct
  six-position pattern of those systems, intersected with the configured prefix, once, under the one existing
  `max_entities` budget, and says when that budget cut a listing short. An unknown project with two distinct, empty
  system patterns needs at most two scoped listings and no entity confirmations. When one side has indexed symbols,
  its listing can span pages and the existing bounded exact reads run before declaring the other side missing.
- **A miss names the values to retry with, in the existing note.** On a miss, the note names the missing input. For
  a known project it includes that project's distinct configured version strings in sorted order; for an
  unrecognised project it names the configured projects with versions; if there are none, it says so. It explains
  that the values come from the source's `version` setting and that git tags and commit IDs have no automatic
  meaning here. The values are read at boot from the enabled ast-source watch paths, where the composition root
  already reads them (`cmd/semsource/source_scopes.go:34`). They are hints only and never veto a diff.
- **The `code_changes` description says the same**, so an agent knows before it calls.
- Consumers: agents through MCP; SemTeams and SemDragon through `graph.query.versionDiff` or HTTP. No response field
  is added; only the note's text on a miss changes.

## Capabilities

`version-change-detection`: one ADDED requirement.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another. Each option below is the one the
judge ruling on #547 (https://github.com/C360Studio/semsource/pull/547#issuecomment-7379743553) chose.

- Asking for changes between two versions looks only at those two versions instead of the whole graph, so a wrong
  name answers quickly and a right one no longer depends on how big the graph is.
- When a requested version has nothing indexed, the answer's existing note says which versions to try for that
  project, or which projects have versions, or that none do. A source added since the last restart is not named
  until the restart that starts ingesting it.
- Git tags and commits stay outside the version list; only a version declared on a source counts.

## Non-goals

A structured response field for versions; treating git tags or commits as versions; making the lifecycle pass
(`lifecycle.go:142`) enumerate less; naming versions of sources removed since boot whose entities are retained;
SemEngine changes. Every new or modified test carries a `// spec:` citation and asserts literal expected values.
