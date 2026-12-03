# Design

## Context

- The MCP gateway forwards each fusion tool as `{"query": ...}` and returns the reply verbatim
  (`processor/mcp-gateway/query_tools.go:126`); every tool takes only `query` (`QueryInput`, `:18`).
- code-context decodes a `fusion.Request`, fills `Want` per verb (`processor/code-context/component.go:437`) and, when
  the caller sent no `Scope`, sets it to `{org}.{platform}.{system}.{domain}` for every boot source system and lens
  domain (`:418`). The engine applies `Scope` to NL resolution only; symbol and prefix modes ignore it
  (`semengine pkg/fusion/contract.go`, `Request.Scope`). Symbol seeds pass through `exactSeedClient`
  (`exact_seed.go`), which already hydrates every seed to filter it.
- The entity ID's third segment is the source system (`entityid.Build`, `entityid/entityid.go:71`): one per repository
  source, branch- or version-scoped where the source is (`BranchScopedSlug`, `VersionScopedSlug`). The engine puts the
  ID on each node as `handle` (`contract.go`, `Node.Handle`) and tells external callers never to parse it; SemSource
  minted it and already reads its segments in the gateway (`graph_matches.go:237`).
- Relations are capped at 12 per role in the order the edge read returns them (`engine_lens.go:32`, `:484`). `Ref`
  carries name, path, fragment and line, no handle. The impact facet returns counts only.
- Test code carries the presence marker `code.artifact.test` (`source/ast/predicates.go:37`); NL ranking demotes it.
- `Budget.MaxNodes` (default 20) bounds nodes; `Want` empty means body and relations; a non-empty `Want` is taken
  literally (`contract.go` `wantSet`; body at `engine_lens.go:363`, relations at `:410`), and no `Want` value means
  "no facet".
- The docs lens routes a dotted `web` entity ID to prefix mode (`source/fusion/lens/docs/docs.go:54`); the code lens
  routes any dotless-path single token to symbol mode (`source/fusion/lens/code/code.go:40`), so a code handle misses.

## Goals / Non-Goals

Goals: an agent in one repository can tell where every node is from and ask about that repository alone; it can read
every direct dependent of a symbol, production first; a search costs headings unless the agent asks for bodies.
Non-goals: as in `proposal.md`.

## Decisions

### D1 Repository identity (recommended: A)

A. `repository` is the entity ID's system segment (`github-com-c360studio-semsparql`), added by the MCP gateway to
every node, dependent and `graph_search` match from its handle or ID; the argument takes the same value, exact match.
An unknown value is a tool error (`invalid`, not retryable) listing the boot source systems. The fusion HTTP replies
are unchanged. B. The project name (`semsparql`): readable, but not unique across organisations, branches or
versions, and it needs a lookup table the gateway does not have. C. Ask SemEngine for a node field: blocks beta.13.

### D2 What `repository` scopes (recommended: A)

A. Seed resolution only. code-context accepts `repository` beside the `fusion.Request` fields: NL narrows the default
scope to that system's prefixes; symbol, path and prefix seeds outside it are dropped at the existing seed decorators.
Dependents and relations stay unscoped, each entry naming its repository. A `repository` together with an explicit
`scope` is refused (`invalid_request`). B. Also filter dependents: hides the cross-repository breakage `code_impact`
exists to show.

### D3 Direct dependents (recommended: A)

A. A new code-lens verb `dependents` (`code.v1.dependents`, `POST /code-context/dependents`) resolves the query as
`impact` does, then per seed reads incoming edges for the lens's reverse predicates (caller, extended_by,
implemented_by, referenced_by, embedded_by) and hydrates their sources. Entries `{role, name, kind, path, line, handle,
repository, test}` are ordered production before test, then repository, path, line, role; paged by `offset` (default 0) and
`limit` (default 25, 1–100), with `total` and `next_offset` (absent on the last page); `tests: false` drops test
entries before paging and from `total`. The reply carries `contract_version: "1"`. MCP `code_impact` calls `impact`
with `want: [body, impact]` and `dependents`, and returns the impact reply with a top-level `dependents` list per
seed. A seed with more than 2,000 incoming edges hydrates the first 2,000 and says `complete: false` (`// shortcut:`).
B. File a SemEngine ask for ordered, paged relations with handles and wait: not in beta.13; filed anyway as a
follow-up so the projection can move upstream.

### D4 Result size (recommended: A)

A. `code_search` and `doc_context` default to no bodies, 20 nodes; `bodies: true` restores them. They and
`code_context` take `limit` 1–50 (`Budget.MaxNodes`; on `code_impact`, `limit` pages dependents, D3); `code_context`
and `code_impact` keep bodies. `want: ["relations"]` would drop bodies but add up to 60 refs a node, so code-context sends a `Want` naming no facet (`"none"`), which the
engine takes literally today; a test pins that it yields nodes with name, kind, path, lines, fragment and handle, and
a SemEngine issue asks for a documented nodes-only request (`// shortcut:` until it lands).
B. Keep 20 full bodies by default and add the arguments as opt-in: no client cost changes unless it asks. C. Default
`limit` 10 with bodies: the trial's answers sat at positions 9 and 15, so 10 loses one.

### D5 Following a handle (recommended: A)

A. The code lens routes a valid 6-part ID whose domain is a code domain to prefix mode, and the path decorator passes
it through, so `code_context` with a handle answers that entity with its body, as `doc_context` does for passages.
B. Follow-up by name plus `repository` only: ambiguous across packages.

## Risks / Trade-offs

- D4 changes the default for every MCP client: an agent that read bodies from `code_search` gets headings; the tool
  description says how to get bodies. The "none" want depends on engine behaviour SemSource does not own; the pinned
  test fails on a pin bump that changes it.
- D3 adds one edge read per reverse predicate per seed and a hydration of every dependent (bounded at 2,000 per seed);
  `code_impact` on a hub symbol costs more than today's capped list.
- D1 exposes a slug, not a friendly name; a branch-scoped source shows its branch in it.

## Migration Plan

None for stored data. The MCP surface changes in three PRs (#529, #534, #539); each updates its tool descriptions
(`mcp-gateway-contract` "Signal guarantees are stated truthfully") and ROADMAP's beta.13 notes.

## Open Questions

Each decision above names its recommended option; approving accepts all five unless another is named.
