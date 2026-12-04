Drafted-by: claude (claude-opus-5-5, high). Lines opened at `main` `da12a60`. Revised to the judge ruling on #547
(https://github.com/C360Studio/semsource/pull/547#issuecomment-7379743553): D1 kept, D2 option B, Open Question 2 option A.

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

Goals: a diff's listing is bounded by its two versions; a request naming no indexed version says in its note what to
ask for instead. Non-goals are in `proposal.md`.

## Decisions

### D1 Enumerate the two version-scoped systems (decided: A)

A. For `v` in {from, to}, build the six-position pattern of `ScopedSystemSlug(project, v)` intersected with the
configured prefix: the prefix's positions stay literal, position 3 is the system, the rest `*`. A prefix that fixes
position 3 to another system yields no pattern for that version (outside the configured scope, as today). Each
distinct pattern is listed once through the existing paged `graph.query.prefix` adapter (`prefixquery.go:51`):
`v1.0` and `v1-0` give the same system, and listing it twice would feed duplicate IDs into one diff. The listings
share the one existing `max_entities` budget, and the note says when the budget stopped either short. Candidates are
still filtered by the exact project and version triples. An unknown project with two distinct, empty system patterns
needs at most two scoped listings and no entity confirmations; when one side has indexed symbols, its listing can span
pages and the existing bounded exact reads run before declaring the other side missing (the accepted spec requires
recovering a version whose only entity was omitted). Cost: a pattern mode in `queryPrefixAll` with an out-of-scope
check by `MatchEntityIDPattern` instead of `inPrefix`.
B. Keep the whole-prefix listing and raise the deadline. Every call still reads the graph; rejected.
C. Set `prefix` to `org.platform` in the composition root. Still the whole deployment; rejected.

Adopter seam: nothing to configure. A caller sees the same answers, sooner.

### D2 Name the versions to retry with on a miss (decided: B)

B. While reading the enabled ast-source `watch_paths` at boot (`source_scopes.go:34`), the composition root also
collects each path's effective `project` and non-empty `version` (already derived from a repo URL and branch there),
and passes them to `supersession.Register` through `componentWiring`. On a miss the existing note names the missing
input; for a known project it includes that project's distinct configured version strings in sorted order; for an
unrecognised project it names the configured projects with versions; if there are none it says so. It explains that
the values come from the source's `version` setting and that git tags and commit IDs have no automatic meaning here.
The list is a hint: it never vetoes a diff over retained data. No response field changes.
A (not chosen). A structured `registered_versions` field with the whole deployment's inventory on every miss. No
cited caller or accepted contract needs it.
C (not chosen). Discover versions from the graph at query time; needs the whole-graph read D1 removes.

Adopter seam: a source added with `add_source` is named after the restart that starts ingesting it, which is when
its entities appear too.

## Risks / Trade-offs

- A large populated side can still consume the request deadline, even when the other version is missing; the
  listing is now bounded by that version's size. Not addressed here.
- A version retained from a source removed since boot is diffable but not named. Marked `// shortcut:` beside the
  hint list.
- The lifecycle pass keeps its whole-prefix listing (`lifecycle.go:142`); it is trigger-driven, not per request.

## Migration Plan

None: no ID, stored state, config field or response field changes. Only the note's text on a miss changes.

## Open Questions

1. **How a miss names valid versions** (D2). Decided B by the judge ruling: the existing note, with the wording above.
2. **Where the list comes from** (D2). Decided A by the judge ruling: the enabled ast-source watch paths the
   composition root reads at boot, not the source manifest.
