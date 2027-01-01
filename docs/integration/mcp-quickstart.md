# Point Claude Code (or any agent) at SemSource over MCP

SemSource's MCP gateway **is the product surface**: once the graph is indexed, an agent queries it
with natural-language and symbol-level tools instead of grepping the filesystem. This guide gets an
agent talking to a running SemSource in a couple of minutes.

The gateway speaks **Streamable-HTTP MCP** at `/mcp-gateway/mcp`, served by SemSource's HTTP API on
port `8080`.

## 1. Bring up SemSource

The bundled compose stack gives you a working, searchable graph in one command (Tier 0 word search; semantic
search is opt-in [Tier 1](../../configs/tiers/README.md#tier-1--semantic-semembed--opt-in)). See the
[Docker Compose](../../README.md#docker-compose) section:

```bash
# Index the current directory; publishes the MCP gateway on :8080
SEMSOURCE_TARGET=/path/to/your/repo docker compose up
```

Confirm the endpoint is live:

```bash
curl -s http://localhost:8080/source-manifest/status | jq '{phase, index: .index.ready, embedding: .embedding.ready}'
# → { "phase": "ready", "index": true, "embedding": true }
```

`phase: "ready"` means every configured source has finished its initial seed (during seeding you
will see `phase: "seeding"`); `index.ready` and `embedding.ready` are the structural and search
catch-up signals described below.

`doc_links` reports the doc-to-code links owed for sources indexed once (`watch: false`, no
`index_interval`), which land after ready: `state` is `pending` or `retrying` until a links pass
succeeds, then `reconciled`; `gave_up` means they stay unwritten until a new request; `none_requested`
means no such source asked, and says nothing about watched sources' ordinary passes. Until it reads
`reconciled`, `doc_context` links and `mentioned_in` may be missing. If the staleness service does
not answer, `doc_links` is `{"available": false, "reason": ...}`.

## 2. Add the server to Claude Code

Name first, URL second. Default scope is `local` (this project, not version-controlled):

```bash
claude mcp add --transport http semsource http://localhost:8080/mcp-gateway/mcp
```

From another machine on the LAN, swap `localhost` for the SemSource host's IP (MVP is same-LAN, no
TLS). To share the server with a team via a checked-in `.mcp.json`, add `--scope project`.

Verify:

```bash
claude mcp list          # semsource should be listed
claude mcp get semsource # shows the URL + transport
# inside Claude Code:  /mcp   (shows connection health + the tool list)
```

Remove it later with `claude mcp remove semsource`.

## 3. (Optional) Enable the bearer token

Auth is **off by default** (permissive) — fine for `localhost`. For a shared or LAN-exposed instance,
set `SEMSOURCE_API_TOKEN` on the SemSource container and every request must then carry a matching
`Authorization: Bearer` header:

```bash
# server side — add to the semsource service environment (or your .env)
SEMSOURCE_API_TOKEN=$(openssl rand -hex 32) docker compose up
```

```bash
# client side — pass the same token as a header
claude mcp add --transport http semsource http://<host>:8080/mcp-gateway/mcp \
  --header "Authorization: Bearer YOUR_TOKEN_HERE"
```

The token compare is constant-time; an unset/empty token disables the check entirely.

With the token set, it covers every route on the SemSource HTTP port (`8080`): MCP, `/source-manifest/*` (status
included), `/code-context/*`, `/doc-context/*`, `/supersession/versionDiff`, `/graph-gateway/graphql`, and any path no
route serves (`401`, not `404`). A readiness poller sends the header and keeps waiting for `phase: "ready"`; a `401`
means a credential problem. What stays open:

- `/health`, `/healthz` and `/readyz`, matched exactly (component names and states; no source content).
- The Prometheus metrics port (`9091`) and, when `--pprof-port` is set, the pprof port. Keep both off untrusted
  networks.

The `ENTITY_STATES` WebSocket export (`/ws`, port `7890`) cannot check the token, so it does not start while the
token is set; the boot log says so. Live-state consumers query instead (graph query, MCP, or GraphQL with the header),
which gives current state but no change frames. Unset the token and it starts again on the next boot. The bundled
`ui` profile does not work with the token set, because the browser sends no header.

The compose file passes `SEMSOURCE_API_TOKEN` from your shell or `.env` into the container, and its healthcheck sends
it.

## 4. Tool cheat-sheet

Nine tools. The six **query** tools are why an agent beats grep; the two **registration** tools let
an agent point SemSource at new sources at runtime; `source_status` is the readiness gate.

| Tool | Use it to… | Notes |
|------|-----------|-------|
| `code_context` | Understand a symbol — resolved definition, verbatim body, callers **and** callees. | Structural. Gate on `phase: "ready"` and `index.ready`. |
| `code_impact` | See the reverse-dependency closure — what breaks if you change this symbol. Pages every direct dependent (callers, subclasses, implementers, referrers, embedders) alongside the counts, production before tests, each with its handle and repository. It returns no body: pass a handle to `code_context` for that. `offset`/`limit` (1-100, default 25) and `next_offset` read the rest. | Structural. Answers what grep can't. Symbol lookup is byte-exact on the name. Graphs indexed before v1.0.0-beta.6 gain Go cross-package edges on their next reindex. |
| `code_search` | Natural-language search over code (*"where is the retry-with-backoff logic"*), and exact string literals in Go, TypeScript, JavaScript and Svelte. | By shared words at Tier 0, by meaning too at Tier 1. Exact literals are kept up to 200 bytes each and 64 per symbol; in other languages a literal is found only by its words. Reliable once `embedding.ready`. |
| `code_changes` | See what changed between two versions of a source — added/removed/changed symbols with before/after bodies. Args: `project`, `from`, `to`. | Structural. A rename shows as remove + add. Same-named symbols of one file (`Get` on two types) are separate entries: tell them apart by `from_id` and `to_id`, not by name and path. Java and C++ overloads carry a short code for their parameters at the end of the ID, and a change to that code also shows as remove + add. Java leaves generic arguments out of the code, so `List<String>` to `List<Integer>` stays one entry; C++ takes the parameter list as written apart from spacing, so renaming a parameter is enough. |
| `doc_context` | Get the intended design from prose — READMEs, ADRs, docs — not just the code. Returns headings; pass a handle back for that passage's text. | Structural over the doc graph. |
| `graph_search` | Ask a corpus-wide thematic question across **all** entity types (*"how does readiness gating work"*). Returns a ranked match list — IDs, labels, relevance — to follow up on with `code_context`. | Substrate graph query. A router, not a content tool: it ranks so you know what to read. Every search result carries a `retrieval` block saying how far the answer escalated. A question about versions or dependencies (*"what version of nats.go does each repository use"*) also lists up to 12 dependencies it names after the ranked rows; `dependency_matches` says how many matched, or that the list could not be read. To list what one project declares, pass `dependencies_of` instead of `query`: a project's name (`semsource` finds `github.com/c360studio/semsource`), its manifest's path, or its full ID. Every repository's match returns, up to 10 projects and 100 direct dependencies, with counts of what was cut and of Go's indirect ones. Go, npm, Maven and Gradle projects answer. A Gradle list leaves out other modules of the same build, version-catalog entries and what an applied script adds. |
| `source_status` | Check readiness: ingest phase, per-source counts, `index` (structural) + `embedding` (search: the word index, and the embeddings at Tier 1). A git source's `head_commit` and `last_fetch_at` can trail a fetch by up to 30 seconds. | Poll this before trusting a miss. |
| `add_source` | Persist a new source (repo/git/docs/config/url) for the next application boot. | Path sources must be an absolute path under an allowlisted root, and are checked again at every start. |
| `remove_source` | Deregister a source by handle. | Persists removal for next boot; current ingestion continues until restart and existing graph data is retained. |

### Pass IDs back as they come

`code_context`, `code_impact`, `code_search` and `doc_context` return short IDs in `handle`:
`golang.function.main-go-Start` for code, `docs/guide.md#12` for a passage of a document. Pass one back
as `query`: a code ID to `code_context` or `code_impact`, a passage's to `doc_context`. If several
repositories have it, the call is an error that lists them; call again with `repository` set to one.
Full six-part IDs, which `graph_search` returns and which a handle keeps when it has no short form,
work too. In `code_impact`, a `note` reading "Same as <ID>." means that symbol's note applies here as well.

### Readiness is honest — gate on it

SemSource reports **honest readiness**. A miss is a genuine absence only when both
hold:

1. `source_status.status.phase` is `"ready"`: every configured source has finished its initial seed.
2. The relevant index signal (`index.ready` or `embedding.ready`) is `true`: that index has caught up to
   the latest committed write.

While the phase is `"seeding"`, `index.ready` can already be `true`, because the index has caught up with
what was written so far. A miss then may simply be not-yet-ingested. In practice:

- **Structural queries** (`code_context`, `code_impact`, byName) are reliable once the phase is `"ready"`
  and `source_status.index.ready` is `true`. The structural index catches up fast, before embeddings finish.
- **`code_search`** quality tracks `source_status.embedding.ready` — the search index catches up
  after the structural index (at Tier 1 the first embedding is CPU-heavy; see
  [`configs/tiers/README.md`](../../configs/tiers/README.md)).
- **`lag`** on either index is a revision watermark (`target_revision` minus `indexed_revision`), not the
  work remaining. It counts revisions that need no work, and can hold still while work lands and then close
  all at once. Wait on `ready`; until then `state: "building"` means no stall or failure has been reported
  yet, not that work is landing, and `"degraded"` means a failure, or about 30 seconds behind with no
  completion seen.

After `add_source` or `remove_source`, inspect `desired_changed`, `runtime_changed`, and
`restart_required`. Successful source changes require an application restart; current status continues
to describe the running boot configuration. Restart through the deployment owner, then poll
`source_status` before `code_context`, `code_search`, `code_impact`, or `doc_context`.
A partial persistence error can still report `desired_changed: true`; preserve that receipt and retry
instead of treating the operation as rolled back.

## Verify with a raw handshake (optional)

No agent required — a raw JSON-RPC `initialize` proves the endpoint speaks MCP and lists the tools:

```bash
URL=http://localhost:8080/mcp-gateway/mcp
SID=$(curl -sD - -o /dev/null -X POST "$URL" \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"probe","version":"0.0.1"}}}' \
  | grep -i 'Mcp-Session-Id' | tr -d '\r' | awk '{print $2}')

curl -s -X POST "$URL" \
  -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
  -H "Mcp-Session-Id: $SID" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}' \
  | sed -n 's/^data: //p' | jq '.result.tools[].name'
```

Expect the nine tool names above.

## Related

- [Docker Compose bringup](../../README.md#docker-compose) — the one-command Tier 0 stack.
- [Query tiers](../../configs/tiers/README.md) — what `code_search` quality depends on (BM25 vs semembed).
- [M5 consumer integration](m5-consumer-integration.md) — status gating and the NATS/GraphQL query surfaces.
