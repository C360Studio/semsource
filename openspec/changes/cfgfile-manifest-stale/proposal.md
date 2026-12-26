# A dependency a manifest stops declaring goes stale

Approved-by:

Track: design (modifies an `entity-staleness` Requirement and adds one ("A declared entity a live manifest
stops listing goes stale"), changes the staleness pass and the config source's publish and trigger timing).
Scope: #421, option B of #393: mark stale what a manifest that still exists stops declaring.

## Why

Since #393 a dependency removed from a `go.mod`, `package.json`, `pom.xml` or `build.gradle` that still exists
loses the manifest's edge but stays live, so `graph_search` for its name keeps returning it unmarked after it
is gone. Versions are facts since #393, so this is removal only, not every past version.

## What Changes

- Every entity a manifest declares (dependency, POM module, Dockerfile base image) carries a typed
  `source.config.declared-by` reference to its manifest's entity. The pass already groups entities by manifest
  path; for a manifest that is present, a child whose declaring manifest entity is in the pass and does not list
  it gets the new reason `declaration_removed`; one it lists is cleared; one whose manifest entity the pass did
  not see is left as it is. A failed parse publishes nothing, so it is no evidence. If the manifest is later
  deleted, the child takes the filesystem reason, as `symbol_removed` does.
- A Dockerfile becomes one `config.dockerfile` entity listing its base images (`config.requires`), so an image
  dropped from a `FROM` line has a manifest to judge it by (decision 2).
- The config source triggers the pass for its root after a watched create or modify, once its publishes and
  their reconciles have settled (as the AST source does since #458). Delete keeps its immediate trigger.
- The first publish after a start reconciles each manifest's own entity (not its children), so a dependency
  removed while SemSource was down loses its edge and the settled seed sweep marks it (decision 3).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A dependency removed from a manifest that still exists is marked stale** (`declaration_removed`) once the
  edit is picked up, usually seconds after the save. It stays in the graph, ranked lower like any stale entity,
  and comes back live if the dependency is added again. This replaces today's documented "retained live".
- **Dockerfiles get their own entity (recommended), or images stay unjudged.** Recommended: a Dockerfile entity
  lists its base images, so switching `FROM node` to `FROM golang` marks the `node` image. It is a new entity
  type in search results, about 40 lines. The alternative leaves a dropped image live and records it as a
  known limit with an open issue (design.md Q1).
- **A dependency removed while SemSource was down is caught at the next start (recommended), or at the next
  edit.** Recommended: each start reconciles every manifest's own entity once, one extra graph round trip per
  manifest (dozens per repository, not per dependency). The alternative keeps today's no-reconcile start, so
  such a dependency stays live until that manifest is edited again (design.md Q2).
- **Entities orphaned before this ships stay live.** They have no `declared-by` link and are never republished,
  so nothing judges them; a clean reseed clears them. No reseed is required by this change.
- **When the evidence is incomplete, nothing changes**: a manifest the pass did not see, or a reconcile that
  failed, leaves its children as they are until the next edit or start.

## Non-goals

- A recovery timer like the AST source's 30-minute pass; identity changes; retracting edges; `watch: false`
  sources (a frozen snapshot is never swept).

## Consumers

Agents using `graph_search` / GraphRAG over config entities (SemTeams, SemDragon); the dogfood mini.
