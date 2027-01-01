# source-workbench Specification

## Purpose
The SemSource workbench is the project-owned, opt-in operator UI for the ingestion service: a
SvelteKit app committed under `ui/`, built and released from this repository, and wired into the
Docker Compose stack only under the opt-in `ui` profile (`docker-compose.yml`), sitting behind
Caddy alongside the always-on `nats` and `semsource` core services. It may port audited
behavior from sibling sem* UIs but owns it locally rather than depending on their source trees,
packages, or release process — `docker-compose.ui-dev.yml` and a pinned `SEMSOURCE_UI_IMAGE`
release digest are the only two ways to run it. `processor/source-manifest` serves the workbench's
versioned bootstrap contract at `GET /source-manifest/capabilities` (`workbench_capabilities.go`):
product/project identity, source and structural/semantic index readiness collected over NATS
request/reply, and a map of query and action capabilities each marked `ready`, `not_ready`, or
`unsupported` with a machine-readable reason, so the browser never has to discover a missing route
by trial and error.

The workbench itself (`ui/src`) leads with project identity, readiness, and source inventory
(`WorkbenchShell.svelte`) before offering the whole-graph drill-down as an investigation surface
rather than the primary explanation of a project. Its search panel runs the agents' read tools at the
MCP endpoint agents use, shows their replies whole and opens a result in the graph view. Every state-changing action it exposes calls the
same SemSource HTTP contract available to headless clients, and the graph view consumes the
existing `POST /code-context/context` contract with `want: ["graph"]`, or `POST /doc-context/context`
for a document or configuration entity, rather than a UI-only projection endpoint. Each graph reply replaces the displayed graph, and a truncated one is shown with a
caveat.
## Requirements
### Requirement: SemSource owns the reference workbench

The optional workbench SHALL be implemented, tested, packaged, and released from the SemSource
repository under `ui/`. SemStreams UI, SemSpec, SemDragon, and SemConnect MAY provide audited donor
behavior, but the workbench SHALL NOT depend on their source trees, packages, build outputs, images, or
release processes.

Ported behavior SHALL become locally owned and SHALL be protected by SemSource behavior tests. A
future shared package or upstream reference MAY be proposed only after this workbench proves a stable
contract; it is not part of this capability.

#### Scenario: Donor repositories are unavailable

- **GIVEN** no sibling sem* UI checkout exists
- **WHEN** the SemSource workbench is built and tested
- **THEN** its source, dependencies, fixtures, tests, and artifact remain complete
- **AND** no donor repository is resolved at build time or runtime

### Requirement: Project-first SemSource workbench

The optional SemSource workbench SHALL lead with project identity, source status, readiness, freshness,
search, and source inventory. Whole-graph visualization SHALL be an investigation drill-down rather
than the only or primary project explanation.

#### Scenario: Basic backend has no materialized views

- **GIVEN** SemSource advertises source status, search, and graph query but no materialized-view
  capability
- **WHEN** the workbench loads
- **THEN** it presents the supported project, readiness, source, search, and graph surfaces without
  showing failed or misleading materialized-view and export actions

### Requirement: SemSource workbench capability contract

SemSource SHALL serve a version-1 capability document at `GET /source-manifest/capabilities` with the product and project, authoritative source and graph readiness, and maps of query and action entries by stable ID. An entry SHALL be `ready` when its route exists and named dependencies are ready, `not_ready` when one is not, and `unsupported` when not implemented; the last two SHALL carry a machine-readable reason. Unknown fields and map keys SHALL be additive-compatible within version 1.

#### Scenario: Headless client reads capabilities

- **WHEN** a headless client requests the workbench capability response without any UI profile running
- **THEN** it receives product/project identity, response version, readiness, query surfaces, optional
  action availability, and materialized-view availability

#### Scenario: Backend is partially ready

- **GIVEN** source discovery is complete but a required query index is not ready
- **WHEN** a client requests workbench capabilities
- **THEN** the response reports the authoritative partial-readiness state and does not advertise the
  affected query action as ready

#### Scenario: Optional readiness responder is unavailable

- **GIVEN** source status is available but an index readiness responder is missing, times out, or
  returns an undecodable payload
- **WHEN** a client requests workbench capabilities
- **THEN** the response remains HTTP 200 with the affected query `not_ready`
- **AND** the affected signal has state `unknown` and reason `status_unavailable`
- **AND** raw transport or payload detail is not exposed
- **AND** repeated discovery requests do not count expected responder absence against the shared NATS
  circuit breaker

#### Scenario: An all-reported source is errored

- **GIVEN** every source has reported and one is errored, so the aggregate source phase is `degraded`
- **WHEN** a client requests workbench capabilities
- **THEN** source and overall readiness are not ready
- **AND** the response carries a sanitized retryable reason without the source error detail

#### Scenario: The source list does not wait for the sources

- **GIVEN** the aggregate source phase is `seeding` or `degraded`
- **WHEN** a client requests workbench capabilities
- **THEN** `source_inventory` is `ready` and names no readiness dependency, and its route returns the configured sources

#### Scenario: The project key is not an entity ID

- **WHEN** a client requests workbench capabilities
- **THEN** the project key SHALL be the configured deployment namespace with `identity_kind: deployment_namespace`
- **AND** the key SHALL NOT be represented as or interpreted as a six-part graph entity ID

#### Scenario: Optional action is not implemented

- **GIVEN** OKF or materialized-view behavior is not present in this SemSource version
- **WHEN** a client requests workbench capabilities
- **THEN** the response marks the known action `unsupported` with a machine-readable reason
- **AND** the client does not need to call a nonexistent feature route

#### Scenario: Version-1 server adds a capability

- **GIVEN** a version-1 client ignores unknown fields and capability keys
- **WHEN** a newer version-1 server adds a query, action, contract, or optional metadata field
- **THEN** the client continues to use known fields without a contract-version change

### Requirement: Capability-driven product composition

The workbench SHALL derive available routes and actions from a SemSource-owned capability contract. It
SHALL NOT assume SemTeams, SemOps, flow-builder, trajectory, or other product-specific routes exist.
Unsupported capabilities SHALL be omitted or displayed as unavailable with a concrete reason rather
than discovered through repeated failing requests.

#### Scenario: Embedded product routes are absent

- **GIVEN** a standalone SemSource backend does not advertise SemTeams or flow-builder capabilities
- **WHEN** the workbench initializes
- **THEN** it does not request those routes or classify their absence as degraded SemSource health

### Requirement: Truthful evidence presentation

The workbench SHALL render confidence, provenance, source, authority, freshness, and timestamps exactly as supplied by
SemSource. Missing values SHALL remain unknown or omitted and SHALL NOT be synthesized. Changed values SHALL refresh the
graph and detail surfaces even when identities are unchanged. An answer SemSource marks as incomplete SHALL show a plain
caveat beside its results, miss or deferral for as long as that answer is shown.

#### Scenario: Evidence metadata is absent

- **GIVEN** a graph response omits confidence, provenance, source, authority, or timestamp values
- **WHEN** the workbench renders the entity or relationship
- **THEN** it shows the values as unknown or omits them instead of inventing defaults

#### Scenario: Stable identity receives new evidence

- **GIVEN** an entity retains the same deterministic ID while its evidence, confidence, freshness, or
  authority attributes change
- **WHEN** the workbench receives the updated state
- **THEN** both its graph projection and detail view display the new attributes

#### Scenario: A miss with limited coverage

- **GIVEN** a search or graph reply holds a miss with `bodies_not_indexed` above 0, `excluded` terms or
  `damaged_entities` above 0
- **WHEN** the panel shows the miss
- **THEN** a caveat beside it says, for each of them, that the word index lacked the full text of that many entities, that
  the word search left out entities containing the terms, or that one graph read skipped that many damaged entities
- **AND** it does not present a count as a fault or as a number of lost matches

#### Scenario: Some matches failed to load

- **GIVEN** a reply holds results and `unhydrated` entries
- **WHEN** the panel shows the results
- **THEN** a caveat beside them says how many matches could not be read, and why

#### Scenario: Only the word search contributed

- **GIVEN** a reply's `merge` is not honoured
- **WHEN** the panel shows the answer
- **THEN** a caveat says that only the word search contributed
- **AND** it shows the supplied reason and code whenever present as plain text

#### Scenario: Only search by meaning contributed

- **GIVEN** a reply's `merge` is honoured with detail `index_not_ready`
- **WHEN** the panel shows the answer
- **THEN** a caveat says that the word index was not ready and only search by meaning contributed

#### Scenario: Every match failed to load

- **GIVEN** a reply is deferred with reason `all_seeds_unhydrated`
- **WHEN** the panel shows the deferral
- **THEN** it says that matches were found and none could be read, and does not blame an index that is not ready

#### Scenario: The graph stays while the next query misses

- **GIVEN** the graph panel shows a graph with a caveat
- **WHEN** the next query is a miss with a different caveat
- **THEN** each caveat is shown with the answer it belongs to

#### Scenario: A source body failed to load

- **GIVEN** a result has no body and a `body_reason`
- **WHEN** the reply is shown
- **THEN** show the supplied `body_reason` beside that result, explain `not_found` as “This lookup did not find the body.” and `error` as “The body could not be read.”, and invent no body

#### Scenario: A version comparison lists every change but lacks bodies

- **GIVEN** a `code_changes` reply without `truncated` has `omitted_bodies: 2` and `failed_bodies: 1`
- **WHEN** the reply is shown
- **THEN** a plain caveat says two bodies were skipped for size and one could not be read

#### Scenario: An answer with nothing to report

- **WHEN** a reply has either no `merge` or an honoured one with detail `merged`
- **AND** `unhydrated` and `excluded` are absent or empty and `damaged_entities` and `bodies_not_indexed` are absent or zero
- **THEN** these five fields add no caveat to that reply

### Requirement: Accessible graph investigation

The graph drill-down SHALL provide a synchronized keyboard- and screen-reader-accessible entity or
result navigator in addition to pointer interaction with the WebGL canvas. Selection in either surface
SHALL identify the same entity and expose its details.

#### Scenario: User navigates without a pointing device

- **WHEN** a keyboard user searches results and selects an entity through the accessible navigator
- **THEN** the graph selection and entity detail surface update without requiring a canvas click

### Requirement: Capability-gated explicit directed graph projection

When `graph_projection` is ready, the drill-down SHALL render supplied nodes, directed relationships, typed facts and
evidence metadata. Node and edge handles SHALL be opaque. Each graph reply, even for a repeated query or a truncated
graph, SHALL replace the display and reset selection to the queried symbol's entity or otherwise the first resolved
entity. The graph truncation caveat SHALL appear if and only if `graph.truncated` is true, regardless of top-level truncation.

#### Scenario: Drill-down uses the governed graph contract

- **GIVEN** `graph_projection` is ready
- **WHEN** the user requests a graph
- **THEN** SemSource supplies the projection through `POST /code-context/context` with `want: ["graph"]`, or through
  `POST /doc-context/context` for a document or configuration entity opened from a result
- **AND** SemSource adds no parallel projection endpoint and the drill-down requires no GraphQL
- **AND** the workbench draws only explicit edges, never inferring them from property values or fusion role maps
- **AND** a handle without node details appears only as a visibly unresolved endpoint of an explicit edge

#### Scenario: The graph capability is unsupported or not ready

- **WHEN** SemSource reports `graph_projection` as unsupported or not ready
- **THEN** the workbench shows the supplied reason and keeps supported non-graph capabilities usable
- **AND** it does not request, infer or synthesize a replacement graph

#### Scenario: Governed graph projection is unavailable

- **GIVEN** SemSource advertises `graph_projection` as unsupported with reason
  `upstream_contract_pending`
- **WHEN** the workbench loads
- **THEN** it presents source, readiness, project, and search surfaces that are supported
- **AND** it shows graph drill-down as unavailable with the supplied reason
- **AND** it does not request or infer graph nodes or relationships

#### Scenario: Parallel directed relationships are rendered

- **GIVEN** two entities have multiple predicates in one direction and a different predicate in the
  opposite direction
- **WHEN** the workbench renders the backend projection
- **THEN** it preserves each directed relationship without collapsing it into an undirected edge

#### Scenario: Literal resembles an entity identifier

- **GIVEN** a property literal has a dotted string value that resembles a deterministic entity ID but
  the backend does not classify it as a relationship
- **WHEN** the workbench renders the property
- **THEN** it remains a literal fact and does not create a graph edge

#### Scenario: Edge endpoint details are not returned

- **GIVEN** the backend returns an explicit directed edge whose source or target handle has no node
  detail in the bounded projection
- **WHEN** the workbench renders the projection
- **THEN** it creates an unresolved display stub only for that explicit opaque handle
- **AND** it does not infer identity, label, type, facts, or evidence for the endpoint
- **AND** this holds even if an earlier reply gave that entity's details

#### Scenario: Partial projection omits previously displayed items

- **GIVEN** the panel shows the graph of one query with an entity selected
- **WHEN** another query returns a truncated graph without some of those entities and relationships
- **THEN** only the entities and relationships of the new reply are shown
- **AND** the selection follows the new reply: the queried symbol's entity, otherwise the first resolved entity
- **AND** a line in the displayed graph's limits says "Some facts, relationships or evidence may be missing."
  It names no cause and does not advise a retry.

#### Scenario: Complete projection omits previously displayed items

- **GIVEN** the panel shows a truncated graph with its caveat
- **WHEN** another query returns an untruncated graph
- **THEN** only the entities and relationships of the new reply are shown, and the truncation caveat is gone

#### Scenario: A query brings no graph

- **GIVEN** the panel shows a graph with an entity selected
- **WHEN** the next query is a miss, is deferred, fails or is cancelled
- **THEN** the graph, its selection and its caveats stay as they were

#### Scenario: An entity is chosen

- **GIVEN** the panel shows a graph
- **WHEN** the user chooses one of its entities
- **THEN** its supplied details are shown, no query is sent and the graph does not change

### Requirement: Backend parity for workbench actions

Every state-changing or artifact-producing workbench action SHALL invoke a SemSource-owned backend
contract also available to non-UI automation through HTTP, MCP, or CLI. The UI SHALL NOT define a
browser-only source, materialized-view, evidence, or OKF policy.

#### Scenario: Workbench executes an existing search action

- **GIVEN** SemSource advertises a supported source or graph search action
- **WHEN** a user invokes that action in the workbench
- **THEN** the browser calls the same SemSource search contract available to headless clients and
  displays its result and readiness metadata

### Requirement: The workbench tolerates every legitimate backend state

The workbench SHALL render usefully for every state the backend contract can legitimately report —
including `reset_required` index states, fusion error statuses beyond 400/503/504, and source
inventories containing multiple instances of one repo (distinct branch/language) — degrading the
affected panel, never the whole page.

#### Scenario: reset_required degrades gracefully

- **WHEN** the capabilities contract reports index state `reset_required`
- **THEN** the workbench renders with the affected capability marked degraded/not-ready and the
  rest of the page functional

#### Scenario: Two branches of one repo

- **WHEN** the source inventory lists two sources differing only by branch
- **THEN** the sources list renders both entries (no duplicate-key failure)

### Requirement: Readiness display refreshes

The open workbench SHALL re-check readiness, sources and project summary without a reload: every 10 seconds while not
ready or after a failed check, otherwise every 30 seconds. Checks SHALL retain same-project data and panel state for
unchanged routes and contracts. Block graph queries while not ready. Index lag alone SHALL NOT block tools. The
overall-readiness banner SHALL reflect (or name) the dependencies it covers, never claiming readiness while one is
building or the last check failed.

#### Scenario: Panel unlocks on readiness

- **WHEN** the structural index becomes ready while the page is open
- **THEN** the graph panel becomes usable without a manual reload

#### Scenario: A check runs during an investigation

- **GIVEN** the page shows sources, a project summary, search results and a graph
- **WHEN** a background check is in flight
- **THEN** all of them stay on screen with their selections, and no loading text replaces them

#### Scenario: The backend restarts

- **GIVEN** everything was ready and the page shows search results and a graph
- **WHEN** a later check fails
- **THEN** a banner says the workbench is disconnected and that the page shows the last loaded data
- **AND** overall readiness reads unknown
- **AND** the search and graph panels keep their queries, results and selections
- **AND** the banner goes away after the next successful check

#### Scenario: A file save leaves an index briefly behind

- **GIVEN** the search and graph panels show results
- **WHEN** a check reports their capabilities as `not_ready` with the same route and contract
- **THEN** both panels keep their results, and the graph panel shows the supplied reason and disables submit and retry
- **AND** the search panel names each lagging index, shows its supplied reason and can still run a tool
- **AND** the graph panel's submit is enabled again after a check reports the capability ready
- **AND** both panels always label displayed results “Query results. Readiness checks do not refresh these results.”

#### Scenario: Only one resource fails to refresh

- **GIVEN** the page shows a source inventory or project summary
- **WHEN** a check succeeds for readiness but that resource is not ready or fails
- **THEN** the last good data stays on screen together with the reason it could not be refreshed

#### Scenario: The backend comes back as another project

- **GIVEN** the page shows data for one project key
- **WHEN** a check reports a different project key
- **THEN** the earlier project's sources, summary, search results and graph are dropped

### Requirement: Drill-down presents resolved knowledge first

The graph drill-down SHALL present resolved entities before unresolved endpoints, select the
queried symbol's entity by default when present, and group/de-emphasize unresolved endpoint
classes (`builtin:`, `external:`, unhydrated in-graph references) so investigation starts from
knowledge, not noise.

#### Scenario: Queried symbol selected

- **WHEN** a drill-down query resolves the queried symbol
- **THEN** that entity is selected by default and unresolved endpoints are grouped below the
  resolved entities

### Requirement: The search panel runs the agent read tools

The search panel SHALL run `code_context`, `code_search`, `doc_context`, `code_impact`, `graph_search` and `code_changes`
by calling the MCP endpoint agents use, with the arguments the server's own tool list declares. It SHALL refuse any other
tool name without sending a request, and SHALL leave an empty argument out of the call. SemSource SHALL add no route or
second implementation of a tool for the workbench.

#### Scenario: Each tool is run once

- **GIVEN** a ready backend that advertises the endpoint
- **WHEN** a person runs each of the six tools with its required arguments
- **THEN** each run sends one `tools/call` with that tool's name and exactly the arguments entered
- **AND** the page shows that call's reply, its tool and the arguments sent

#### Scenario: Automation makes the same call

- **WHEN** an MCP client without the workbench calls `code_impact` with the same arguments on an unchanged graph
- **THEN** its text content equals the exact text the workbench shows

#### Scenario: A source-changing tool is not reachable from the panel

- **GIVEN** the endpoint's tool list also holds `add_source`, `remove_source` and `source_status`
- **WHEN** the panel offers its tools
- **THEN** none of the three is offered, and asking the client to run one sends no request

#### Scenario: The server refuses an argument

- **WHEN** a person runs `code_search` with `limit` 51
- **THEN** the page sends it and shows the error text an agent receives, marked as an error

#### Scenario: An index is behind

- **GIVEN** the semantic index is not ready
- **WHEN** a person runs `code_search`
- **THEN** the page says the semantic index is not ready, sends the call and shows the reply

#### Scenario: A run is cancelled

- **WHEN** a person cancels a running tool
- **THEN** the page stops waiting, shows no reply for it, tells the server to cancel the call and closes its session

### Requirement: A tool reply is shown whole

The search panel SHALL show every field and value of a tool's reply, in the reply's order, whether or not it knows the
field, and SHALL offer the exact reply text. It SHALL NOT hide, rename, sort or shorten any of it, and SHALL render it only
as text. Sentences that explain limits are added beside the reply and replace nothing.

#### Scenario: Paging and completeness are visible

- **WHEN** a `code_impact` reply has a `dependents` block with `complete: false`, a `note`, a `total` and a `next_offset`
- **THEN** all four are shown with that block's entries

#### Scenario: The backend adds a field

- **GIVEN** a reply holds a field this workbench version has never seen
- **WHEN** the reply is shown
- **THEN** the field's name and value are on the page

#### Scenario: A body holds markup

- **WHEN** a returned body contains `<script>` or other HTML
- **THEN** it is shown as literal text and nothing in it runs

#### Scenario: A reply is not JSON

- **WHEN** a tool returns plain text
- **THEN** the text is shown unchanged

### Requirement: The capability document names the agent tool endpoint

The capability document SHALL list `agent_tools` under `queries` as `ready`, with method `POST` and the path at which the
MCP endpoint is mounted, and no readiness dependency. The contract version SHALL stay 1.

#### Scenario: The advertised path answers

- **WHEN** a client sends MCP `initialize` to the advertised `agent_tools` path
- **THEN** SemSource's MCP server answers

#### Scenario: An older backend does not list it

- **GIVEN** a capability document without `agent_tools`
- **WHEN** the workbench loads
- **THEN** the search panel says the tools are not advertised and sends no tool call

### Requirement: A result opens in the graph view

The search panel SHALL offer to open a result in the existing graph view when the result's full entity ID is known and a
graph route serves its kind. Opening SHALL query exactly that entity by its full ID through the advertised routes. A
result without one, and every git, media, folder and repository entity, SHALL have no such action. The workbench SHALL NOT
build an entity ID.

#### Scenario: A short code ID opens its own entity

- **GIVEN** two repositories both hold `golang.function.main-go-Start` and a `code_search` reply lists both
- **WHEN** a person opens the second in the graph view
- **THEN** the graph shows and selects the entity of the second result's repository

#### Scenario: A passage opens

- **WHEN** a person opens a `doc_context` passage
- **THEN** the graph view queries the advertised document route with that passage's full ID and selects the passage

#### Scenario: A passage opens while word search is off

- **GIVEN** `doc_context` is `partial` and the panel shows a graph
- **WHEN** a person opens a passage
- **THEN** the query is sent, and the shown graph stays until a reply that holds a graph replaces it

#### Scenario: No route draws the entity

- **WHEN** a `graph_search` reply lists a commit and a folder
- **THEN** both are shown in full and neither has an action to open it

#### Scenario: The full ID is not known

- **WHEN** a result has a short ID and the backend sent no full ID for it
- **THEN** the result has no action to open it

#### Scenario: The graph is not ready

- **GIVEN** `graph_projection` is not ready
- **WHEN** a reply with openable code results is shown
- **THEN** the action is disabled and the supplied reason is shown

