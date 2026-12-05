# Design

## Context

- The MCP gateway forwards each fusion tool as `{"query": ...}` and returns the reply verbatim
  (`processor/mcp-gateway/query_tools.go:126`); every tool takes only `query` (`QueryInput`, `:18`).
- code-context decodes a `fusion.Request`, fills `Want` per verb (`processor/code-context/component.go:437`) and, when
  the caller sent no `Scope`, sets it to `{org}.{platform}.{system}.{domain}` for every boot source system and lens
  domain (`:418`). The engine resolves `resolveLimit = 40` candidates (`semengine pkg/fusion/engine_lens.go:31`,
  `:116`) and applies `Scope` to NL resolution only (`retrieval.go:190`). Symbol seeds pass through
  `exactSeedClient` (`exact_seed.go`), path seeds through `pathSeedClient` (`path_seed.go`).
- The entity ID's third segment is the source system: one per repository source, branch- or version-scoped where the
  source is. The pinned `message.ParseEntityID` (`semengine message/types.go:13`) returns it as `System`
  (`pkg/types/entity_id.go:96`). The engine puts the ID on each node as `handle`; `fusion.Ref` carries no ID.
- Relations are capped at 12 per role in edge-read order (`engine_lens.go:32`, `:484`); the impact facet returns
  counts only. The code lens declares its impact predicates as every edge spec but `contains`
  (`source/fusion/lens/code/code.go:80`); one `Neighbors` read takes them together (`engine_lens.go:466`).
- Test code carries the presence marker `code.artifact.test` (`source/ast/predicates.go:37`).
- `Budget.MaxNodes` (default 20) bounds nodes. The docs lens routes a dotted `web` ID or prefix to prefix mode
  (`source/fusion/lens/docs/docs.go:54`); the code lens sends a dotted token to symbol mode (`code.go:40`), so a code
  handle misses today.

## Goals / Non-Goals

Goals: an agent in one repository can tell where every identifiable node is from and ask about that repository alone;
it can read every direct dependent of a symbol, production first; a search costs headings unless the agent asks for
bodies. Non-goals: as in `proposal.md`.

## Decisions

### D1 Repository identity (decided: A)

A. `repository` is `message.ParseEntityID(id).System`, derived once per entry: code-context sets it on each
dependent it lists (D3) and the MCP gateway passes that through, deriving it only for the nodes and `graph_search`
matches it projects. The argument takes the same value, exact match. A value naming no configured boot
source system is a permanent input error (`invalid`, not retryable) listing the configured systems. No new parser, no
project-name mapping. B. The project name: not unique across organisations, branches or versions.

### D2 What `repository` scopes, and when (decided: A)

A. Seed resolution only, in every mode, before the candidate limit. code-context accepts `repository` beside the
`fusion.Request` fields. NL: the default scope narrows to that system's prefixes, which the substrate applies before
ranking. Symbol: for symbol queries, filter candidate IDs by system before applying the limit on both search and answer
paths. Preserve folded matches for search and the existing byte-exact title check for answer verbs. A repository
decorator wraps the client both engines use (`engineFor`, `component.go:397`; `search` bypasses `exactSeedClient`),
resolves symbol candidates without the 40-candidate cut and keeps `Limit` after filtering, so the first
in-repository `Start` ranked 41st overall is a seed for `code_search` and `code_context` alike. Path: `pathSeedClient` builds candidates for
that system only. Prefix: a prefix whose system segment is another system resolves to nothing. `repository` beside a
non-empty `scope` is refused. Dependents keep every repository. B. Filter after resolve: a false miss at rank 41.

### D3 Direct dependents (decided: A)

A. No new verb or route. An impact request may carry a SemSource `dependents` page (`offset` default 0, `limit`
default 25, 1–100). For each seed handle in the impact reply, code-context makes one incoming `Neighbors` read over
the lens’s impact predicates together. It collects the distinct source IDs across those reads and hydrates them in
chunks of 50 IDs, with a shorter final chunk when needed. If a chunk fails, it continues with the remaining chunks. For
each seed, it keeps every hydrated entry and sets `complete: false` if any of that seed’s sources failed to hydrate.
Before paging, it orders that seed’s entries `{role, name, kind, path, line, handle, repository, test}` by
`test: false` first, then repository, path, line, role and handle. The reply adds a top-level `dependents` object
keyed by seed handle: `entries`, `total`, `offset`,
`next_offset` (absent on the last page) and `complete`. No cutoff: every dependent of a healthy, stable graph is
reachable by paging, a production caller past edge 2,000 included. A neighbors read that reports damaged entities, a
failed neighbors read (zero entries read included), or a source that does not hydrate sets `complete: false`. MCP
`code_impact` always sends a page and `want: [body, impact]`, so its nodes carry no `relations`. An HTTP impact
request without a page is byte-unchanged and keeps the capped reverse-role relations, whose per-role truncation
markers stay a recorded framework ask; "Successful fusion semantics remain unchanged" is qualified for the paged
reply's one added top-level field.
B. A separate `dependents` verb with its own resolution: a second resolve that can disagree with the impact seeds.

### D4 Result size (decided: A)

A. `code_search` and `doc_context` take `limit` 1–50 (default 20, `Budget.MaxNodes`) and `bodies`. When `bodies` is
omitted, discovery returns headings and an exact passage handle passed to `doc_context` requests its body. For
headings the gateway requests the supported body facet alone (`want: [body]`, so no relations are fetched to be
discarded), omits `body` from each node, and keeps every returned truncation and failure signal (`body_reason`,
`truncated`, `misses`, `unhydrated`, `deferred`). `bodies: true` sends today's request. `code_context` and
`code_impact` sizing is unchanged. B. Ask the engine for nodes without a body facet: no supported request exists.

### D5 Following a handle (decided: A)

A. A query that `message.ParseEntityID` accepts as a full ID in one of the lens's domains resolves as exactly one
seed through an entity read, under the `repository` scope; an absent handle is a miss, and a neighbour sharing its
prefix (`…Start` beside `…StartAll`, passage `…-1` beside `…-10`) is never a seed. Partial-prefix and path queries
keep their routes. This changes fusion-gateway resolution for an exact handle even without `repository` or a page.
A bare exact handle to `doc_context` returns the body (D4's default); a body is returned when hydration succeeds, and
otherwise the node keeps its `body_reason`.
B. Follow-up by name plus `repository` only: ambiguous across packages.

## Risks / Trade-offs

- D4 changes the default for every MCP client; the tool descriptions say how to get bodies. Bodies are still
  hydrated server-side; the trial measured reply bytes, not hydration, as the cost.
- D3 has no cutoff: a hub symbol's first page hydrates every direct dependent to sort them. Latency on hub symbols is
  unmeasured; #534 measures it (task 2.3).
- D2's symbol resolve without the 40-candidate cut reads every exact-name match once per scoped query.
- D1 exposes a slug, not a friendly name; a branch-scoped source shows its branch in it.

## Migration Plan

None for stored data. The MCP surface changes in three PRs (#529, #534, #539); each updates its tool descriptions
(`mcp-gateway-contract` "Signal guarantees are stated truthfully") and ROADMAP's beta.13 notes.

## Open Questions

None open: D1–D5 carry the judge's rulings of 2026-12-03 on PR #548 (comments 7379947335 and 7380139115), pending
approval at this digest.
