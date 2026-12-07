# A symbol removed from a file that still exists goes stale

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:b40b15380311

Track: design (adds an `entity-staleness` and a `fusion-gateway` Requirement). Scope: the owner's #458 ruling
(2026-12-07), "a symbol removed from a file that still exists is a phantom and must be marked stale": a
containment rule in the staleness pass, readers stop presenting it as live, no per-symbol versions or new state.

## Why

#593 (mini, beta.14): `code_impact` on `SubscribeForRequests` listed three `subscribeQueries` methods that
semengine `16a633e1` deleted from files that still exist. The pass judges code by path only, but the reindexed
file's `contains` no longer lists them while their own `belongs` still names the file.

## What Changes

- The staleness pass follows each code symbol's declared parents (`belongs`) up to its file. A complete chain
  of parents that list their child in `contains` makes the symbol live, which clears any marker except
  `source_removed`. A parent in the pass that omits its declared child gives that child and everything under it
  the new reason `symbol_removed`, replacing a filesystem reason it already carries. A parent missing from the
  pass, or a cycle, changes nothing. If the file later goes missing, a `symbol_removed` symbol takes the
  filesystem reason. A marker is written only when it differs. Files, folders and repos keep today's path rule.
- The pass judges the edges it reads, with no timestamps. A watched create or edit triggers the pass once its
  writes are published, and a recovery pass runs about every 30 minutes while watching, whatever
  `index_interval` is; a pass that reads a half-applied edit is corrected by the next.
- Exclude entities marked `symbol_removed` before counting and paging `code_impact` dependents and when
  selecting exact symbol seeds for `code_context`, `code_callers`, `code_callees` and `code_impact`. If every
  exact match is excluded, return a miss. Preserve existing visibility for other stale reasons and allow direct
  lookup by full handle. Both readers already read the entity, so no read is added.
- Engine-computed callers/callees relations and impact counts still include a marked caller (semengine issue).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A function or method deleted from a file that still exists is marked stale once the file is reindexed.**
  It is kept in the graph, and comes back live if the code returns. Nothing new is stored to decide it.
- **The reason follows the file.** A function whose file was deleted stays findable (marked by how the deletion
  was seen); if the file comes back without it, it stops being found; deleted again, it is findable again.
- **When the evidence is incomplete, nothing changes.** If the pass cannot see a parent between the symbol and
  its file, the symbol is neither marked nor cleared on that pass.
- **Edits are re-checked right away, with a 30-minute backstop.** A removed or restored function is usually
  updated seconds after the edit, even with periodic indexing off; one caught half applied is fixed within about
  30 minutes, and may be briefly hidden or shown until then.
- **Code answers stop naming a symbol removed from a file that still exists**: the dependents list and the
  matches for a symbol name leave it out, so a name that only matches removed code reads as not found. A symbol
  whose whole file was deleted stays findable and ranked lower, as today, and can still appear among dependents.
  Asking by full handle still returns either.
- **Callers/impact counts computed inside semengine may still include a removed caller**, and **C++ namespace or
  class members stay unjudged** (no parent link); an issue is filed for each.

## Non-goals

- The restart gap (#336): an edit made while semsource was down waits for a full reindex.
- Search and natural-language results (keep today's demotion); retracting a removed symbol's edges; any ID or
  retention change. No reseed.

## Consumers

SemTeams and SemDragon agents through `code_impact` / `code_context`; the scorecard regrade #387 runs after this.
