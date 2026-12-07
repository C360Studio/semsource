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

- The staleness pass judges every code symbol that has a `belongs` parent: when the parent is in the pass,
  was written after the symbol, and does not list it in `contains` (or is itself judged removed), the symbol is
  marked with the new reason `symbol_removed`. When the parent lists it and is live, any marker except
  `source_removed` clears. A parent missing from the pass, or older than the symbol, is no evidence either way.
- `code_impact`'s dependents page and the exact symbol seeds of `code_context`, `code_callers`,
  `code_callees` and `code_impact` leave out entities carrying the staleness marker. Both already read the
  entity, so no read is added. A full handle still resolves a marked entity: retained history stays reachable.
- The callers/callees relations and impact counts the engine computes still include a marked caller. That gap is
  semengine's; this change files the issue there and records the limit in the spec.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A function or method deleted from a file that still exists is marked stale once the file is reindexed.**
  It is kept in the graph, and comes back live if the code returns. Nothing new is stored to decide it.
- **When the evidence is incomplete, nothing changes.** If the pass cannot see the containing file, or the file
  was written before the symbol, the symbol is neither marked nor cleared on that pass.
- **Code answers stop naming any stale symbol** (deleted file or removed symbol): the dependents list and the
  matches for a symbol name leave them out, so a name that only matches removed code reads as not found. Asking
  by full handle still returns it.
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
