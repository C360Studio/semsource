# Design: the workbench as a client of the agents' endpoint

## Context

Opened at `e9cb3517`.

- `processor/mcp-gateway/component.go:179` mounts one Streamable HTTP MCP endpoint; `cmd/semsource/run.go:778` fixes its path
  to `/mcp`, so it is `/mcp-gateway/mcp`. `Caddyfile:46` already serves it on the workbench's origin.
- The same server offers `add_source` and `remove_source`. The page's origin already reaches those, and
  `POST /source-manifest/sources` (`Caddyfile:37`).
- `processor/source-manifest/workbench_capabilities.go:184` advertises routes. It has no entry for the MCP endpoint, nor for
  `graph_search` or `code_changes`, which have no route through Caddy.
- `SearchPanel.svelte` posts to `/code-context/search` and parses a typed reply. Fields the parser does not name are
  lost, among them `repository`.
- MCP replies differ from HTTP since #935: short IDs, no `class` or `fragment`, notes written once (`short_id.go:153`).
- The graph view posts `want: ["graph"]` to `/code-context/context` (`ui/src/lib/api/graph.ts`). A full ID resolves as one
  exact entity there for code (`lens/code/code.go:59`) and at `/doc-context/context` for documents and configuration
  (`lens/docs/docs.go:84`). Short IDs are understood only by the gateway (`short_id.go:100`).

### Probed against the real handler (go-sdk v1.6.1), in a throwaway test

| Request | Answer |
| --- | --- |
| `tools/call` with no session | JSON-RPC error: "invalid during session initialization" |
| `initialize`, `notifications/initialized`, `tools/call`, `DELETE` | 200, 202, 200, 204; each reply is one SSE `message` event and the body then ends |
| `limit: 51`, or no `query` | a result with `isError: true` and the text an agent sees |
| a call after `DELETE` | 404 `session not found` |
| a cross-origin preflight | 405, no `Access-Control-Allow-Origin` |
| a cross-origin POST as `text/plain` (no preflight) | 415 |

So another site's page cannot call the endpoint from a visitor's browser, today or after this change.

## Goals / Non-Goals

One implementation of each tool, one reply, no new route. Non-goals are the proposal's.

## Decisions

### D1. Contract: the existing MCP endpoint

| Option | Cost | Blast radius | Forecloses |
| --- | --- | --- | --- |
| **A. Browser speaks MCP (recommended)** | a client of about 100 lines; 4 requests per run | UI only | nothing |
| B. `POST /mcp-gateway/tools/{name}` over the same handlers | a route, an error mapping, docs, tests | new public contract | dropping the route later |
| C. A second MCP mount with the read tools only | a mount, a setting, docs | new public surface | the same |
| D. Make the existing endpoint sessionless with plain JSON | small | every connected agent | server notifications |

B reuses the handlers, yet argument checks and error results are made by the SDK around them, so B must either call the
server through an in-process MCP client or repeat them. C does not reduce access while the first mount is there.

**The client.** One session per action, always closed: `initialize`, `notifications/initialized`, the request, then
`DELETE`, also after a cancel or an error. A backend restart then needs no recovery code. The official TypeScript SDK was
considered: it does the same with a much larger dependency tree, for one server we ship and test against. Limit: a tab
closed mid-call leaves one session on the server, as any MCP client does.

**Discovery.** `queries.agent_tools` is added to the capability document: `ready`, `POST`, `/mcp-gateway/mcp`, no readiness
dependency. A test ties the advertised path to the mounted one. An older backend without it shows "Not advertised".

**Adopter seam.** A script uses the same endpoint with any MCP client; doing nothing changes nothing.

### D2. Which tools, and their arguments

The six names are a constant in the UI, and the client's run function refuses any other name before sending. A future
read tool appears only when added there. Reading the names from the server would need read-only marks on each tool, which
add bytes to every agent's tool list.

The form comes from `tools/list`: each tool's `inputSchema` gives the argument names, types, help texts and which are
required. Text, whole-number and true/false inputs cover all six. An empty input is left out of the call, and true/false
has a third "not sent" choice, since omitting `bodies` differs from false. No range is checked in the page: the server's refusal
is what an agent would see. The list is read once per page, and again on retry. Copying the six forms by hand would drift.
Limit: an explicit empty `repository` cannot be sent from the form.

### D3. Not-ready indexes

Run stays enabled. A line says which index is not ready and that an agent gets the same reply now. Each tool's own reply says
what it lacks (`deferred`, `merge`, `complete`, or the error `not_enabled`). This changes #475's rule for the search panel only.
Results still stay through readiness checks and keep their label.

### D4. One reply view

- From top to bottom: tool and exact arguments sent; an error banner when `isError`; the limits sentences; every field in the
  reply's own order; the exact text and its size in bytes.
- A recursive component renders any JSON: fields as name and value, lists in order, multi-line text in a code block. Nothing
  is hidden, shortened, renamed or sorted. Text that is not JSON is shown as it is. Everything is rendered as text, never
  as HTML.
- Whole numbers beyond 2^53 may display rounded in the field view. The exact text has them right.
- The sentences for `unhydrated`, `damaged_entities`, `bodies_not_indexed`, `excluded`, `merge`, `truncated` and `deferred`
  reuse `caveats.ts`, reading each field on its own, so a field they cannot read costs its sentence, never the reply.

### D5. Opening a result (part 2)

| Option | Cost | Problem |
| --- | --- | --- |
| **Full IDs beside the reply, on request (recommended)** | about 50 lines in the gateway | one more gateway contract |
| `/code-context` and `/doc-context` learn short IDs | moves the lookup across packages | changes HTTP and NATS; a lookup per click; can be ambiguous |
| The browser rebuilds the ID | the passage encoding again in TypeScript | a second copy of identity rules |
| Query the graph by name and repository | none | several symbols share a name |

The call carries `_meta: {"semsource/full_ids": true}`; the result then carries `_meta["semsource/full_ids"]`, a map from
repository to short ID to full ID, for the IDs `trimReply` shortened. `_meta` is MCP's place for data between programs.
The text is the same either way, and without the request no `_meta` is added. A short ID always sits beside its
repository in a row; nodes and `dependents` keys already stay full when two would clash.

"Open in graph" appears beside a `handle`, `id`, `from_id` or `to_id` whose full ID is known, unless its domain is git or media.
It fills the graph panel's query with the full ID, runs it and moves focus there. Document and configuration IDs go to the
advertised `doc_context` route, others to `graph_projection`'s. One ID gives one resolved entity, so the
existing selection rule selects it. When the graph is not ready the button is disabled with the reason.

## Risks / Trade-offs

- **A wrong hand-written protocol client.** The container test runs one call per tool against the real backend through Caddy.
- **Large replies.** 50 bodies or 100 dependents render in full; the tools already bound them.

## Migration Plan

None. Rolling back the UI image restores the old panel. `/code-context/search` stays for other callers.

## Open Questions

None beyond the proposal's decisions, each with its recommended option.
