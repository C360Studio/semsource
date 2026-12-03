Drafted-by: claude (opus, low). Lines opened at `main` `da12a60`.

## Context

- **The enumeration.** `serveDiff` calls `queryPrefixAll(ctx, c.config.Prefix, …)`
  (`processor/supersession/versiondiff_serve.go:80`) and only then keeps candidates whose `code.artifact.project`
  matches (`versiondiff_confirm.go:38-45`). `supersessionComponentConfig` sends `{}` (`cmd/semsource/run.go:713`), so
  `Prefix` is empty and the listing is the whole graph. `queryPrefixAll` pages `graph.query.prefix`
  (`prefixquery.go:56`), whose responder lists keys with a NATS subject filter and fetches every value
  (semengine `processor/graph-ingest/query.go:316-331`, `:246`). The 30 s deadline is `versiondiff_serve.go:26`.
- **Where a version lives in the ID.** ast-source builds the system segment once per watch path as
  `ScopedSystemSlug(Project, Version)` (`processor/ast-source/component.go:342`) and stamps the same `Project` on the
  entity (`:1039`), which emits `code.artifact.project`/`code.artifact.version` only when `Version` is set
  (`source/ast/entities.go:235-240`). `otherSideID` already relies on this (`versiondiff_confirm.go:171-178`).
- **Pattern listing.** `PrefixQueryRequest.Pattern` takes an exact six-position pattern with `*` positions, mutually
  exclusive with `Prefix` (semengine `graph/query_prefix_types.go:44-47`); the responder lists it with
  `KeysByFilter` (`query.go:318`), the same server-side filter a prefix uses.
- **What versions exist.** Only `config.SourceEntry.Version` (`config/source.go:85`) sets one; it flows into each
  ast-source `watch_paths` entry. The composition root already reads every persisted ast-source `watch_paths` entry
  at boot to scope the fusion lenses (`cmd/semsource/source_scopes.go:34-66`, called at `desired_config.go:21`) and
  hands the result to factories through `componentWiring` (`run.go:312`, `:386`); supersession is registered with
  nothing (`run.go:408`). `add_source` persists desired configuration that a restart applies, so the boot snapshot
  is the set being ingested.

## Goals / Non-Goals

Goals: a diff's cost is bounded by its two versions; a request naming no indexed version answers quickly and says
what to ask for instead. Non-goals are in `proposal.md`.

## Decisions

### D1 Enumerate the two version-scoped systems (recommended: A)

A. List `pattern(prefix, ScopedSystemSlug(project, v))` for `v` in {from, to} (once when equal): the configured
prefix's positions stay literal, position 3 is the system, the rest `*`. When the prefix already fixes position 3 to
another system, that version lists nothing (it is outside the configured scope, as today). The cap
(`max_entities`) applies per listing. Cost: a pattern mode in `queryPrefixAll` and an out-of-scope check by pattern
instead of `inPrefix`. Forecloses nothing: candidates are still filtered by the project and version triples, so a slug
collision between two projects cannot leak entities into a diff.
B. Keep the whole-prefix listing and raise the deadline. Every call still reads the graph; rejected.
C. Set `prefix` to `org.platform` in the composition root. Still the whole deployment; rejected.

Adopter seam: nothing to configure. A caller sees the same answers, sooner.

### D2 Name the registered versions on a miss (recommended: A)

A. The composition root derives `{project, version}` pairs from the persisted ast-source `watch_paths` with a
non-empty `version` (sorted, deduplicated) beside `sourceScopeSystems`, and passes them to
`supersession.Register` through `componentWiring`. When `from` or `to` has no entities after the exact reads, the
answer carries `registered_versions` (empty list when none) and the note says versions come from a source's
`version` field, not git tags or commits. Cost: one wiring field and one response field.
B. Note text only, no field. Cheaper, but an agent has to parse prose to retry.
C. Discover versions from the graph at query time. Needs the whole-graph read D1 removes; rejected.

Adopter seam: a source added with `add_source` appears after the restart that starts ingesting it, which is when
its entities appear too. The field is omitted on every answer that is a diff.

## Risks / Trade-offs

- A single version with tens of thousands of symbols can still approach the 30 s deadline; it is now bounded by
  that version's size. Not addressed here.
- A version retained from a source removed since boot is diffable but not listed (`removal projection unavailable`).
  Marked `// shortcut:` beside the field.
- The lifecycle pass keeps its whole-prefix listing (`lifecycle.go:142`); it is trigger-driven, not per request.

## Migration Plan

None: no ID, stored state or config field changes. Existing answers keep their fields.

## Open Questions

1. **How a miss names valid versions** (D2). Options: A structured `registered_versions` plus the note; B note only;
   C no listing, description text only. Recommended: A.
2. **Where the list comes from** (D2). Options: A the persisted ast-source configuration at boot; B the source
   manifest (`graph.query.sources`) at query time, which carries raw `project` but not the project a repo source
   derives from its URL and branch (`internal/sourcespawn/components.go:93`). Recommended: A.
