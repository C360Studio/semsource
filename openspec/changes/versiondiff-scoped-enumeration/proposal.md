# code_changes reads only the two versions it compares, and a miss names the registered versions

Approved-by:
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
  `ScopedSystemSlug(project, version)` (`processor/ast-source/component.go:342`), so the query lists two patterns
  instead of the whole prefix. An unknown project or version answers within one key listing. A valid diff costs the
  size of its two versions, not of the graph.
- **A missing version names the registered ones.** The answer carries `registered_versions`: every
  `{project, version}` the running ast-source watch paths declare, taken from the persisted component configuration
  at boot, the same place the fusion lens scopes come from (`cmd/semsource/source_scopes.go:34`). The note says
  versions come from a source's `version` field and that git tags and commits are not versions.
- **The `code_changes` description says the same**, so an agent knows before it calls.
- Consumers: agents through MCP; SemTeams and SemDragon through `graph.query.versionDiff` or HTTP. The new field is
  additive and appears only on a missing-version answer.

## Capabilities

`version-change-detection`: one ADDED requirement.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- Asking for changes between two versions looks only at those two versions instead of the whole graph, so a wrong
  name answers at once and a right one no longer depends on how big the graph is.
- When a requested version has nothing indexed, the answer lists every project and version the running service was
  started with, so the caller can retry with a real one. A source added since the last restart is not listed until
  the restart that starts ingesting it.
- Git tags and commits stay outside the version list; only a version declared on a source counts.

## Non-goals

Treating git tags or commits as versions; making the lifecycle pass (`lifecycle.go:142`) enumerate less; listing
versions of sources removed since boot whose entities are retained; SemEngine changes. Every new or modified test
carries a `// spec:` citation and asserts literal expected values.
