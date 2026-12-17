# M5 Consumer Integration Guide

Instructions for connecting SemSpec and SemDragon to SemSource's graph.

## Overview

Query consumers use SemSource's graph directly via NATS request/reply endpoints or GraphQL. No
WebSocket client setup, FederationProcessor registration, or bridge processor is required for that
query path. The raw WebSocket stream remains available for stream-oriented consumers such as
federation, fan-out, or live UI updates, but SemSource's governed query contract is the graph
read surface.

### Internal pipeline (SemSource)

```
Source Processors → graph.ingest.entity → graph-ingest → ENTITY_STATES KV
                                                               |
                                                          graph-index → KV indices
                                                               |
                                                          graph-query ← graph.query.*
                                                               |
                                                          graph-gateway ← /graph-gateway/graphql
```

### Consumer integration

```
[SemDragon/SemSpec] → graph.query.status          (gate on "ready")
                    → graph.query.entity           (fetch entities by ID)
                    → graph.query.batch            (fetch several entities)
                    → graph.query.prefix           (page by ID prefix)
                    → graph.query.summary          (substrate graph counts)
                    → graph.query.sourceSummary    (SemSource source summary)
                    → graph.query.relationships    (traverse the graph)
                    → graph.query.pathSearch       (path queries)
                    → /graphql                     (rich queries; host access via ui profile :3000)
```

## Gating on Readiness

Before querying the graph, consumers must wait for SemSource to complete its initial seed pass.

### Option A: Do not consume the GRAPH stream

`GRAPH` is SemSource's ingest transport, not a read surface. Do not create any JetStream consumer on
it. It carries `graph.ingest.entity` only, its retention is workqueue, and graph-ingest is the consumer:
the server refuses any other. SemSource does not broadcast its status, source manifest or predicate
schema; earlier releases put them on `graph.ingest.status`, `graph.ingest.manifest` and
`graph.ingest.predicates`, where nothing read them (#468). Request `graph.query.status`,
`graph.query.sources` and `graph.query.predicates` instead, or use HTTP, and gate on Option B or Option C.

### Option B: Poll via NATS request/reply

Send a NATS request to `graph.query.status` and retry until the response contains
`"phase": "ready"`.

### Option C: Poll via HTTP

```
GET http://localhost:8080/source-manifest/status
```

Retry until `phase` is `"ready"`.

## Status Payload Schema

The status response is a JSON object:

```json
{
  "namespace": "myorg",
  "phase": "ready",
  "sources": [
    {
      "instance_name": "ast-source-0",
      "source_type": "ast",
      "phase": "watching",
      "entity_count": 1842,
      "error_count": 0
    },
    {
      "instance_name": "doc-source-0",
      "source_type": "docs",
      "phase": "watching",
      "entity_count": 37,
      "error_count": 0
    }
  ],
  "total_entities": 1879,
  "timestamp": "2026-03-19T10:22:04Z"
}
```

### Aggregate phases

| Phase | Meaning |
|-------|---------|
| `seeding` | Initial ingest in progress |
| `ready` | All sources completed initial ingest |
| `degraded` | Seed timeout fired before all sources reported |

### Per-source phases

| Phase | Meaning |
|-------|---------|
| `ingesting` | Performing initial ingest |
| `watching` | Watching for changes |
| `idle` | No watch configured |
| `errored` | Error encountered |

## NATS Query Endpoints

All endpoints use NATS request/reply. Send a JSON request body; receive a JSON response.

| Subject | Description |
|---------|-------------|
| `graph.query.entity` | Fetch a single entity by 6-part ID |
| `graph.query.entityByAlias` | Resolve an entity by alias |
| `graph.query.byName` | Resolve a name/title to ranked entity IDs (deterministic symbol lookup) |
| `graph.query.batch` | Fetch multiple entities |
| `graph.query.relationships` | Fetch edges for an entity |
| `graph.query.pathSearch` | Traverse paths between two entities |
| `graph.query.hierarchyStats` | Summarize hierarchy shape |
| `graph.query.prefix` | Page entities by ID prefix |
| `graph.query.spatial` | Spatial query surface |
| `graph.query.temporal` | Temporal query surface |
| `graph.query.semantic` | Semantic query surface |
| `graph.query.similar` | Similarity query surface |
| `graph.query.globalSearch` | Global graph search |
| `graph.query.summary` | Graph summary counts |
| `graph.query.searchGraph` | Search graph result expansion |
| `graph.query.status` | Current ingestion status (same as HTTP) |
| `graph.query.sources` | Configured source manifest |
| `graph.query.predicates` | Predicate schema grouped by source type |
| `graph.query.sourceSummary` | SemSource source-manifest summary — namespace, phase, entity-ID format, domain counts, predicate schema |

The structural graph subjects are served by `graph-query`. The SemSource-specific status, source,
predicate, and source-summary subjects are served by `source-manifest`.

> **Behavior change (2026-07-31) — read this if you call `graph.query.summary`.**
> `source-manifest` previously *also* subscribed to `graph.query.summary`, alongside `graph-query`.
> Both run in one SemSource process, so the reply was a race between two entirely different payload
> shapes; if you were receiving SemSource's `SummaryPayload` there, you were receiving it by luck,
> not by contract — this guide has always listed `graph.query.summary` as a `graph-query` subject.
>
> `graph.query.summary` now deterministically returns the substrate's `SummaryData` (entity-type
> aggregation + predicate counts). If you want the SemSource summary — namespace, phase,
> entity-ID format, per-domain counts, predicate schema — use **`graph.query.sourceSummary`** or the
> unchanged `GET /source-manifest/summary`.

**Namespace note.** `graph.query.*` is a SemStreams-owned namespace. The four SemSource subjects
above (`status`, `sources`, `predicates`, `sourceSummary`) name SemSource concepts the substrate does
not define, so none is contested at the pinned target — and an automated gate now fails CI if any
SemSource subscription overlaps the declared substrate query surface. They are deliberately left in
place: they are working documented contracts, and renaming them would be a breaking change bought for
tidiness rather than correctness.

Compatibility note: SemStreams beta.144 still routes GraphQL `capabilities` queries to
`graph.query.capabilities`, but the beta.144 graph-query handler table does not register that
responder. SemSource should not be treated as advertising that subject until the upstream
route/responder contract is aligned.

### Fused code_context / doc_context (agent consumers)

Consumers that want a source-first answer rather than raw triples — an agent assembling context —
should prefer the **fusion gateway** over hand-composing `graph.query.*` walks. It resolves a query,
expands structure, hydrates verbatim bodies, and returns one ranked answer with the same
readiness/provenance envelope. Subjects: `code.v1.<verb>` (code) and `docs.v1.<verb>` (docs), verbs
`context`/`callers`/`callees`/`impact`/`file`/`search`; also over HTTP at `/code-context/<verb>`. See
the "Fused Code & Doc Context" section of the root README for the request/response shape.

## HTTP Endpoints (ServiceManager, default :8080)

Use HTTP as a fallback when NATS is not directly accessible:

| Endpoint | Description |
|----------|-------------|
| `GET /source-manifest/status` | Ingestion status |
| `GET /source-manifest/sources` | Configured source manifest |
| `GET /source-manifest/predicates` | Predicate schema |

## GraphQL Gateway

A GraphQL interface is served by the `graph-gateway` component through the SemStreams
ServiceManager route `/graph-gateway/graphql`. Reach GraphQL from the host via the `ui`
profile, where Caddy exposes the same-origin operator route on `:3000`:

```
GET/POST http://localhost:3000/graphql      # docker compose --profile ui up
```

Inside the Docker network, use `http://semsource:8080/graph-gateway/graphql`. This is the
recommended interface for complex or exploratory queries involving multiple entity types,
relationship traversal, and filtering.

## Multi-Instance SemSource

Multiple SemSource instances are a graph-substrate concern. Consumers do not merge raw streams.

When multiple SemSource instances run against the same or overlapping codebases:

- Deterministic 6-part IDs keep entity identity stable across runs.
- SemSource declares exact predicate ownership for `semsource.entity.v1`.

Consumers query graph state through `graph.query.*` or GraphQL. No consumer-side stream merge logic is
needed.

## What Consumers Do NOT Need

| Item | Reason |
|------|--------|
| WebSocket client (`input/websocket`) | Query consumers use `graph.query.*` or GraphQL |
| Bridge processor | No raw event stream needs to be bridged into consumer storage |
| `GRAPH_EVENTS` stream | Not exposed to query consumers |
| `GRAPH_MERGED` stream | Not exposed to query consumers |

## Headless Mode: Removed (ADR-0006)

SemSource no longer supports an embedded / host-shared runtime selector — it runs as one external
service (ADR-0006). It provisions and owns its own `GRAPH` stream and governed graph contracts;
consumers integrate over `graph.query.*` / GraphQL as described above and do **not** share JetStream
infrastructure with SemSource. Remove any `mode` key from `semsource.json`; strict loading rejects it
as an ordinary unknown field, and `SEMSOURCE_MODE` has no effect.

(The JetStream `PubAck`-wins-the-race footgun that the old headless boot-time guard checked
for only arose when a *host* owned the `GRAPH` stream; with SemSource owning its own stream
and binding only the explicit data-plane subjects, it no longer applies. The framework-level
subject-taxonomy concern behind it is tracked upstream as [semstreams#1143](https://github.com/C360Studio/semstreams/issues/1143).)

## SemSpec Integration Checklist

1. Choose a readiness gating strategy (NATS subscribe, NATS poll, or HTTP poll).
2. On `phase: "ready"`, begin querying via `graph.query.*` NATS subjects or HTTP.
3. Use `graph.query.entity` to resolve entities by 6-part ID.
4. Use `graph.query.batch`, `graph.query.prefix`, and `graph.query.summary` for bulk context loading.
5. Use `graph.query.relationships` to traverse edges between entities.
6. Use `/graphql` (host access via the `ui` profile on `:3000`) for complex multi-hop queries.

SemSpec's own processors (`source-ingester`, `ast-indexer`, `repo-ingester`, `web-ingester`)
continue publishing to their own `graph.ingest.entity` subject independently. SemSource graph
entities supplement the SemSpec graph — entity IDs do not collide because namespace prefixes differ.

## SemDragon Integration Checklist

1. Gate on `phase: "ready"` using any of the three options above.
2. Query source-graph entities (`code`, `git`, `docs`, `config`) via `graph.query.*`.
3. Make these entities available to quest tools and context builders that query ENTITY_STATES.
4. The `seeding` processor bootstraps agents/guilds independently — no changes needed there.

## Integration Test Outline

1. Start SemSource with a test config pointing at a small repo.
2. Subscribe to `graph.query.status` and wait for `phase: "ready"`.
3. Send a `graph.query.entity` request for a known entity ID; assert a valid response.
4. Send a `graph.query.prefix` request; assert pagination returns SemSource IDs.
5. Send a `graph.query.summary` request; assert SemSource entity and predicate counts are included.
6. Send a `graph.query.relationships` request; assert edges are present when the fixture has them.
7. Confirm `GET /source-manifest/status` returns matching phase and entity count.
