# A code miss does not suggest a name that only removed code carries

Approved-by:

Track: quick (modifies one `fusion-gateway` Requirement; no new Requirement, exported surface, boot path or gate file).

## Why

#606, found in the SemEngine dogfood trial on the mini (beta.15), 2026-12-08: `code_context {"query":
"invalidQueryRequest", "repository": "github-com-c360studio-semengine"}` is a miss, which is right since #458 (the
function was deleted from a file that still exists, so it is marked `symbol_removed`). But its `did_you_mean` is
`["invalidQueryRequest", "InvalidQueryRequest"]`, and `queryRevision` suggests `["queryRevision"]`. The first
suggestion is the name just asked for, which reads as "it exists, try again", and asking again misses again. The
engine builds `did_you_mean` from the name index, which still holds the marked symbol. The second suggestion,
`InvalidQueryRequest`, is live and is the function that replaced it: that one is a good answer.

## What Changes

- The exact-seed client of the code lens (`exactSeedClient`, serving `code_context`, `code_callers`,
  `code_callees` and `code_impact`) filters the engine's name suggestions: a suggested name stays only when the
  same request would answer it, that is, an exact symbol resolve of that name, under the request's repository,
  finds at least one entity not marked `symbol_removed`. #606's first call then suggests `["InvalidQueryRequest"]`
  and its second suggests nothing.
- A failed read while checking a suggestion fails the suggestion read, which the engine already turns into an
  empty `did_you_mean` (it claims nothing). The miss itself is unchanged.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Leave the removed name out; do not say "removed" in the miss (recommended).** The miss stays a plain miss with
  fewer suggestions. Saying "this symbol was removed" would need a new field on the engine's `Miss` contract,
  which is SemEngine's, for one case; a full handle already reaches the removed entity.
- **A suggestion must answer under the request's repository (recommended).** With `repository` set, a name live
  only in another repository is dropped too, because asking it again in that repository misses the same way #606
  does. The other option checks removal only and keeps those names, which still sends the caller round again.
  Without `repository`, nothing changes for them.
- **A miss may carry fewer than five suggestions.** The filter asks the index for the usual five and drops; it
  does not read further to refill the list.

## Non-goals

- `search` misses and the docs lens: search keeps removed symbols in its recall, so its suggestions stay as they
  are; doc titles are not code symbols.
- A removal note on the miss, or any change to the engine's `Miss` type (SemEngine's contract).
- Engine-computed relations and impact counts that still include a removed symbol (C360Studio/semengine#899).

## Consumers

SemTeams and SemDragon agents through the `code_*` MCP tools, which read `misses[].did_you_mean`; nothing under
`ui/` reads it.
