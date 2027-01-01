# SemSource

SemSource scrapes the pile of code, docs, configs, URLs, and media in your projects and turns them
into a live semantic knowledge graph (SKG) in [SemEngine](https://github.com/C360Studio/semengine).
Humans and agents can ask what exists, what changed, where something is used, and
whether the graph is ready without each tool inventing its own parser, cache, and rules.
SemSource will not beat `find` for a filename, `grep` for a known string, or `gopls` for Go
structure inside one checkout (who calls this, what implements this); language-server parity inside
one repository is a non-goal. It earns its keep when the answer depends on relationships, history,
provenance, or live state: docs and topic search, and questions that cross repositories, languages,
and kinds of thing (code, docs, config, commits).

Run it beside one project or many. Each instance emits stable IDs, provenance, and indexing intent, so
downstream tools can inspect impact, compare versions, or build UI views without reverse-engineering
the source files.

> **Public beta (`v1.0.0-beta.10`).** See [ROADMAP.md](ROADMAP.md) for what's in the beta, the known
> limitations, and what's coming next.
>
> **Media sources (`image`/`video`/`audio`) are alpha at best.** They ingest
> metadata-by-reference, but they have not been exercised recently and are not
> a current priority — expect rough edges, and open an issue if you depend on
> them. The code/docs/config/git/url paths are what the beta hardening (and
> the CI-executed [quickstart](docs/QUICKSTART.md)) actually covers.

## Prerequisites

SemSource runs on SemEngine and uses NATS JetStream/KV for graph
state, ownership, and query indices — so **a NATS server is always required**.

- **Docker** — the recommended path; `docker compose up` bundles NATS + SemSource (Tier 0 word
  search, no embedding service) and needs nothing else installed.
- To run the CLI **natively** instead: **Go 1.27.5+** (to build/install) and a reachable
  **NATS server** (JetStream enabled).
- `ffmpeg` / `ffprobe` on your `PATH` — only if you ingest `video` / `audio` sources.

## Quick Start

**Start here: [docs/QUICKSTART.md](docs/QUICKSTART.md)** — the documented
zero-to-first-query path: point SemSource at a repository (or several, with
explicit identity and the git-submodule case), watch it reach
`phase: ready`, run a first query, and connect an agent. It covers both
starts — Docker Compose (bundles NATS + Tier 0 word search) and the native
binary — plus a signal-keyed troubleshooting section. Its command blocks are
executed verbatim by CI against real fixture repositories, so the walkthrough
cannot silently drift from the product.

The rest of this README is the reference: source types, CLI flags, compose
profiles and ports, the config file, and the query/status API surfaces.

> **Picked up a stale image?** `docker compose up` reuses previously built/pulled images — use
> `docker compose up --build` (local changes) or `--pull always` (released images) to refresh.

## What It Does

SemSource ingests heterogeneous sources and maintains a continuously updated governed graph:

```
[Your Code] ─┐
[Your Docs] ─┤
[Config]    ─┼─→ [SemSource processors]
[URLs]      ─┤              │
[Media]     ─┘              ▼
                    graph.ingest.entity
                             │
                             ▼
                       ENTITY_STATES
                             │
                             ▼
                    graph-query / GraphQL
                             │
        ┌────────────────────┼────────────┐
        ▼                    ▼            ▼
     [Sem*]                [MCP]      [Your App]
```

Every entity gets a deterministic 6-part ID (`org.platform.system.domain.type.instance`), semantic
triples, provenance, and an indexing profile (`content`, `control`, `signal`, or `trace`). Query
consumers wait for `phase: "ready"` and then use NATS request/reply or GraphQL. The `ENTITY_STATES`
KV-watch WebSocket export (`put`/`delete`/`poisoned`/`synced` frames, convergent and folded per key;
[ADR-0001](docs/adr/0001-websocket-exports-raw-entities.md), [#262](https://github.com/C360Studio/semsource/issues/262))
is available for live-state consumers; it is not the primary governed query contract.

The configured `platform_id` is a stem (default `semsource`); SemEngine mints and retains the
effective deployment authority in `semengine_config_<org>_<stem>`. Upgrading from SemStreams
(`semstreams_config_<org>_<stem>`) or beta.161 requires fresh graph storage and re-ingestion
(startup refuses a populated `semstreams_config_*` bucket).
See the [SETUP 03A migration contract](docs/testing/setup-03a/compatibility.md) for exact pins and evidence.

## Source Types

| Type     | What it indexes                                             | Watch                |
| -------- | ----------------------------------------------------------- | -------------------- |
| `ast`    | Go, TypeScript, Java, Python, Svelte, Rust, C, C++ symbols  | fsnotify             |
| `git`    | Commits, authors, branches                                  | polling              |
| `repo`   | Full remote repo (clones and analyzes code + docs + config) | polling              |
| `docs`   | Markdown, plain text                                        | fsnotify             |
| `config` | go.mod, package.json, pom.xml, Dockerfile, etc.             | fsnotify             |
| `url`    | HTTP/S pages                                                | configurable polling |
| `s3`     | Document artifacts in an S3-compatible bucket               | prefix re-listing    |
| `image`  | PNG, JPG, etc. (metadata + optional thumbnails) — *alpha*   | fsnotify             |
| `video`  | Keyframe extraction via ffmpeg — *alpha*                    | fsnotify             |
| `audio`  | Audio metadata via ffprobe — *alpha*                        | fsnotify             |

The three media types are **alpha**: functional metadata ingestion, but not
recently exercised and outside the current hardening focus (see the note at
the top).

An `s3` source marks a deleted object's document stale, and clears the marker
of one that comes back, by naming in each staleness request only the changes
the graph has not yet shown, including changes made while SemSource was
stopped; a request names at most 2,000 objects, so a bulk deletion goes out in
parts. After the staleness service accepts a request, the source checks the
graph and sends what it has not yet taken again, waiting up to 16 poll
intervals between checks. It checks documents, not passages: a staleness pass
that fails part-way can leave a passage on the wrong side of its document's
marker until the next request from that bucket.

While an `s3` source's polls fail (expired credentials, a deleted bucket), its
status entry counts them in `error_count` and names the cause in `last_error`
(`WATCH_FAILED`), and the log carries one warning. The next poll that succeeds
clears both and logs the recovery.

`objects_skipped` in the same entry counts, by reason, the objects the last
completed listing found but did not ingest (such as an unsupported format, or an
empty or unreadable object). One that a later poll can read leaves the count.

## CLI Reference

```
semsource init [--quick]              Setup wizard — creates semsource.json
semsource run [--log-level debug]     Start the ingestion engine
semsource add <type> [flags]          Add a source
semsource remove [--index N]          Remove a source
semsource sources                     List configured sources
semsource validate                    Check config without starting
semsource version                     Print version and commit
```

### Managing Sources

```bash
# Add sources (non-interactive)
semsource add ast --path ./src --language go
semsource add repo --url https://github.com/org/repo --branch main
semsource add docs --paths "docs/,README.md"
semsource add url --urls "https://api.example.com/docs" --poll-interval 10m

# Explicit identity (--project/--version, ast and repo): the same project at
# two versions is what lights up code_changes version diffs
semsource add ast --path ./deps/depA-1.9.0 --project depA --version 1.9.0
semsource add ast --path ./deps/depA-1.10.0 --project depA --version 1.10.0

# Add sources (interactive)
semsource add

# List what's configured
semsource sources

# Remove a source (interactive). The only source cannot be removed: add its
# replacement first
semsource remove

# Remove by index (from 'semsource sources' output)
semsource remove --index 2
```

A `git` or `repo` source's `--url` (`url` in `semsource.json`) must be `https://host/path`,
`ssh://[user@]host/path` or `git@host:path`. Any other form, including a URL with no scheme, `http://`, `git://`, a
local path, a URL with an embedded password, or one holding whitespace, a control character or an invisible
formatting character (write a space in an https path as `%20`), fails validation; register a local repository with
`--path` (`path` in `semsource.json`, stored as an absolute path). `semsource add git` and `semsource add repo` take
exactly one of `--url` and `--path`.

## Docker Compose

The compose file ships a UI-free **MVP core** by default and an optional `ui` profile. The core is
everything needed for a working, searchable graph in one command, with no browser, proxy, UI image,
sibling repo, or Node.js requirement.

Here, **UI-free** (or **headless deployment**) means that no workbench profile is enabled. It does
not select a SemSource runtime mode. Remove the old `mode` key from `semsource.json`; strict loading
rejects it as an unknown field, and `SEMSOURCE_MODE` is ignored. SemSource has one external-service
runtime.

### MVP core (default) — Tier 0 BM25 search out of the box

```bash
docker compose up
```

Brings up two services and indexes the current directory (`SEMSOURCE_TARGET`, default `.`):

| Service   | Port             | Description                                                            |
| --------- | ---------------- | ---------------------------------------------------------------------- |
| SemSource | `localhost:8080` | Ingest + ServiceManager HTTP API **+ MCP gateway** (published to host) |
| NATS      | `localhost:4222` | JetStream and KV substrate (published to the host)                     |

SemSource runs on [`configs/mvp.json`](configs/mvp.json) with `graph-lexical` (Tier 0 statistical
search, no external embedding service). The `semembed` service (`:8081`) belongs to opt-in
Tier 1 and starts only with the `semantic` profile; see [Tier 1](configs/tiers/README.md#tier-1-status) for
how to turn it on and what has been measured. Point an agent at the MCP gateway:

| URL                                             | Description                                        |
| ----------------------------------------------- | -------------------------------------------------- |
| `http://localhost:8080/mcp-gateway/mcp`         | MCP gateway — add this to Claude Code / your agent |
| `http://localhost:8080/source-manifest/status`  | Readiness/status (poll until `phase: ready`)       |
| `http://localhost:8080/source-manifest/sources` | Configured source manifest                         |

> **Readiness note:** Structural queries (`code_context`/`callers`/`impact`/`byName`) are ready once
> `phase` is `"ready"` and `index.ready` is `true`; `code_search` tracks `embedding.ready`. Poll
> `source-manifest/status` for all three. A miss before `phase: "ready"` may be not-yet-ingested.
> For a source indexed once (`watch: false`, no `index_interval`), doc-to-code links land after those:
> wait for `doc_links.state` to be `reconciled` (`none_requested` when no such source asked; it says
> nothing about watched sources) before relying on `doc_context` links or `mentioned_in`.
> See [`configs/tiers/README.md`](configs/tiers/README.md).

> **Go type checking:** the image carries the Go toolchain, and ast-source loads each Go module it
> indexes with the `go` command, which downloads the module's dependencies. `GOPROXY`, `GOPRIVATE`,
> `GONOSUMDB` and `GOMODCACHE` pass through from your shell; private modules also need git
> credentials in the container. Offline, or without a mounted module cache, a module whose
> dependencies are not cached keeps hand-resolved edges, and every Go answer's note says which.

### UI profile — add the SemSource workbench

```bash
SEMSOURCE_UI_IMAGE=ghcr.io/c360studio/semsource-ui:<version>@sha256:<digest> \
  docker compose --profile ui up
```

Layers the SemSource-owned project workbench and a Caddy reverse proxy on top of the unchanged core.
The image reference must be an immutable tag-plus-digest release reference. The released path does
not build UI source and needs neither a sibling checkout nor Node.js on the host.

> **Breaking profile migration:** the `ui` flag previously built a sibling SemTeams checkout. It now
> means the SemSource workbench. SemTeams owns its application packaging and connects to SemSource as
> a consumer through the same HTTP, MCP, NATS, GraphQL, and governed graph contracts used by UI-free
> deployments. The first immutable workbench registry artifact is published and verified for merged
> `main` revision `25b2816d14a147c1d6eb7b54e40668b51ba3574a`; use the exact pin below.

CI publishes and verifies trusted workbench artifacts while keeping pull requests publication-free.
Pull requests run locked UI quality/browser gates, a clean production-image build, and release
verifier contract tests without publishing. Trusted pushes publish multi-platform `linux/amd64` and
`linux/arm64` images to `ghcr.io/c360studio/semsource-ui`:

- `main`: `latest` and `sha-<full-commit>`; verification uses the SHA tag and OCI version
  `sha-<full-commit>`;
- release tag: exact `v<semver>` and plain `<semver>`; verification uses the `v` tag and OCI version
  `<semver>`; and
- every platform image: full `org.opencontainers.image.revision` plus the derived
  `org.opencontainers.image.version`.

The publish job passes its repository, manifest digest, verification tag, version, and revision to a
separate release-smoke job. That job proves the tag still resolves to the exact multi-platform
manifest, checks platform labels, pulls the exact `<tag>@sha256:<manifest-digest>`, confirms the local
`RepoDigest`, and runs `task ui:smoke`. Released smoke also proves the Compose-rendered and running
container image references equal that pin. `latest` is never acceptable release evidence, even with
a digest. A successful run records the GitHub Actions run URL/attempt in its summary and evidence
artifact; failures upload profile diagnostics.

First trusted evidence:

- exact image:
  `ghcr.io/c360studio/semsource-ui:sha-25b2816d14a147c1d6eb7b54e40668b51ba3574a@sha256:43edacf62e7908681e7bedd193d1b18f3ebe8f3de438d417c6c091517020ea20`;
- OCI version and full revision: `sha-25b2816d14a147c1d6eb7b54e40668b51ba3574a` and
  `25b2816d14a147c1d6eb7b54e40668b51ba3574a`;
- platforms: `linux/amd64` and `linux/arm64`;
- observed local `RepoDigest`:
  `ghcr.io/c360studio/semsource-ui@sha256:43edacf62e7908681e7bedd193d1b18f3ebe8f3de438d417c6c091517020ea20`;
- Compose-rendered image and running container `Config.Image`: both the exact image above; and
- [Actions run 29693062800, attempt 1](https://github.com/C360Studio/semsource/actions/runs/29693062800),
  all six workflow jobs green, including `build-and-push` and `ui-release-smoke`, released-profile
  browser 6/6, and
  [evidence artifact 8444245976](https://github.com/C360Studio/semsource/actions/runs/29693062800/artifacts/8444245976).

This is the completed successful trusted publication and release-smoke workflow evidence.

| Service             | Port             | Description                                                               |
| ------------------- | ---------------- | ------------------------------------------------------------------------- |
| Caddy               | `localhost:3000` | Reverse proxy for UI, GraphQL, status APIs, and `/ws` `ENTITY_STATES` watch |
| SemSource workbench | internal `:3000` | Source/readiness, agent read tools and graph drill-down                   |

Useful ui-profile endpoints (via Caddy on `:3000`):

| URL                                            | Description                                                                   |
| ---------------------------------------------- | ----------------------------------------------------------------------------- |
| `http://localhost:3000`                        | SemSource workbench                                                           |
| `http://localhost:3000/health`                 | UI-compatible SemSource health JSON                                           |
| `http://localhost:3000/graphql`                | GraphQL gateway                                                               |
| `http://localhost:3000/source-manifest/status` | SemSource readiness/status                                                    |
| `ws://localhost:3000/ws`                       | `ENTITY_STATES` KV-watch stream export (`put`/`delete`/`poisoned`/`synced`)   |

The workbench's search panel runs the six read tools an agent has (`code_search`, `code_context`, `doc_context`,
`code_impact`, `graph_search` and `code_changes`) with the same arguments. The browser calls the agents' own MCP endpoint,
`/mcp-gateway/mcp`, and shows the whole reply and its exact text, so any MCP client gets the same answer. A tool can be run
while an index is still catching up; the panel names the index, as an agent would get that reply too. The panel cannot
add or remove sources. The capability document advertises the endpoint as `queries.agent_tools`.
"Open in graph" beside a code, document or configuration result shows that one entity in the graph view; commits, media,
folders and repositories have no graph to open. A dependency's graph shows its own facts, not who requires it.

The release candidate adopts the governed projection shipped for
[SemStreams #533](https://github.com/C360Studio/semstreams/issues/533) in
[`v1.0.0-beta.153`](https://github.com/C360Studio/semstreams/releases/tag/v1.0.0-beta.153). The
workbench calls the existing `POST /code-context/context` route with `want: ["graph"]`, or
`POST /doc-context/context` for a document or configuration entity opened from a result; there is no
separate projection endpoint and GraphQL is not part of this slice. Returned handles remain opaque,
and missing node details are shown as unresolved only when an explicit edge names that endpoint.
Each new graph replaces the one on screen; a truncated graph says that some facts, relationships or
evidence may be missing. Unit/component, desktop/narrow accessibility, and non-intercepted
Caddy-to-SemSource smoke coverage prove the ready graph and valid no-graph states.

Build and smoke the local `./ui` source explicitly:

```bash
task ui:smoke:dev
```

The equivalent long-form development start is:

```bash
docker compose -f docker-compose.yml -f docker-compose.ui-dev.yml \
  --profile ui up --build
```

Workbench validation commands:

```bash
SEMSOURCE_UI_IMAGE=<tag>@sha256:<digest> task ui:smoke  # released-image start/test/teardown
task ui:smoke:dev                                      # local ./ui build/test/teardown
task ui:e2e                                            # test an already-running profile
task ui:image:release:test                             # CI/release verifier contracts; no publish
```

Both smoke paths run SemSource-owned, lockfile-matched Playwright in a container and assert the
same-origin shell, advertised backend routes, source/readiness state, real search, keyboard
result/detail navigation, and the capability-advertised graph state at desktop and narrow widths. The
released smoke neither checks out sibling source nor uses host Node.js. `task ui:e2e` joins the Compose network
of an already-running released or development profile.

To roll back the optional workbench, omit `--profile ui`; the core contracts and graph state are
unchanged. For a workbench-specific rollback, pin an earlier published tag and immutable digest.

### Configuration

Set these in `.env` or pass as environment variables:

```bash
SEMSOURCE_CONFIG=mvp.json         # Config file in configs/ (default: mvp.json — Tier 0 BM25)
SEMSOURCE_TARGET=.                # Directory to mount as /workspace for ingestion
SEMSOURCE_HTTP_PORT=8080          # Host port for the SemSource HTTP API + MCP gateway
SEMEMBED_MODEL=Snowflake/snowflake-arctic-embed-s   # Embedding model (semantic profile, Tier 1)
SEMEMBED_CPUS=2                   # CPU cap for semembed (semantic profile, Tier 1)
NATS_URL=nats://nats:4222         # NATS URL seen by the SemSource container
NATS_HOST_PORT=4222               # Host NATS client port for compose
NATS_MONITOR_HOST_PORT=8222       # Host NATS monitor port for compose
LOG_LEVEL=info                    # Log level: debug, info, warn, error
C360_PORT=3000                    # External port for Caddy (ui profile)
SEMSOURCE_UI_IMAGE=<tag>@sha256:<digest>  # Required immutable workbench release image
```

The default `SEMSOURCE_CONFIG=mvp.json` runs Tier 0: no external provider, with the `graph-lexical`
BM25 word index (keyword-statistical search) and no embedding container; `semembed` stays off unless
`--profile semantic` is enabled. The profile only starts the container: Tier 1 search also needs
`SEMSOURCE_CONFIG=tiers/tier1-semantic.json` (`graph.semantic_search: true`). Tier 0 has a second composition: set
`SEMSOURCE_CONFIG=tiers/tier0-foundation.json` (`graph.lexical_search: false`) to run it structural-only,
without `graph-lexical`; `POST /code-context/search` then answers `501 not_enabled`. NATS is required
because SemSource runs on the SemEngine ServiceManager and uses JetStream/KV for graph state,
ownership, and query indices. Outside Docker,
SemSource defaults to `nats://localhost:4222`; override with `--nats-url` or `NATS_URL`.

### Port Map

| Port | Service                               | Notes                                                                                                    |
| ---- | ------------------------------------- | -------------------------------------------------------------------------------------------------------- |
| 8080 | ServiceManager HTTP API + MCP gateway | **Published to host** in the core profile (includes `/graph-gateway/graphql`)                            |
| 8081 | semembed embeddings                   | `semantic` profile (opt-in Tier 1); internal Docker network                                              |
| 4222 | NATS                                  | Published to the host by default (`NATS_HOST_PORT`); a native `semsource run` connects here              |
| 3000 | Caddy entry point                     | ui profile: UI, GraphQL (`/graphql`), source-manifest APIs, `/ws` `ENTITY_STATES` KV-watch stream        |
| 7890 | SemSource WebSocket                   | Internal `ENTITY_STATES` KV-watch stream export (`put`/`delete`/`poisoned`/`synced` frames, ADR-0001)     |
| 9091 | Prometheus metrics                    | Internal, proxied at `/metrics` (ui profile)                                                             |
| 3000 | SemSource workbench                   | Internal UI service, proxied only at `/` and `/_app/*` (ui profile)                                      |

Example alert rules for slow, stalled and data-losing ingest, per source: [`configs/prometheus/rules/ingest-progress.yml`](configs/prometheus/rules/ingest-progress.yml).

### Connect an agent (MCP)

Once the stack is up, point Claude Code (or any MCP client) at the gateway:

```bash
claude mcp add --transport http semsource http://localhost:8080/mcp-gateway/mcp
```

This is the product surface — the agent then queries the graph with `code_context`, `code_search`,
`code_impact`, `doc_context`, and `code_changes` (what changed between two versions) instead of
grepping. For questions about the corpus as a whole rather than a symbol, `graph_search` answers thematic
questions across every entity type, disclosing how far each answer escalated. Full walkthrough (auth, readiness gating, tool
cheat-sheet): [docs/integration/mcp-quickstart.md](docs/integration/mcp-quickstart.md).

#### Call-edge coverage per language

`code_impact` and the caller/callee relations resolve only what static analysis can confirm —
ambiguity always drops the edge, never guesses it (an empty closure means "no resolvable
dependents under this contract", and no language pass ever uses a model to invent an edge):

| Language | Resolves | Deliberately dropped |
| --- | --- | --- |
| Go | direct, method, cross-package in-repo calls | callees bound to func-typed params/locals; conversions |
| Python | same-file, imported-function, `self.`/`cls.` own-class calls | shadowed bare names, attribute calls on locals, builtins |
| Java | static, own-class, declared-receiver calls incl. inherited fields | `var`/generic/ambiguous receivers, chained calls, `super.` |
| TS / JS | same-file, named/namespace/default import, `this.` own-class calls | property chains, computed callees, shadowed names |
| Svelte | the TS contract over each component's script block | same as TS |
| C | direct calls with a unique in-tree definition | function pointers, multi-definition names, macro-generated calls |
| Rust | `f()`, `module::f()`, `Type::f()`, `Self::f()`, `self.m()` on the type's own methods, across the crates of one workspace; also inside the arguments of the standard assertion and printing macros | calls on any other value (`x.m()`), trait methods, other macros, functions used as values |
| C++ | — (no call edges: sound resolution needs build integration) | everything, stated rather than approximated |

## Config File

SemSource uses a JSON config file (`semsource.json`). The wizard creates it for you, but it's fully hand-editable:

```json
{
  "namespace": "myorg",
  "sources": [
    { "type": "ast", "path": "./", "languages": ["go", "typescript"], "watch": true },
    { "type": "docs", "paths": ["docs/", "README.md"], "watch": true },
    { "type": "config", "paths": ["./"], "watch": true }
  ]
}
```

Optional per-source fields on `ast`/`repo` entries: `languages` (list; singular `language` still
accepted), and the version-intelligence pair — `project` + `version`. Registering the **same
`project` at two paths with two `version`s** is what lights up `code_changes` ("what changed
between 1.9.0 and 1.10.0"); versions correspond by project, so declare it explicitly when the
paths differ per version:

```json
{ "type": "ast", "path": "deps/depA-1.9.0", "project": "depA", "version": "1.9.0" },
{ "type": "ast", "path": "deps/depA-1.10.0", "project": "depA", "version": "1.10.0" }
```

Search and context answers can return a symbol at several versions, and **no version is guaranteed to
be listed first**. The version in a result's handle (`…depA-1-9-0…`) is a hint and can be shortened
away; the exact value is the entity's `code.artifact.version`. Versions are linked to each other only
when something sends a NATS request to `graph.supersession.run`
([#756](https://github.com/C360Studio/semsource/issues/756)).

Omitting both keeps version-independent ingestion (entity IDs unchanged).
The same pair is available non-interactively as `semsource add ast|repo
--project <slug> --version <rev>` (see [Managing Sources](#managing-sources)).

### Git submodules

Repos with git submodules ingest **completely, loudly, and with their own
identity** — on by default for `repo`/`git` sources:

- **Materialization**: clones and pulls bring every declared submodule tree to
  its pinned commit (recursively; shallow first, full-fetch fallback for
  non-tip pins). Opt out per source with `"submodules": false`.
- **Identity**: each submodule's code is scoped to its own project (derived
  from the submodule's resolved URL) and a version derived from the pinned
  gitlink SHA (first 12 hex chars) — not the parent's identity. The same
  submodule pinned at the same commit by any number of repos yields
  byte-identical entity IDs and merges in the graph; two different pins stay
  distinct (ADR-0012). Nested submodule paths and submodules-of-submodules
  are handled (inventory depth cap 10, capped paths reported).
- **Loudness**: every declared submodule path appears on `source_status` /
  `/source-manifest/status` with a state — `materialized`, `unmaterialized`
  (declared but empty: clone the parent with `--recurse-submodules` or let
  SemSource clone it), `excluded_by_config`, `declared_but_absent` (stale
  `.gitmodules`), or `beyond_cap`. Missing submodule code is never silent.
- **Boundaries**: ingest walks never cross into a nested git working tree —
  a submodule (or any embedded foreign repo) under a watch path no longer
  blends into the parent's identity.

Submodule expansion runs for sources configured in `semsource.json` at boot
(see [Branch and submodule discovery](#branch-and-submodule-discovery));
a source added with `add_source` starts after the next restart, reports
submodule state, but is not auto-expanded (per-submodule identity expansion
applies to boot-configured sources only).

### Optional top-level fields

| Field                     | Default              | Description                                                                                                                                                                                         |
| ------------------------- | -------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `platform_id`             | `semsource`          | Stem for the retained deployment authority (`semengine_config_<org>_<stem>`); upgrading from SemStreams requires a fresh JetStream store (startup refuses retained `semstreams_config_*` state)      |
| `config_revision`         | `0`                  | Revision of this file; a booted deployment keeps its retained configuration until this exceeds the retained one. `semsource add`, `remove` and `init` raise it (see below)                          |
| `http_port`               | `8080`               | ServiceManager HTTP API port (also serves `/graph-gateway/graphql`; the `ui` profile proxies it as `/graphql`)                                                                                      |
| `entity_store.nats_url`   | —                    | Optional NATS URL reused when no `NATS_URL` or `--nats-url` is set                                                                                                                                  |
| `graph.lexical_search`    | `true`               | Run `graph-lexical` (Tier 0 BM25 word index); `false` is structural only. `graph.embedder_type` is refused |
| `graph.semantic_search`   | `false`              | Run `graph-embedding` (opt-in Tier 1) and merge its hits with the word index; needs `graph.lexical_search` on and a `model_registry` `embedding` endpoint, or the config is refused. See [Tier 1 status](configs/tiers/README.md#tier-1-status) |
| `graph.enable_clustering` | `false`              | Enable `graph-clustering` (entity-ID prefix community grouping over `ENTITY_STATES` → `COMMUNITY_INDEX`, ADR-099)                                                                                   |
| `model_registry`          | —                    | SemEngine model-endpoint registry, passed to the ServiceManager. Nothing at Tier 0 resolves from it; Tier 1 (`graph.semantic_search`) resolves its `embedding` capability. See [`configs/tiers/README.md`](configs/tiers/README.md)                          |
| `source_roots`            | —                    | Allowlist of filesystem roots under which path-based HTTP/MCP source registration is permitted (ADR-0007). Links in the path and the roots are resolved before the check; the path must be absolute, exist, and have no `..` element and no glob character (`*`, `?`, `[`, `\`). Sources so registered are checked again at every start |
| `metrics.port`            | `9091`               | Prometheus metrics port                                                                                                                                                                             |
| `websocket_bind`          | `"0.0.0.0:7890"`     | `ENTITY_STATES` KV-watch WebSocket bind address (`put`/`delete`/`poisoned`/`synced` frames, ADR-0001)                                                                                               |
| `websocket_path`          | `"/ws"`              | `ENTITY_STATES` KV-watch WebSocket path (`/ws` is the default and documented contract path)                                                                                                         |
| `workspace_dir`           | `~/.semsource/repos` | Base directory where **remote git repos are cloned** (not used for local relative source paths)                                                                                                     |
| `media_store_dir`         | —                    | Local directory for media binary storage                                                                                                                                                            |
| `graph_stream`            | `{"posture": "durable"}` | GRAPH ingest transport: `durable` (file storage) or `ephemeral` (memory, lost on a NATS restart); optional `max_bytes` (default 256 MiB) bounds the unapplied backlog. Changing the posture on an existing stream refuses boot: `nats stream rm GRAPH` |

Validate without starting the engine:

```bash
semsource validate
```

### Private repository credentials

The token for cloning private repositories over HTTPS is read only from the
`SEMSOURCE_GIT_TOKEN` environment variable, where it is used. It is never
written to `semsource.json` or the config bucket; a file that still has
`git_token` fails to load. Changing the variable takes effect on the next
restart.

The token is sent only over https, and only to the hosts listed in
`SEMSOURCE_GIT_TOKEN_HOSTS` (comma-separated, `host` or `host:port`), which is
`github.com` when unset. A value replaces that default, so list every host the
token is for: `SEMSOURCE_GIT_TOKEN_HOSTS=github.com,git.example.com`. A fetch
from a listed host that answers with a redirect fails instead of carrying the
token on; update the URL of a renamed repository. Git URLs take the forms
`https://host/path`, `ssh://[user@]host/path` and `git@host:path`; an ssh URL
uses your SSH agent, never the token.

### Branch and submodule discovery

Submodules and the branches of a multi-branch source (`branches` patterns)
are discovered **at boot**: each boot admits what exists now and retires what
is gone. A remote source's submodules arrive at the boot after its first clone.
A remote multi-branch source (`url` plus `branches`) lists its branches from the
remote (`git ls-remote`), so branches its shallow clone does not hold are found
too; each boot fetches the newly admitted ones at depth 1. Before that, boot
points the checkout's origin at the configured URL (an `http://` clone moves to
`https://`) and reports `listing_failed` for a checkout cloned from a different
repository. The runtime check asks the remote every `branch_poll_interval`,
five minutes when unset; local sources keep their 15 s default.
While running, `discovery` on `/source-manifest/status` (`status.discovery` on
`source_status`) reports `restart_required: true` and the pending branches or
submodules when a restart would change them; a source whose listing fails
reports `listing_failed` and keeps what it had. A source whose path is a
subdirectory of another repository reports `refused`: the branches and
submodules discovered for it alone stop starting at the next boot.

A discovered submodule component you remove at run time stays removed when the
parent moves the submodule's pin: the next boot puts the new pin's component of
that kind (code, docs or config) in disabled and deletes the old pin's. While the
submodule's tree is empty (a clone without `--recurse-submodules`, before
`git submodule update --init --recursive`), boot keeps those removals, nested
submodules included. A submodule whose components are all removed never shows
as pending in `discovery`. These removals, and those of discovered
branch components, last only while the retained configuration wins: a higher
`config_revision` or an upgrade that bumps the composition generation puts the
components back enabled, so remove them again after either.

Each parent source builds its own submodule components, named after its
`project` (or checkout folder) and a short hash of its `url` and `path`, so
two parents that link one submodule, such as a fork and its upstream cloned
side by side, never share one, and removing it in one leaves the other alone.
Editing a source's `url` or `path` text makes it a new parent: its submodule
components get new names and come back enabled, even ones you removed.

**Upgrading from a release before #914:** the first boot renames every
discovered submodule component. Enabled ones are retired and admitted again
under their new names, which re-indexes their content once under the same
entity IDs; status and `remove_source` show the new names. Components you
removed stay removed under their new names, including a component two
parents shared, even when the other parent is gone at that boot or the
submodule tree is empty.

To ingest several branches of one remote repository, keep one entry for the
default branch with no `branch` and list only the other branches in one `repo`
source's `branches`, not one `git` or `repo` entry per branch. Two path-less `git`/`repo`
entries of one URL whose `branch` values differ (an unset `branch` differs from
a set one), or such an entry with a `branch` beside a multi-branch source of the
same URL, are refused by `semsource validate`, `semsource add` and
`semsource run`: they would share one checkout, one git component and one entity
ID space, and only one branch would be ingested (#911). Spellings of one URL
count as one repository: `git@host:acme/app.git` beside `https://host/acme/app`
(or a host in another case) on different branches is refused too, since both
use one checkout. To fix a refused
configuration, remove the redundant entry, or keep the default branch's entry
with no `branch` and list only the non-default branches in a `repo` source with
`branches` for the same URL. Listing the default branch there too is refused for
sharing the checkout's folders (#349). Boot first puts SemSource's own checkout of a
multi-branch source (not a clone you give as `path`) back on the remote's
default branch and points its fetch at that branch, so a checkout left on
another branch by the refused configuration needs no manual step, even after
that branch is deleted on the remote; if another
worktree holds the default branch, that source reports `listing_failed` and the
others start. A branch moved from its own entry into `branches` is ingested
under branch-scoped entity IDs, so its entities get new IDs; the old ones stay
until the store is reset. A runtime `add_source` with a `branch` under the name
of a multi-branch source's clone is refused the same way; one over any other
source of that URL replaces it, as before.

### Changing configuration on an existing deployment

A deployment keeps the configuration it booted with in its config bucket
(`semengine_config_<org>_<stem>`) and runs it again on every restart until
`semsource.json` is newer. The file is newer when its `config_revision` is
higher than that of the file the bucket was last written from, or when an
upgrade changes the generated composition. Environment overrides that feed the
configuration (`SEMSOURCE_HTTP_PORT`, `SEMSOURCE_WS_BIND`, `SEMSOURCE_WS_PATH`)
are retained the same way.

- After editing `semsource.json` by hand, or changing one of those environment
  variables, set `config_revision` higher than the retained one, then restart.
  One more than the file's usually is; a restored or older copy of the file can
  need more.
- `source_roots` is the exception: it is read from the file at every start, so
  an edit needs a restart and no `config_revision` change. Each start
  also checks the sources added over HTTP or MCP against it. One that no longer
  passes, or whose directory is missing, is left out of that start with a
  warning naming it, and runs again at a later start once it passes. Facts
  already in the graph stay. Sources in the file are not checked.
- `semsource add`, `semsource remove`, and `semsource init` over an existing
  file raise it for you. `add` and `remove` change only `sources` and
  `config_revision`; defaults and environment values are not written to the
  file.
- When the file differs from the retained configuration and is not newer, the
  boot logs a warning naming the differing entries (for example
  `components.doc-source-guide` or `model_registry`) and runs the retained
  configuration. Entries only the retained configuration has, such as a source
  added at runtime with `add_source`, are listed separately as `retained_only`;
  branches and submodules that discovery admits are not, since every start
  discovers them again.
  Sources the file defines and a runtime `remove_source` turned off are listed
  as `retained_disabled`.
- A newer file replaces the retained configuration and deletes the retained
  components it does not define: a source removed from the file, or added at
  runtime and never written to it, is dropped. Add a runtime source to the file
  before you raise the revision to keep it.
- A newer file also re-enables every source it defines, including one removed
  at runtime with `remove_source`. Remove that source from the file before you
  raise the revision to keep it off.
  A discovered branch or submodule component removed at runtime comes back
  enabled too, and an upgrade that bumps the composition generation does the
  same; remove it again after the boot.
- A boot that stops after applying a newer file but before deleting the
  components it dropped leaves them behind. They run again on the next restart
  and the warning names them as `retained_only`; raising the revision once more
  removes them.
- A model registry or service that only the retained configuration has cannot
  be removed at this SemEngine version: it comes back from the config bucket
  even after a newer file, and the warning keeps naming it.
- SemSource releases from before `config_revision` refuse a file that sets it.

## Graph Query & Status API

SemSource exposes status and query surfaces through MCP, HTTP, GraphQL, and NATS request/reply. Most
users should start with MCP, HTTP status, or GraphQL. The full NATS subject catalog, low-level schema
routes, and compatibility notes live in the
[M5 consumer integration guide](docs/integration/m5-consumer-integration.md).

### HTTP Endpoints (ServiceManager, default :8080)

| Endpoint                            | Description                                                             |
| ----------------------------------- | ----------------------------------------------------------------------- |
| `GET /source-manifest/sources`      | Configured sources                                                      |
| `GET /source-manifest/status`       | Ingestion status with per-instance phases                               |
| `GET /source-manifest/health`       | UI-compatible health envelope derived from source-manifest status       |
| `GET /source-manifest/capabilities` | Versioned SemSource workbench discovery and readiness                   |
| `POST /supersession/versionDiff`    | Changeset between two versions of a source (JSON `{project, from, to}`) |

The capability document is available from the UI-free core; it does not require the optional `ui`
profile.
It identifies its project scope as the configured deployment namespace, reports source, structural,
and semantic readiness, and enumerates exact supported query/action routes. Implemented routes whose
dependencies are still building are `not_ready`. Planned OKF, project-view, and governed graph
projection capabilities are `unsupported` with machine-readable reasons rather than speculative
links. Contract version 1 permits additive fields and map entries while preserving existing meanings.

### GraphQL Gateway

SemSource runs the graph gateway through the SemEngine ServiceManager. The live internal route is
`/graph-gateway/graphql` on the ServiceManager HTTP API (`:8080`). Reach GraphQL from the host via the
`ui` profile, where Caddy exposes the operator-facing route at `http://localhost:3000/graphql` (see
[UI profile](#ui-profile--add-the-semsource-workbench)).

| Endpoint                      | Description                                             |
| ----------------------------- | ------------------------------------------------------- |
| `POST /graph-gateway/graphql` | GraphQL query endpoint on the ServiceManager route      |
| `POST /graphql`               | Same GraphQL route through the `ui` profile Caddy proxy |

The route accepts only `POST`; any other method answers `405` with `Allow: POST`. There is no playground, and
`graph.enable_playground` is refused at load.

### Status Phases

The status endpoint reports aggregate and per-source lifecycle:

| Aggregate Phase | Meaning                                        |
| --------------- | ---------------------------------------------- |
| `seeding`       | Initial ingest in progress                     |
| `ready`         | All sources completed initial ingest           |
| `degraded`      | Seed timeout fired before all sources reported |

| Source Phase | Meaning                   |
| ------------ | ------------------------- |
| `ingesting`  | Performing initial ingest |
| `watching`   | Watching for changes      |
| `idle`       | No watch configured       |
| `errored`    | Error encountered         |

Downstream consumers should gate on `phase: "ready"` before querying the graph.

## Fused Code & Doc Context (Agent API)

For agents (e.g. Claude Code) that want a source-first answer instead of raw triples,
SemSource runs a **deterministic fusion gateway** (ADR-0004, built on SemEngine
`pkg/fusion`): it resolves a query, expands the structure around it, hydrates verbatim
bodies, and returns one ranked answer with a readiness/provenance envelope. Two instances:

| Instance       | Domain       | NATS subjects    | HTTP                                            |
| -------------- | ------------ | ---------------- | ----------------------------------------------- |
| `code-context` | code symbols | `code.v1.<verb>` | `POST /code-context/<verb>` (proxied via Caddy) |
| `doc-context`  | documents    | `docs.v1.<verb>` | `POST /doc-context/<verb>` (proxied via Caddy)  |

**Verbs:** `context` (the primary fused answer), `callers`, `callees`, `impact`
(transitive reverse-relation closure), `file`, `search`.

**Request** (JSON):

```json
{
  "query": "Dispatch",
  "want": ["body", "relations", "impact"],
  "budget": { "max_nodes": 20, "max_bytes": 60000 }
}
```

`query` is what the agent already knows — a symbol, a path, or a natural-language question
(the lens routes it to exact, prefix, or semantic resolution). `want` and `budget` are
optional; verbs preset sensible defaults.

**Response:** the readiness/provenance envelope plus ranked `nodes` (each with verbatim
`body`, `relations`, and location), optional `paths`/`impact` facets, and `misses` carrying
`did_you_mean`. A not-ready graph returns an empty envelope (the caller should fall back to
grep) — never a false "not found". Verbatim bodies are dereferenced from an ObjectStore
handle, so a standalone or remote gateway serves source without access to the ingesting
host's worktree.

### Fusion HTTP errors

Fusion HTTP failures use a versioned JSON envelope. This is a breaking change from the former
plain-text response that reported nearly every failure as `400 bad request`; clients should branch
on HTTP status plus `error.code`.

```json
{
  "error": {
    "contract_version": "1",
    "code": "dependency_unavailable",
    "class": "transient",
    "message": "graph query service is temporarily unavailable",
    "retryable": true
  }
}
```

| Status | Code                                            | Meaning                                     |
| ------ | ----------------------------------------------- | ------------------------------------------- |
| 400    | `invalid_json`, `invalid_request`               | Correct the request; do not retry unchanged |
| 405    | `method_not_allowed`                            | Use POST                                    |
| 413    | `request_too_large`                             | Reduce the request body                     |
| 500    | `internal_error`                                | SemSource failed locally                    |
| 501    | `not_enabled`                                   | Search is off in this composition; no retry |
| 502    | `upstream_contract_error`, `upstream_failure`   | The graph dependency failed non-transiently |
| 503    | `component_not_ready`, `dependency_unavailable` | Retry after service/dependency recovery     |
| 504    | `upstream_timeout`                              | The graph query exceeded its deadline       |

`not_enabled` (`retryable: false`) is the Tier 0 structural-only refusal: `POST /code-context/search` and
`POST /doc-context/search` answer it when `graph.lexical_search` is `false`, and retrying cannot succeed.

Messages are sanitized and never carry raw NATS, storage, or entity details. A `deferred: true` response
(with a `defer_reason`, for example `index_not_ready`) and ready responses containing `misses` remain
successful HTTP 200 fusion responses.

## Building from Source

Requires **Go 1.27.5+** (see `go.mod`). The binary still needs a running NATS server at
runtime (see [Prerequisites](#prerequisites)); `video`/`audio` sources additionally need
`ffmpeg`/`ffprobe` on `PATH`.

```bash
git clone https://github.com/C360Studio/semsource.git
cd semsource
go build -o semsource ./cmd/semsource
```

### Running Tests

```bash
go test ./...                              # Unit tests
go test -tags=integration ./...            # Integration tests (self-ingest)
go test -tags=e2e ./test/e2e/              # Black-box binary tests
go test -tags=garage ./storage/s3store/    # S3 compatibility against real Garage
task core:smoke                            # UI-free Compose contract smoke
task ui:image:verify                       # Clean local production-image verification
SEMSOURCE_UI_IMAGE=<tag>@sha256:<digest> task ui:smoke  # Released profile smoke
task ui:smoke:dev                          # Local ./ui profile smoke
task ui:e2e                                # Playwright against a running UI profile
go test -race ./...                        # Race detection
```

## License

MIT
