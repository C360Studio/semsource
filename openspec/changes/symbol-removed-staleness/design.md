# Design

## Binding scope

The owner's #458 ruling (2026-12-07): a symbol removed from a file that still exists is a phantom and is marked
(`symbol_removed`, cleared on return) by a containment rule; no per-symbol versions or new state; readers stop
presenting it as live.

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
- Every parser lists each entity in its `ContainedBy`'s `Contains` (nested members included), except C++
  namespace/class members, which have no `ContainedBy` (#595; guard `TestParsers_DeclaredParentListsChild`).
- File entities also carry `belongs`, to their folder or repo (`source/ast/hierarchy.go:32`), and folders to
  their parent folder or repo (`:158-162`). `code.artifact.type` names `file`, `folder` and `repo`
  (`source/ast/predicates.go:24,103-105`).
- AST triggers: an edit resets `lifecycleCurrent` (`processor/ast-source/component.go:674`), consumed only by the
  sweep (`:781-782`), which `index_interval: ""` never starts (`:525`); a watched delete triggers at `:701-702`.
- Readers: `listDependents` hydrates every dependent and `page` lists each one hydrated (`processor/code-context/
  dependents.go:262-306`). `exactSeedClient.Resolve` hydrates symbol-mode seeds and keeps byte-exact titles
  (`exact_seed.go:34-65`); the answer verbs use it (`component.go:423-431`). `handleSeedClient` resolves a full
  handle by one read, ahead of it (`handle_seed.go:10-40`).
- The engine's relations and impact closure (semengine `pkg/fusion/engine_facets.go:52`) walk incoming edges
  and read targets; `fusion.Node` (`contract.go:99`) carries no marker and the `Lens` interface no exclusion hook.

## Goals / Non-Goals

Goals: mark a removed symbol once a pass sees its file's reindexed containment, clear it when it returns, leave it
unchanged on missing links, stop listing it in dependents and exact seeds. Non-goals: see `proposal.md`.

## Decisions

**D1. Follow declared parents to the file (recommended) / reach down from file entities / diff at publish
time.** The rule covers symbols only: code entities whose `code.artifact.type` is not `file`, `folder` or `repo`
and that carry `belongs`, in a present file. Files, folders and repos keep today's path rule, though they carry
`belongs` too. For a symbol, follow its declared parents within the owner's pass up to the file entity. A
present parent that omits its declared child is an omission for that child and its descendants; a chain of
reciprocal links (each parent lists the child below it in `contains`) to the file is complete. Then, in the
judge's wording (PR #594, comment 7484384902): Preserve `source_removed`. For a symbol in a present file, an
observed parent omission sets its stale reason to `symbol_removed`, including when it already carries a filesystem
reason. A complete reciprocal chain to the file clears the marker. An unavailable parent or cycle alone leaves it as
found. If the file is subsequently missing, a symbol carrying `symbol_removed` takes the applicable filesystem
reason. Write only when the required marker differs.
Since D4 keys visibility on the reason, a stale reason would change the answer: the missing-path rule
(`lifecycle.go:506-513`) today skips an entity that already carries any marker, so both transitions are new.
*Acceptance (same retained handle; judge's wording, PR #594 comment 7485166680):* A deletion observed by the
watch-delete trigger gives the symbol `file_deleted`. A missing file discovered by the sweep gives it
`path_missing`. Recreating the file without the symbol gives it `symbol_removed`. Across delete, recreate and
delete, exact-name lookup for the same retained symbol hits, misses, then hits. The watch integration test drives
`file_deleted → symbol_removed → file_deleted`; the unit case the `path_missing` transitions.
Traversal and caching are the implementation's. Reaching down from files marks every child of a container the
listing omitted; diffing at publish time needs a stored prior `contains` set, which the ruling forbids.
*Adopter seam:* a parser must list each child in its `ContainedBy`'s `Contains`; a parser that sets
`ContainedBy` without that would get its symbols marked. Task 1.4 guards this per language.

**D2. Judge the containment the pass sees and converge on the next pass (recommended) / order by write time.**
No timestamp: `UpdatedAt` orders every write, the pass's own markers included (the judge's counterexample on PR
#594 left a removed class's method unmarked forever), so the pass judges the edges it reads. While an edit is partly
applied (a new symbol before its file's new
`contains`, or the reverse), a pass can mark a live symbol or miss a removed one; the next pass over the applied
edit corrects it. Triggers (judge's wording, PR #594 comment 7485166680, round 1 finding 2): After publishing a
watched create or modification, wait for the publisher to settle and trigger the existing staleness pass for that
watch path. While watching, schedule a recovery pass independently of `index_interval`, so settled containment gets
another pass within about 30 minutes even when indexing is disabled or runs less often. `WaitSettled`
(`internal/entitypub/publisher.go:436`) reports publication, not graph-ingest's apply, so the edit trigger alone can
read pre-edit containment, and the recovery pass bounds that.
The 30 minutes is a scheduling bound once the graph has applied the edit and a pass can run; a due-time check
that skips a tick must still meet it. Both reuse the existing lifecycle request and `lifecycleResyncInterval`;
no full reindex, no per-symbol state. A transient wrong marker lasts until the next such pass; D4 hides it.

**D3. New reason `symbol_removed` (recommended) / reuse `path_missing`.** The reason tells an operator why; a
path that stats with `path_missing` would read as a bug.

**D4. Readers drop `symbol_removed` entities (recommended; the judge's ruling on PR #594, comment 7484311506) /
drop every stale reason / keep them flagged `stale: true` / filter in a `Neighbors` wrapper.** Exclude entities
marked `symbol_removed` before counting and paging `code_impact` dependents and when selecting exact symbol seeds
for `code_context`, `code_callers`, `code_callees` and `code_impact`. If every exact match is excluded, return a
miss. Preserve existing visibility for other stale reasons and allow direct lookup by full handle. It is one
reason check where the entity is already read: `page` (before `total`) and `exactSeedClient` (a seed set left
empty becomes the engine's ready+absent miss). Every stale reason would break the deletion visibility contract
(`openspec/specs/entity-staleness/spec.md:17-20`, Tier 0 `deleted_query_visibility` at
`test/setup03a/qualification_test.go:265-274`). Accepted limit: a caller from a deleted file can still appear in
dependents. A flag adds reply surface every consumer must learn. A `Neighbors` wrapper adds a read per neighbour
call (up to 200 for one impact closure).

**D5. Engine-computed relations and impact counts: file a semengine issue (recommended) / leave unrecorded.**
The gap is in the substrate (no exclusion hook); per AGENTS.md rule 2 it goes upstream with file:line evidence,
a reproduction and this workaround, and the spec names the limit.

**D6. C++ members unjudged, follow-up issue (recommended) / wire C++ containment here.** Wiring it changes
every C++ entity's edges and widens review; unjudged is safe (no false mark).

## Risks / Trade-offs

- A parser regression that drops a child from `Contains` marks live symbols and hides them from answers (D1 seam).
  Task 1.4 pins the invariant per language on fixtures.
- Transient mixed writes (D2): a fresh symbol can be marked and hidden until the next pass over the applied edit,
  at most the recovery interval (about 30 minutes) once the graph has applied it. Task 1.2's two-pass history and
  4.1 assert convergence once the graph settles.
- A prefix listing that omits S (#821) leaves a ghost unmarked until a later pass; readOmittedStale covers only
  remembered marks. This is the existing shortcut's limit, unchanged.
- D4 makes a name matching only removed code a miss; a deleted file's symbols keep today's demoted visibility.

## Migration Plan

None: no ID or retention change, no reseed. The mini's three ghosts should be marked on the first pass after the
upgrade (task 4.2).

## Open Questions

None beyond D1-D6, each with a recommended option above.
