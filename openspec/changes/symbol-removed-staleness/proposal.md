# A symbol removed from a file that still exists goes stale

Approved-by:

Track: design (adds an `entity-staleness` Requirement and a `fusion-gateway` Requirement). Scope set by the owner's
ruling on #458 of 2026-12-07: "a symbol removed from a file that still exists is a phantom and must be marked
stale", with the agreed direction (a containment rule in the staleness pass; readers stop presenting marked
entities as live; no per-symbol versions, no stored prior sets, no new state).

## Why

#593, on the mini (beta.14, 2026-12-07): `code_impact` on semengine's `SubscribeForRequests` listed three
`subscribeQueries` methods as production callers. Semengine `16a633e1` had deleted them from files that still
exist. The staleness pass judges code by path only, so a symbol whose file still stats is never marked. The
graph already holds the evidence: the reindexed file entity's `contains` no longer lists the deleted method,
while the method's own `belongs` edge still names that file.

## What Changes

- The staleness pass follows each code symbol's declared parents (`belongs`) up to its file. A complete chain
  of parents that list their child in `contains` makes the symbol live, which clears any marker except
  `source_removed`. A parent in the pass that omits its declared child marks that child and everything under it
  with the new reason `symbol_removed`. A parent missing from the pass, or a cycle, changes nothing. Files,
  folders and repos keep today's path rule.
- The pass judges the edges it reads, with no timestamps. A pass that runs while an edit is partly applied may
  get a symbol wrong; the next pass over the applied edit corrects it.
- Exclude entities marked `symbol_removed` before counting and paging `code_impact` dependents and when
  selecting exact symbol seeds for `code_context`, `code_callers`, `code_callees` and `code_impact`. If every
  exact match is excluded, return a miss. Preserve existing visibility for other stale reasons and allow direct
  lookup by full handle. Both readers already read the entity, so no read is added.
- The callers/callees relations and impact counts the engine computes still include a marked caller. That gap is
  semengine's; this change files the issue there and records the limit in the spec.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A function or method deleted from a file that still exists is marked stale once the file is reindexed.**
  It is kept in the graph, and comes back live if the code returns. Nothing new is stored to decide it.
- **When the evidence is incomplete, nothing changes.** If the pass cannot see a parent between the symbol and
  its file, the symbol is neither marked nor cleared on that pass.
- **A brand-new function can briefly read as removed.** If a pass runs while an edit is half applied, a new
  function may be marked and hidden from answers until the next pass, at most about 30 minutes later.
- **Code answers stop naming a symbol removed from a file that still exists**: the dependents list and the
  matches for a symbol name leave it out, so a name that only matches removed code reads as not found. A symbol
  whose whole file was deleted stays findable and ranked lower, as today, and can still appear among dependents.
  Asking by full handle still returns either.
- **Callers and impact counts computed inside semengine may still include a removed caller** until semengine
  adds a way to exclude it; an issue is filed there.
- **C++ members inside a namespace or class stay unjudged**, because the C++ parser links them to no parent.
  A follow-up issue covers wiring that.

## Non-goals

- The restart gap (#336): an edit made while semsource was down still waits for a full reindex.
- Search and natural-language results, which keep today's demotion of marked entities.
- Retracting a removed symbol's own edges, or any change to entity IDs or retention. No reseed.

## Consumers

SemTeams and SemDragon agents through `code_impact` / `code_context`; the scorecard regrade #387 runs after this.
