# Dogfood host runbook (#391)

Two SemSource instances on the 2018 Intel Mac mini (i7-8700B, 32 GB, Docker
Desktop amd64), booting the released `1.0.0-beta.18` image. No secrets live
here; every source is a public `C360Studio/*` repository.

| Instance | Compose project | Env file | Config | HTTP/MCP | NATS (loopback) | NATS monitor (loopback) |
| --- | --- | --- | --- | --- | --- | --- |
| 1 — sem\* | `dogfood-sem` | `sem.env` | `sem.json` (namespace `c360sem`) | `:18080` | `127.0.0.1:14222` | `127.0.0.1:18222` |
| 2 — bb\* + semengine | `dogfood-bb` | `bb.env` | `bb.json` | `:28080` | `127.0.0.1:24222` | `127.0.0.1:28222` |

Shared: one semembed (`dogfood-semembed`), reached as `http://semembed:8081` on the
external Docker network `c360-dogfood-embed`. Never shared: NATS — each instance has
its own server and volume (#351, semengine#740).

Instance 1 sources (owner ruling on #390): `semsource`, `semengine`, `semteams`,
`semvocab`, `semsparql`, `semconnect`, all on `main`, as remote `repo` sources that
poll every 5 minutes. `semteams`, `semsource` (its `ui/`) and `semconnect` carry TypeScript and Svelte beside Go. Tier 1 (`graph.semantic_search: true`).

## Boot

All commands run from the repository root.

```bash
docker network create c360-dogfood-embed            # once per host
docker compose -p dogfood-semembed -f deploy/dogfood/semembed.compose.yml up -d

# Instance 1
docker compose --env-file deploy/dogfood/sem.env -f deploy/dogfood/compose.yml up -d
```

To run a local pre-release build instead of the released image, set `SEMSOURCE_IMAGE` in
the shell for every Compose command on that instance (the shell wins over `--env-file`):

```bash
SEMSOURCE_IMAGE=semsource-dogfood:<sha> docker compose --env-file deploy/dogfood/sem.env -f deploy/dogfood/compose.yml up -d
# check which image a command resolves: the same command with `config --images`
```

First seeds run one at a time: start instance 2 only after instance 1 reports
`phase: "ready"` **and** `index.ready: true`.

```bash
curl -s localhost:18080/source-manifest/status | jq '{phase, index: .index.ready, embedding: .embedding.ready}'
```

`phase: ready` means seeded, not that every entity has landed; wait for
`index.ready` before the first query. After a restart the name index replays
`ENTITY_STATES` and can lag `ready` by many minutes.

## First query (from another LAN machine)

After `index.ready: true`, ask for a symbol from the `semsource` source. A working graph
returns its node from `cmd/semsource/run.go`; an empty `nodes` list means the graph is not
answering, whatever the manifest phase says.

```bash
curl -sf --max-time 10 -X POST http://<mini-lan-ip>:18080/code-context/context \
  -H 'Content-Type: application/json' -d '{"query":"buildPayloadRegistry"}' \
  | jq '.nodes[0] | {name, kind, path}'
```

## LAN agents

Agents working in the sem\* repositories on another LAN machine query instance 1 over MCP
(streamable HTTP, no auth):

```text
http://<mini-lan-ip>:18080/mcp-gateway/mcp
```

Setup for one repository, run from its root:

```bash
# Claude Code (writes .mcp.json, so the whole team shares it)
claude mcp add --transport http --scope project semsource http://<mini-lan-ip>:18080/mcp-gateway/mcp
```

```toml
# Codex: .codex/config.toml in the repository (Codex loads it once you trust the project;
# ~/.codex/config.toml would enable the server in every repository)
[mcp_servers.semsource]
url = "http://<mini-lan-ip>:18080/mcp-gateway/mcp"
```

```json
// Gemini CLI: .gemini/settings.json (loaded in a trusted repository)
{ "mcpServers": { "semsource": { "httpUrl": "http://<mini-lan-ip>:18080/mcp-gateway/mcp" } } }
```

Rules for agents:

- Call `source_status` first. Read an empty result as "absent" only when `status.phase` is
  `"ready"` **and** the tool's own flag is true: `index.ready` for lookups, `embedding.ready` for
  `code_search` and the embedding side of `doc_context`. The flags can be true while a source is
  still seeding or after part of a seed was lost (`"degraded"`), so a miss in any other state
  means "not indexed yet", not "absent".
- Read tools: `code_context` (definition, body, callers/callees), `code_impact` (what breaks if
  a symbol changes), `code_search` (natural-language code search), `doc_context` (READMEs/ADRs),
  `graph_search` (word search across code, docs, config and commits), `code_changes` (what
  changed between two versions).
- `code_changes` compares two values of a source's `version` setting within one `project`; git
  tags and commit IDs are not versions. No source on this instance declares a `version`, so
  `code_changes` returns no changes here, with a note saying so (#609, #625).
- For Go structure in your own checkout (who calls this, what implements this), use `gopls`;
  for a filename or a known string, `find` and `grep`. Use SemSource for the rest: docs and
  topic search, and questions across repositories, languages, and kinds of thing (code, docs,
  config, commits).
- **Never call `add_source` or `remove_source`.** The instance has no `SEMSOURCE_API_TOKEN`,
  so the write tools are open to the whole LAN. The source set is the owner's (#390).
- The graph tracks each repository's `main`, polled every 5 minutes. Unpushed local changes and
  feature branches are not in it; read your checkout for those.
- Check freshness on the repository's `git-source-*` entry in `status.sources`. `head_commit` is
  the commit its graph was built from and handed to publication; `last_fetch_at` is its last
  successful fetch. If `last_fetch_at` is more than 10 minutes old (two polls) or the entry has a
  `last_error`, the graph is stale: compare `head_commit` with `git ls-remote <url> main` before
  trusting a miss on recent code. A matching SHA alone does not mean a new symbol is queryable
  yet; `index.ready` still gates lookups.
- File feedback, both wrong answers and wins, as an issue on `C360Studio/semsource` with the
  `dogfood` label. Include the tool, the exact arguments, what came back, and what you expected.

## Measure

```bash
docker stats --no-stream --format '{{.Name}}\t{{.MemUsage}}\t{{.CPUPerc}}'
curl -s 'localhost:18222/jsz?streams=true' | jq '.account_details[].stream_detail[] | select(.name=="GRAPH") | .state'
```

The GRAPH backlog cap is 256 MiB of unapplied messages; refusals show as 10077 in status.

## Changing an instance config

A booted instance runs its **retained** configuration (NATS KV), not the file. A
hand edit to `sem.json` applies on restart only when `config_revision` is raised
above the retained one; otherwise boot logs `WARN configuration file differs from
the retained configuration` and ignores the edit.

```bash
# edit deploy/dogfood/sem.json, bump "config_revision", then:
docker compose --env-file deploy/dogfood/sem.env -f deploy/dogfood/compose.yml restart semsource
```

`index_interval` on a `repo` source is accepted but not passed through to its
code source (finding F7 on #391); `watch` is.

## Upgrade and reset

- Image upgrade: change the digest in `compose.yml`, then `docker compose ... up -d semsource`
  (recreates only semsource; safe since #394). beta.13 → beta.14, beta.14 → beta.15, beta.15 → beta.16 and beta.16 → beta.17 are: keep `nats-data`.
- Upgrade that needs a clean reseed (beta.12 → beta.13 and beta.17 → beta.18 do): put every runtime-added source into the
  instance config first, then run the bundled-NATS `dogfood` recipe in
  [`beta13-adoption-note.md`](../../docs/integration/beta13-adoption-note.md). It removes only
  the project's `nats-data` volume (fresh NATS storage + reseed); `down -v` would also empty the
  `repos` clones. For beta.18, read beta.18 for every `beta.13` in that recipe.

## Agent-shell note

On this host, pulls from a non-interactive shell fail on the Docker Desktop keychain
credential helper even for public images. Run the pulls from a GUI terminal, or put a
shim `docker-credential-desktop` on `PATH` that answers `get` with "credentials not
found" and exit 1.
