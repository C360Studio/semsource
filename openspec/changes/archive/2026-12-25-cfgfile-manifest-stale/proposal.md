# A dependency a manifest stops declaring goes stale

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:66039bb7f4c3

Track: design (modifies an `entity-staleness` Requirement and adds one, modifies an `entity-publish-integrity`
Requirement; changes the staleness pass and the config source's publish and trigger timing).
Scope: #421, option B of #393: mark stale what a manifest that still exists stops declaring.

## Why

Since #393 a dependency removed from a `go.mod`, `package.json`, `pom.xml` or `build.gradle` that still exists
loses the manifest's edge but stays live, so `graph_search` for its name keeps returning it unmarked after it
is gone. Versions are facts since #393, so this is removal only, not every past version.

## What Changes

- Every manifest file becomes one `config.manifest` entity whose ID depends only on the source and the file's
  relative path. Each successful parse lists, with `source.config.declares`, every other entity that parse
  produced (the module/package/project root, dependencies, POM modules, Dockerfile base images), even when the
  list is empty. A failed parse publishes nothing, so it is no evidence.
- For a manifest that is present, the staleness pass judges each config entity carrying that path against that
  manifest entity: listed → a marker other than `source_removed` clears; not listed → `declaration_removed`;
  manifest entity not seen by the pass → no change. A historical parent's edges are never evidence, so a root
  renamed away (a `package.json` `name` change) and a child dropped in the same save are both marked. If the
  manifest is later deleted, its entities take the filesystem reason, as `symbol_removed` does.
- The config source triggers the pass for its root after a watched create or modify, once its publishes and
  their reconciles have settled (the AST source's pattern since #458). Delete keeps its immediate trigger.
- On a watching config source, the first publish after a start of each manifest entity and module/package/
  project root is reconciled on every successful parse, an empty declaration set included; other entities keep
  the first-pass skip. The `entity-publish-integrity` first-pass rule gains this one exception.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A dependency removed from a manifest that still exists is marked stale** (`declaration_removed`) once the
  edit is picked up, usually seconds after the save. It stays in the graph, ranked lower like any stale entity,
  and comes back live if it is declared again. This replaces today's documented "retained live".
- **Each manifest file appears as one entity of its own** (title: its relative path). This is what makes a
  Dockerfile's base images judgeable too, so `FROM node` changed to `FROM golang` marks the `node` image
  (design.md Q1, recommended (a)); the alternative leaves images unjudged as a known limit with an open issue.
- **A dependency removed while SemSource was down is caught at the next start** (design.md Q2, recommended
  (a)): about two extra graph round trips per manifest per start, dozens per repository, not per dependency. The
  alternative leaves it live until the manifest's next edit, as a known limit with an open issue.
- **Re-creating a deleted manifest clears only what it declares again**; anything it no longer declares moves
  from the filesystem reason to `declaration_removed`.
- **Entities orphaned before this ships stay live** until their manifest's next successful parse: an orphan
  whose path still has a manifest is marked then; one under a manifest that was itself removed keeps today's
  path rule. No reseed is required.
- **When the evidence is incomplete, nothing changes**: a manifest entity the pass did not see, or a reconcile
  that failed, leaves its entities as they are until the next edit or start.

## Non-goals

- A recovery timer like the AST source's 30-minute pass; identity changes to existing entities; retracting
  edges; `watch: false` sources (a frozen snapshot is never swept and keeps the first-pass skip).

## Consumers

Agents using `graph_search` / GraphRAG over config entities (SemTeams, SemDragon); the dogfood mini.
