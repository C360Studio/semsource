# MCP read tools name and scope a repository, list every dependent in pages, and let the caller size a search

Approved-by:

Track: design (adds Requirements to `mcp-gateway-contract` and `fusion-gateway`, and changes the read-tool surface every
MCP client sees).

## Why

The beta.12 dogfood trial on the mini (six repositories in one instance) found three faults in the read-tool contract:
a node names no repository and no read tool can be limited to one (#529); `code_impact` shows 12 direct dependents per
role in path order, so `NewDecoder`'s 12 are all tests and its four production callers are missing, with no way to
read the rest (#534); `code_search` and `doc_context` return 20 full bodies, 20–52 KB a call (#539). They change one
contract, so they are designed together here and implemented as three units.

## What Changes

- Every node a read tool returns names its `repository`; `code_search`, `code_context`, `code_impact` and
  `doc_context` take an optional `repository` that limits which symbols or passages the question starts from (#529).
- `code_impact` lists every direct dependent of each symbol it resolves, production code before tests, in pages of
  `limit` from `offset`, each entry with its handle and repository; `tests: false` leaves tests out (#534).
- `code_search` and `doc_context` return names, paths, lines and headings without bodies unless asked
  (`bodies: true`); they and `code_context` take `limit` (1–50). A node's handle passed as the query to
  `code_context` or `doc_context` answers that one node with its body (#539).
- Consumers: agents on MCP (SemEngine, SemTeams sessions); SemDragon reads the same code-context HTTP routes, where the
  fusion verbs' replies are unchanged and the `repository` request field and `dependents` verb are additive.

## Capabilities

`mcp-gateway-contract`: five ADDED requirements. `fusion-gateway`: three ADDED requirements.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another. Options are in `design.md`.

- A node's repository is shown as SemSource's source identity, for example `github-com-c360studio-semsparql`, the
  same value the `repository` argument takes; an unknown value is refused with the list of known ones (D1).
- `repository` limits where a question starts, not what it reports: impact dependents and relations from other
  repositories are still listed, each naming its repository, so a cross-repository break stays visible (D2).
- SemSource lists dependents itself from the graph's edges, instead of waiting for SemEngine to page its relations;
  `code_impact` no longer returns the 12-per-role `relations` on its nodes, since the new list replaces them (D3).
- `code_search` and `doc_context` stop returning bodies by default (still 20 results); an agent that wants bodies asks
  for them or follows a handle. This changes the default every current MCP client gets (D4).
- To ask for nodes without bodies, SemSource relies on undocumented SemEngine behaviour (a facet list naming neither
  body nor relations), pinned by a test and filed upstream as a framework ask (D4).
- A code handle passed to `code_context` is answered as that one entity, as a docs handle already is (D5).

## Non-goals

Scoping `graph_search` (its substrate request takes no scope; its matches gain `repository` only); paging the impact
closure itself (counts stay counts); handles on `relations` refs in `code_context` (SemEngine's `Ref` has none; a
framework ask); excerpts of bodies (the gateway does no body arithmetic, `fusion-gateway`); changes to SemEngine.
This PR carries only these documents; the code lands in #529, #534 and #539.
