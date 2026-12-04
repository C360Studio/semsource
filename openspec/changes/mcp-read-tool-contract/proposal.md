# MCP read tools name and scope a repository, page every dependent, and let the caller size a search

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:afe094e1b86a

Track: design (adds Requirements to `mcp-gateway-contract` and `fusion-gateway`, modifies two, and changes the
read-tool surface every MCP client sees). Revised to the judge's rulings of 2026-12-03 on PR #548 (comments
7379947335 and 7380139115).

## Why

The beta.12 dogfood trial on the mini (six repositories in one instance) found three faults in the read-tool contract:
a node names no repository and no read tool can be limited to one (#529); `code_impact` shows 12 direct dependents per
role in path order, so `NewDecoder`'s 12 are all tests and its four production callers are missing, with no way to
read the rest (#534); `code_search` and `doc_context` return 20 full bodies, 20–52 KB a call (#539). They change one
contract, so they are designed together here and implemented as three units.

## What Changes

- Every node, dependent and `graph_search` match that has an entity ID names its `repository`; `code_search`,
  `code_context`, `code_impact` and `doc_context` take an optional `repository` that limits which symbols or passages
  the question starts from, applied before the engine's candidate limit (#529).
- `code_impact` lists every direct dependent of each seed it returns, production code before tests, in pages of
  `limit` from `offset`, each entry with its handle and repository (#534).
- `code_search` and `doc_context` take `limit` (1–50, default 20) and `bodies`. When `bodies` is omitted, discovery
  returns headings and an exact passage handle passed to `doc_context` requests its body. A full handle passed as the
  query to `code_context` or `doc_context` answers that one entity (#539).
- Consumers: agents on MCP (SemEngine, SemTeams sessions); SemDragon reads the same code-context HTTP routes, whose
  replies are unchanged unless a request carries the new `repository` or dependents-page fields, or its query is an
  exact handle, which now resolves to that one entity.

## Capabilities

`mcp-gateway-contract`: five ADDED requirements. `fusion-gateway`: five ADDED requirements and two MODIFIED
("Impact names its dependents", "Successful fusion semantics remain unchanged").

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another. Options are in `design.md`.

- A node's repository is shown as SemSource's source identity, for example `github-com-c360studio-semsparql`, the
  same value the `repository` argument takes; an unknown value is refused for good, with the list of known ones (D1).
- `repository` limits where a question starts, not what it reports, and it is applied before the engine keeps its 40
  best candidates on both `code_search` and `code_context`, so an in-repository `Start` ranked 41st overall is still
  found; dependents from other repositories stay listed, each naming its repository (D2).
- `code_impact` pages every direct dependent from the seeds the impact request already returns, production first, with
  no cutoff; an incomplete or failed read is reported, not hidden. Its nodes no longer carry the 12-per-role
  `relations`; the HTTP impact route keeps them when no page is asked for (D3).
- `code_search` and `doc_context` stop returning bodies by default (still 20 results); an agent asks for bodies or
  follows a handle. The server still loads bodies (and no relations) and the MCP boundary leaves them out. This
  changes the default every current MCP client gets (D4).
- A full handle passed to `code_context` or `doc_context` is answered as exactly that entity, with its body when it
  loads, even though `doc_context` otherwise leaves bodies out; this also changes the HTTP routes' answer to such a
  query (D5).

## Non-goals

Scoping `graph_search` (its substrate request takes no scope; its matches gain `repository` only); a repository on
`relations` refs (SemEngine's `Ref` has no ID); paging the impact closure itself (counts stay counts); sizing
`code_context`; excerpts of bodies (the gateway does no body arithmetic); changes to SemEngine. This PR carries only
these documents; the code lands in #529, #534 and #539, and #539 archives the change.
