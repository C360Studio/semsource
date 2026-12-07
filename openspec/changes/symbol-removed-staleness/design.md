# Design

## Binding scope

The owner's ruling on #458 (2026-12-07): a symbol removed from a file that still exists is a phantom and must be
marked; the staleness pass gains a containment rule (`symbol_removed`, clears when the symbol comes back); no
per-symbol versions, no stored prior sets, no new state; `code_impact` dependents and `code_context` stop
presenting marked entities as live.

## Context

All lines at `8d7fe70` unless marked.

- `decideLifecycleActions` (`processor/supersession/lifecycle.go:475-555`) groups in-scope entities by path
  (`:495-502`). A missing path marks the group (`:506-513`). For a present path, `source_removed` is skipped
  (`:522-524`), keyframes are judged by their video (`:525-534`), passages by the parent's count (`:535-551`),
  and every other marked entity is cleared (`:550`). A code symbol in a present file is therefore never marked.
- Scope: `lifecycleScope` (`:331-340`) keeps the request's systems and owner; `readOmittedStale` (`:233-273`) adds
  remembered marked entities the prefix listing left out (#821).
- Every code entity emits `code.structure.belongs` to `ContainedBy` and `code.structure.contains` per child
  (`source/ast/entities.go:313-320`; `predicates.go:40-41`).
- A throwaway probe (all seven parsers, one file each, at `8d7fe70`) found `ContainedBy`'s entity listing the
  child in `Contains` for every entity of Go, Java (nested classes and methods under their class), Python, TS
  (methods under their class), Svelte (script symbols under the component) and C. C++ members of a namespace or
  class have no `ContainedBy` at all, and the namespace lists no children; only top-level ones belong to the file.
- Graph-ingest stamps `UpdatedAt` with its own clock on every applied write (semengine `b4def72`,
  `processor/graph-ingest/entity_writes.go:254,367,449`; `graph/types.go:42`).
- AST triggers: an edit resets `lifecycleCurrent` (`processor/ast-source/component.go:674`), so the next sweep runs
  the pass (`:781-782`). A pass may run before that sweep's buffered writes land (shortcut, `:775-779`).
- Readers: `listDependents` hydrates every dependent and `page` lists each one hydrated (`processor/code-context/
  dependents.go:262-306`). `exactSeedClient.Resolve` hydrates symbol-mode seeds and keeps byte-exact titles
  (`exact_seed.go:34-65`); the answer verbs use it (`component.go:423-431`). `handleSeedClient` resolves a full
  handle by one read, ahead of it (`handle_seed.go:10-40`).
- The engine's relations and impact closure (semengine `pkg/fusion/engine_facets.go:52`) walk incoming edges
  and read targets; `fusion.Node` (`contract.go:99`) carries no marker and the `Lens` interface no exclusion hook.

## Goals / Non-Goals

Goals: mark a removed symbol on the pass after its file is reindexed; clear it when it returns; never mark on
incomplete evidence; stop listing marked entities in dependents and exact symbol seeds.
Non-goals: see `proposal.md`.

## Decisions

**D1. Judge each `belongs` link (recommended) / reach down from file entities / diff at publish time.**
A symbol S with a `belongs` parent P in a present file is: *live* when P is in the pass, P's `contains` lists S,
and P is a file entity or itself live; *removed* when P is in the pass and either P is itself removed, or P was
written after S (`P.UpdatedAt > S.UpdatedAt`) and does not list S; *unknown* otherwise. Removed marks (if
unmarked); live clears any marker but `source_removed`; unknown does nothing. Computed once per pass over the
judged set, memoised, with a cycle read as unknown. Entities without `belongs` keep today's path-only rule. Reaching down from files marks every child of a container the listing omitted. Diffing at
publish time needs the prior `contains` set stored, which the ruling forbids.
*Adopter seam:* a parser must list each child in its `ContainedBy`'s `Contains`; a parser that sets
`ContainedBy` without that would get its symbols marked. Task 1.4 guards this per language.

**D2. The write-order guard (recommended) / none.** Without it, a new symbol applied before its file's new
`contains` reads as removed, and with D3 a fresh function vanishes from answers until the next pass (up to 30
minutes, per the `:775-779` shortcut). With it, S newer than P is unknown. A ghost is never republished, so its
file's later write always outdates it. A marker write bumps S, which only defers a mark that is already in place.

**D3. New reason `symbol_removed` (recommended) / reuse `path_missing`.** The reason tells an operator why; a
path that stats with `path_missing` would read as a bug.

**D4. Readers drop marked entities (recommended) / keep them flagged `stale: true` / filter in a `Neighbors`
wrapper.** Dropping is one `isMarked` check where the entity is already read: `page` (also out of `total`) and
`exactSeedClient` (a seed set left empty becomes the engine's ready+absent miss). Any reason counts: a deleted
file's symbol is no more live. A flag adds reply surface every consumer must learn. A `Neighbors` wrapper adds a
read per neighbour call (up to 200 for one impact closure). The handle path stays unfiltered.

**D5. Engine-computed relations and impact counts: file a semengine issue (recommended) / leave unrecorded.**
The gap is in the substrate (no exclusion hook); per AGENTS.md rule 2 it goes upstream with file:line evidence,
a reproduction and this workaround, and the spec names the limit.

**D6. C++ members unjudged, follow-up issue (recommended) / wire C++ containment here.** Wiring it changes
every C++ entity's edges and widens review; unjudged is safe (no false mark).

## Risks / Trade-offs

- A parser regression that drops a child from `Contains` marks live symbols and hides them from answers (D1 seam).
  Task 1.4 pins the invariant per language on fixtures.
- Graph-ingest clock skew is not a factor: both stamps come from the same process.
- A prefix listing that omits S (#821) leaves a ghost unmarked until a later pass; readOmittedStale covers only
  remembered marks. This is the existing shortcut's limit, unchanged.
- D4 makes a name that only matches removed code a miss with suggestions, not a demoted hit.

## Migration Plan

None: no ID or retention change, no reseed. The mini's three ghosts should be marked on the first pass after the
upgrade (task 4.2).

## Open Questions

None beyond D1-D6, each with a recommended option above.
