# The workbench runs every agent read tool and shows the reply as the agent gets it

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:3a6aa22b7334

Track: design (adds Requirements to `source-workbench` and `mcp-gateway-contract`, and changes three). No tool, tool
argument, stored data, entity ID or setting changes. What agents receive stays byte for byte the same.

## Why

#925. The workbench's job is to show a person what an agent gets (owner, 2026-12-29). Its search box runs one of the six
read tools, over a different route, and that route's reply has not had the agent's shape since #935.

## What Changes

**Part 1 (pull request #966).** The search panel offers `code_context`, `code_search`, `doc_context`, `code_impact`,
`graph_search` and `code_changes`. The browser calls them at `/mcp-gateway/mcp`, where agents call them. The form for each
tool is built from the argument list the server sends to agents. One view shows any reply: every field, the exact
text and the arguments sent. The plain sentences about limits from #477 stay above it.

**Part 2 (a second pull request, which closes #925).** A result opens in the existing graph view.

SemSource's own workbench uses this. SemTeams, SemDragon and scripts already have the same endpoint and are not affected.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The browser talks to the agents' own endpoint (recommended).** Nothing new is exposed, and the two replies cannot
  drift, because there is only one. Cost: about 100 lines of browser code for the protocol, and four small requests per
  run. Alternative: new web routes sharing the gateway's code. Simpler for the browser, but a second public surface whose
  errors and arguments must be kept equal to the first.
- **The workbench can only run the six read tools (recommended).** The agents' endpoint can also add and remove sources.
  The page refuses any name that is not one of the six, and a test holds that. Who can reach the endpoint does not change.
  Alternative: a second, read-only endpoint. It would protect nothing, because the first stays reachable beside it.
- **A tool can be run while an index is still catching up (recommended).** An agent can do that, and that is when a person
  wants to see what the agent was told. The panel says an index is behind. Today the search button is disabled then.
  The graph panel keeps today's rule. Alternative: keep the button disabled, which hides the very replies in question.
- **One plain view for all replies, instead of today's search result list (recommended).** It shows new fields without a
  change here. Cost: no side-by-side list and detail, and "did you mean" names become text to copy, not buttons.
  Alternative: keep the list for search and add five more views, each of which can drop a field.
- **Opening a result uses the full ID, sent beside the reply only when the page asks for it (recommended).** Agents see
  short IDs; the graph view needs full ones. Agents do not ask, so their replies do not grow. Alternatives: teach the web
  routes short IDs (wider change, one more lookup per click), or rebuild the ID in the browser (a second copy of the
  ID rules).
- **Git entries, media files, folders and whole repositories do not open in the graph view (recommended).** No query route
  draws them today. Their results have no button. Code, passages, settings and dependencies do open. Alternative: extend
  the graph routes, which is beyond this issue.
- **Two pull requests under this one approval (recommended).** Each is about the size of #964. After part 1 a person can
  already run all six tools. Alternative: one pull request of roughly 1,500 changed lines, tests included.

## Non-goals

Chat, a whole-graph view, a fourth view, running `source_status`, `add_source` or `remove_source`, a button for the
next page (the offset is an argument), saved queries, and a workbench for deployments with an API token: the page cannot
send one today, so it does not load there, before or after this change.

Gate files: none will be changed.
