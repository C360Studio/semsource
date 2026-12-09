# A code miss does not suggest a name that only removed code carries

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:fd52eb137037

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
  `code_callees` and `code_impact`) offers symbol-name corrections on a miss. Of the engine's suggested names it
  skips the spelling that just missed. For each remaining candidate the code lens would route to an ordinary
  symbol lookup, it keeps the name if the existing exact resolver finds one eligible seed (byte-exact title, not
  marked `symbol_removed`) in the request's repository, or anywhere when no repository was given. It omits
  candidates routed as paths, handles or natural-language queries, using the lens's own routing (`ResolveMode`,
  `IsHandle`). #606's first call then suggests `["InvalidQueryRequest"]` and its second suggests nothing.
- With this repository's `go.mod` ingested, `code_context {"query": "github.com/c360studio/SemSource"}` takes the
  path route and misses; today the folded index suggests the module title `github.com/c360studio/semsource`,
  which takes the path route again and misses again. That candidate is a path, so it is omitted.
- A failed read while checking a suggestion fails the suggestion read, which the engine already turns into an
  empty `did_you_mean` (it claims nothing). The miss itself is unchanged.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Leave the removed name out; do not say "removed" in the miss (recommended).** The miss stays a plain miss with
  fewer suggestions. Saying "this symbol was removed" would need a new field on the engine's `Miss` contract,
  which is SemEngine's, for one case; a full handle already reaches the removed entity.
- **Only symbol-name corrections, checked under the request's repository (recommended; judge's wording, PR #656).**
  A suggestion is kept only when it is not the spelling that missed, the code lens would route it to an ordinary
  symbol lookup, and the exact resolver finds an eligible seed for it in the request's repository (anywhere
  without one). A name live only in another repository is dropped, because the scoped retry would miss. A path,
  handle or natural-language candidate is dropped even when it might answer in its own mode: this gives up a
  possible correction rather than run a speculative path, handle or semantic query for it.
- **A miss may carry fewer than five suggestions.** The filter asks the index for the usual five and drops; it
  does not read further to refill the list. Each checked symbol candidate costs one name-index resolve and
  at most one entity read per in-repository match until the first eligible one; this runs on misses only.

## Non-goals

- `search` misses and the docs lens: search keeps removed symbols in its recall, so its suggestions stay as they
  are; doc titles are not code symbols.
- A removal note on the miss, or any change to the engine's `Miss` type (SemEngine's contract).
- Engine-computed relations and impact counts that still include a removed symbol (C360Studio/semengine#899).

## Consumers

SemTeams and SemDragon agents through the `code_*` MCP tools, which read `misses[].did_you_mean`; nothing under
`ui/` reads it.
