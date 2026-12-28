---
name: query-pattern
description: Choose a declared SemSource MCP/HTTP operation or a typed graph query contract for a caller.
argument-hint: [access scenario or caller description]
---

# SemSource query access patterns

This deliberate fork describes SemSource's shipped adapters. The framework has no canonical graph
MCP front door; SemSource owns `processor/mcp-gateway` and its bounded tool contracts. Do not infer a
capability from protocol choice, a registry import, or an advertised operation name.

## Select an implemented operation

| Caller | Surface | Contract source |
| --- | --- | --- |
| Agent | SemSource MCP tools | `processor/mcp-gateway` and `openspec/specs/mcp-gateway-contract` |
| Local HTTP consumer | SemSource code/doc context, source/status routes | Owning processor and its tests |
| Internal graph consumer | Named typed adapter or declared `graph.query.*` operation | Exact pinned operation request/response and readiness contract |
| UI | Configured graph HTTP gateway (`/graph-gateway/graphql`) | Declared GraphQL schema (`entity`, `entitiesByPrefix`, `entitiesByPredicate`, `pathSearch`; unknown fields/introspection refused with HTTP 400) |
| Operator diagnosing state | Explicitly declared bucket or broker inspection | Owner's diagnostic contract; not a new application fallback |

For every caller, identify the operation's owner, source of answers, scope, result limit, hydration
behavior, freshness/readiness requirements, and error/partial-result contract. Use existing typed
adapters when the pin supplies them. SemSource's existing declared NATS operations remain supported
consumer contracts; raw KV reads must not silently replace a failed public query.

## Correctness before interface choice

- Exact entity state (`ENTITY_STATES`), materialized indexes (`PREDICATE_INDEX`, `INCOMING_INDEX`),
  word search (graph-lexical's in-memory index, readiness at
  `GRAPH_STATUS/graph-lexical`), and neural search (`EMBEDDING_INDEX`, tier 1) have different freshness
  signals. A source being ready does not establish that its indexes are ready. When a
  caller has a write revision (`ENTITY_STATES` KV revision from `entity.create`/`entity.patch`), pass
  `min_revision` on enveloped `graph.query.*` requests (`byName`, `predicate`, `entityByAlias`,
  `relationships`, `pathSearch`, `localSearch`, `globalSearch`, `searchGraph`, `mergedSearch`, `summary`); an index behind it
  refuses transient `revision_not_reached` (never waits) so the caller retries. The search verbs pass it to
  the word index. A key the verb's request does not define is refused invalid `invalid_request`, naming the key: send
  the typed request from `graph`, never a hand-built map with extra keys.
- Unavailable providers, transport errors, partial hydration, or `Deferred` are not absence findings.
  Unless `graph-query`'s `embedding_enabled` is `true` (it is `false` when left out, as in every SemSource
  composition on this pin), `semantic` and `similar` are refused with class `invalid` and code `not_enabled`.
  `spatial` and `temporal` are refused the same way: SemSource composes neither index (both are held in memory by
  SemEngine's `graph-index-spatial` and `graph-index-temporal`) and leaves `spatial_enabled` and `temporal_enabled` out.
- `localSearch`, `globalSearch` and `searchGraph` find entities by their words through graph-lexical (BM25,
  quoted phrases, `-` exclusions), not by meaning; entities without text (telemetry) gain nothing. With no
  word index composed they are refused transient `internal`. `globalSearch` reports unapplied question
  hints in `hints`; check `honoured` before trusting one.
- Apply source/taxonomy scope before result limits. Under ADR-102, taxonomy is segment four; a wildcard
  is not a literal prefix. Use complete admitted scopes, not broad search followed by post-limit filtering.
- Code/doc fusion and `graph.query.searchGraph` (`localSearch`/`globalSearch` in SemEngine) are distinct
  paths; qualify both when a consumer needs both. Fusion's `nl` resolve asks `graph.query.mergedSearch`
  (ranked IDs only, same merge as `searchGraph`; both wait at most 4 s, or `query_timeout_ms` when shorter, for
  the embedding search, then answer from words with `merge` not honoured), so at tier 1 fusion seeds can come
  from meaning; read the response's `provenance`.
- MCP does not automatically wrap GraphQL, provide durable audit, or admit generation. SemSource's
  neural retrieval (semembed) returns with 04C (#234); optional generation has a separate qualification
  contract.

## Verify against the pinned implementation

Read the matching capability spec and producer/consumer tests. For framework operations, inspect the
pinned SemEngine (`github.com/c360studio/semengine`, `graph.QueryVerbs()`) or SemStreams module directory;
ADR aspirations may exceed behavior shipped at that pin. The SETUP 03A crosswalk is in
`docs/testing/setup-03a/compatibility.md` and its evidence must not be generalized to untested operations.
