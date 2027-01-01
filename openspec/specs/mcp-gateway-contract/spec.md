# mcp-gateway-contract Specification

## Purpose
MCP tool results are honest: downstream ADR-060 handler errors surface as
`isError` results (RequestClassified, never the plain-Request footgun), argument
validation stays strict, fusion-backed successes always carry `contract_version`,
and tool descriptions state exactly what each readiness signal guarantees.
## Requirements
### Requirement: Downstream errors are tool errors

The MCP gateway SHALL map downstream handler failures (ADR-060 error envelopes and X-Status
header replies) to MCP error results (`isError: true`) carrying the envelope's message. A
successful fusion-backed tool result SHALL always carry `contract_version`; a response lacking it
SHALL never be returned as success.

The gateway serves two tool families — fusion-backed deterministic tools and substrate graph-query
tools — and this mapping applies to both. A graph-query tool result SHALL NOT be returned as success
unless it carries the substrate's own response payload; the absence of `contract_version` on a
graph-query result SHALL NOT be treated as a failure, because that field belongs to the fusion
contract and the substrate does not emit it.

#### Scenario: ADR-060 envelope surfaces as isError

- **WHEN** a code-context/doc-context handler replies with an ADR-060 error envelope
- **THEN** the MCP tool result has `isError: true` and its text contains the envelope message,
  not a fusion-shaped body

#### Scenario: Success responses are attributable

- **WHEN** a fusion-backed tool call succeeds
- **THEN** the returned payload carries `contract_version`

#### Scenario: A graph-query success carries the substrate payload

- **WHEN** a graph-query tool call succeeds
- **THEN** the result carries the substrate's response payload, and its lack of `contract_version`
  is not treated as a failed response

### Requirement: Signal guarantees are stated truthfully

Tool descriptions and the readiness note SHALL scope their guarantees precisely: the
"miss means genuine absence" claim SHALL be conditioned on `phase == ready` (all sources seeded)
AND `index.ready`, matching the honest gate delivered by this change.

A tool that can answer through more than one retrieval path SHALL state in its description that its
result discloses which path answered, so a thinner answer is not read as a richer one. A tool
description SHALL NOT claim community or LLM-backed reasoning as unconditional when the running
configuration may not provide it, and SHALL NOT claim a guarantee the running configuration cannot
deliver.

#### Scenario: Readiness note matches behavior

- **WHEN** an agent reads the `source_status` note during the seed window
- **THEN** the note does not claim misses are genuine absences for that window

#### Scenario: Multi-path tools advertise their disclosure

- **WHEN** an agent lists the gateway's tools
- **THEN** a tool that can answer through more than one retrieval path states that its result
  discloses which path answered

### Requirement: add_source is a namespaced NATS ingest request

The MCP `add_source` tool SHALL send the requested source as an add request on `graph.ingest.add.{namespace}`, using
the gateway's configured namespace. It SHALL return the reply, including the spawned component handles, to the caller
as a successful tool result.

#### Scenario: A git source is added

- **GIVEN** a gateway configured with namespace `acme` and a responder on `graph.ingest.add.acme`
- **WHEN** a client calls `add_source` with a git URL and branch
- **THEN** the responder receives an add request, and the tool result is not an error and names the spawned component

### Requirement: A read-tool result names each identifiable node's repository

Every node returned by `code_search`, `code_context`, `code_impact` and `doc_context` that carries a handle, every
`code_impact` dependent, and every `graph_search` match SHALL carry a `repository`: the `System` of its entity ID as
`message.ParseEntityID` reads it, the value the `repository` argument takes. Dependents' values SHALL be passed
through from code-context. `relations` refs carry no ID and SHALL NOT be given one.

#### Scenario: Nodes from two repositories are told apart

- **GIVEN** an instance indexing `github-com-c360studio-semengine` and `github-com-c360studio-semsparql`, each with a
  file `reader/reader.go`
- **WHEN** `code_search` returns a node from each
- **THEN** one node carries `"repository": "github-com-c360studio-semengine"` and the other
  `"repository": "github-com-c360studio-semsparql"`, and both carry `"path": "reader/reader.go"`

#### Scenario: A graph_search match names its repository

- **WHEN** `graph_search` returns a match with ID `acme.semsource-1a2b3c.github-com-acme-svc.golang.function.Start`
- **THEN** the match carries `"repository": "github-com-acme-svc"`

### Requirement: A read tool can be scoped to one repository

`code_search`, `code_context`, `code_impact` and `doc_context` SHALL accept an optional `repository` argument and pass
it to the fusion request, so every seed belongs to that repository; dependents SHALL still be reported from every
repository. A `repository` that names no configured source system SHALL be a tool error (`isError: true`) whose text
lists the configured systems, and SHALL NOT be retried as transient. With a short ID it only selects the entity.

#### Scenario: An exact name is answered from one repository

- **GIVEN** `Start` is a method in both `github-com-acme-gateway` and `github-com-acme-engine`
- **WHEN** `code_context` is called with `{"query": "Start", "repository": "github-com-acme-engine"}`
- **THEN** every returned node carries `"repository": "github-com-acme-engine"`

#### Scenario: A dependent in another repository is still listed

- **GIVEN** `github-com-acme-app` calls `NewDecoder` declared in `github-com-acme-engine`
- **WHEN** `code_impact` is called with `{"query": "NewDecoder", "repository": "github-com-acme-engine"}`
- **THEN** the dependents include the caller with `"repository": "github-com-acme-app"`

#### Scenario: An unknown repository is refused

- **WHEN** `doc_context` is called with `{"query": "flake policy", "repository": "github-com-acme-nope"}`
- **THEN** the result has `isError: true` and its text names every configured source system

#### Scenario: A repository beside a short ID need not be configured

- **WHEN** `code_context` is called with a short ID and a `repository` that is no longer configured but holds that entity
- **THEN** that entity returns, and a repository that does not hold it is refused by name

### Requirement: code_impact pages every direct dependent, production first

`code_impact` SHALL accept optional `offset` (default 0) and `limit` (default 25, 1–100), and SHALL return for each
seed its page of direct dependents as the `fusion-gateway` requirements "An impact request can page its seeds' direct
dependents" and "Dependents are listed production first, in pages, with no cutoff" define it. Its nodes SHALL NOT
carry `relations`, `body` or `body_reason`, and it SHALL NOT ask for bodies; `code_context` returns the body.

#### Scenario: Production callers come first

- **GIVEN** `NewDecoder` has 12 test callers and 4 production callers
- **WHEN** `code_impact` is called with `{"query": "NewDecoder", "limit": 5}`
- **THEN** the first 4 dependents have `"test": false`, the fifth has `"test": true`, `total` is 16 and `next_offset`
  is 5

#### Scenario: The rest is reachable

- **WHEN** the same call is repeated with `"offset": 5` and `"limit": 100`
- **THEN** the remaining 11 test callers are listed and `next_offset` is absent

#### Scenario: The body is one call away

- **WHEN** a `code_impact` node's handle is passed to `code_context`
- **THEN** the `code_impact` node carried no `body`, and `code_context` returns that symbol's verbatim body

### Requirement: A search caller chooses the result size

`code_search` and `doc_context` SHALL accept `limit` from 1 to 50 (default 20), returning at most `limit` nodes, and
`bodies`. When `bodies` is omitted, discovery returns headings and an exact passage handle passed to `doc_context`
requests its body. Headings SHALL be requested with the body facet alone, `body` omitted, and every returned
truncation and failure signal kept. A `limit` outside the range SHALL be a tool error.

#### Scenario: A search returns headings by default

- **WHEN** `doc_context` is called with `{"query": "can a PR merge while a known flake issue is open"}`
- **THEN** at most 20 nodes return, none carries `body` or `relations`, and each carries `name`, `path`,
  `handle` and `repository`

#### Scenario: A limit and bodies are honoured

- **WHEN** `code_search` is called with `{"query": "rule deadline timer re-arm", "limit": 3, "bodies": true}`
- **THEN** at most 3 nodes return, each carrying `body` when its hydration succeeded and `body_reason` otherwise

#### Scenario: Truncation and failure signals survive headings

- **WHEN** a headings-only `code_search` reply has `"truncated": true`, an `unhydrated` entry and a node with
  `body_reason`
- **THEN** the result still carries `"truncated": true`, that `unhydrated` entry and that node's `body_reason`

#### Scenario: A limit outside the range is refused

- **WHEN** `code_search` is called with `"limit": 0` or `"limit": 51`
- **THEN** the result has `isError: true`

### Requirement: A handle answers its one node with its body

A full handle, or a short one that names one entity, passed as `query` to `code_context` or `doc_context` SHALL answer exactly that entity, as the
`fusion-gateway` requirement "A full handle resolves as one exact seed" defines, with its body when hydration
succeeds and its `body_reason` otherwise; `doc_context` SHALL request the body for a bare handle without `bodies`.

#### Scenario: A code handle is followed to its body

- **GIVEN** a `code_search` node with handle `acme.semsource-1a2b3c.github-com-acme-svc.golang.function.Start`
- **WHEN** `code_context` is called with that handle as `query`
- **THEN** exactly one node returns, for that entity and, its body having hydrated, its verbatim body

#### Scenario: A docs handle returns the passage body by default

- **WHEN** `doc_context` is called with only a passage handle as `query` and the passage body hydrates
- **THEN** exactly one node returns, carrying that passage's verbatim body

#### Scenario: A handle whose body does not load keeps its reason

- **WHEN** `doc_context` is called with a passage handle whose body cannot be loaded
- **THEN** exactly one node returns, without `body` and with its `body_reason`

### Requirement: A read reply leaves out what it already says

No fusion-backed MCP read result SHALL carry `class`, and no `doc_context` node `fragment`. In a `code_impact` result a
coverage note SHALL be written in full on the first `dependents` block that has it; a later block with the same note
SHALL carry `"note": "Same as <ID>."`, naming that block's key. Every block SHALL keep its own `complete` and `total`.
Fusion replies over HTTP and NATS SHALL be unchanged.

#### Scenario: Two symbols share a note

- **WHEN** `code_impact` answers two Go functions whose notes are byte-equal, both with `complete: false`
- **THEN** the first block carries the note in full, the second carries "Same as " and the first block's key, and both
  carry `"complete": false`

#### Scenario: Different notes are both written

- **WHEN** `code_impact` answers a Go function and a Go struct whose notes differ
- **THEN** each block carries its own note in full

#### Scenario: Class and fragment stay on HTTP

- **WHEN** the same query is sent to `doc_context` over MCP and to `/doc-context/context` over HTTP
- **THEN** the MCP nodes carry neither `class` nor `fragment`, and the HTTP nodes carry both where the engine set them

### Requirement: A read reply's IDs are short

The four fusion-backed read tools SHALL return a code ID as `{domain}.{type}.{instance}` and a passage's as
`{path}#{number}`, on nodes, `dependents` keys and entries. An ID SHALL stay full when the short form and the
repository beside it do not rebuild it under the deployment's authority, or when two nodes of one `code_impact` result
would share it. `graph_search` SHALL keep full IDs.

#### Scenario: A search returns short IDs

- **WHEN** `code_search` returns `acme.semsource-1a2b3c.github-com-acme-svc.golang.function.main-go-Start`
- **THEN** the node's handle is `golang.function.main-go-Start` and its repository `github-com-acme-svc`

#### Scenario: Two symbols with one short form in a reply

- **WHEN** `code_impact` for `New` answers `internal/x/x.go`'s `New` in two repositories
- **THEN** both nodes and both `dependents` keys carry full IDs

#### Scenario: An entity whose ID cannot be rebuilt keeps it

- **WHEN** a returned passage's path was too long to encode, or a node belongs to another authority
- **THEN** its handle is the full ID

### Requirement: A short ID answers exactly one entity or is refused

`code_context` and `code_impact` SHALL accept a short code ID as `query`, and `doc_context` a short passage ID, and look
up which entities have it, within `repository` when sent. One SHALL be answered as its full ID would be. More than one
SHALL be a tool error (`isError: true`) naming their repositories and saying to pass `repository`; none, or a failed
lookup, a tool error saying so. It SHALL NOT be answered by a search or a similar name. Full IDs SHALL keep working.

#### Scenario: A returned ID is passed back unchanged

- **GIVEN** `code_search` returned a node with handle `golang.function.main-go-Start` and repository
  `github-com-acme-svc`, the only repository with that ID
- **WHEN** `code_context` is called with `{"query": "golang.function.main-go-Start"}`
- **THEN** exactly that one entity returns, with its body

#### Scenario: Two repositories have the ID

- **GIVEN** `github-com-acme-a` and `github-com-acme-b` both hold passage 3 of `README.md`
- **WHEN** `doc_context` is called with `{"query": "README.md#3"}`
- **THEN** the result has `isError: true`, its text names both repositories and says to pass `repository`, and no
  passage is returned

#### Scenario: The repository settles it

- **WHEN** the same call adds `"repository": "github-com-acme-b"`
- **THEN** exactly the `github-com-acme-b` passage returns, with its body

#### Scenario: The entity is not there

- **WHEN** `code_context` is called with `golang.function.main-go-Gone`, which no entity has
- **THEN** the result has `isError: true` and says nothing has that ID, and no similar symbol is returned

#### Scenario: The lookup fails

- **WHEN** the lookup of a short ID times out
- **THEN** the result has `isError: true`, and no query is sent on

#### Scenario: Ordinary queries that look similar

- **WHEN** `doc_context` is asked `semengine#932`, or `code_context` is asked `java.util.List`
- **THEN** no lookup is made and the query is answered as before

### Requirement: A caller can ask for the full IDs behind short ones

When a `tools/call` carries `_meta` with `"semsource/full_ids": true`, a fusion-backed read tool's result SHALL carry under
the same `_meta` key a map from repository to short ID to full ID, with one entry for every ID the reply shortened. The
text content SHALL be the same with and without the request. Without it the gateway SHALL add no `_meta`.

#### Scenario: An agent does not ask

- **WHEN** `code_search` is called without that `_meta` key
- **THEN** the result has no `_meta` and its text is unchanged by this requirement

#### Scenario: Two repositories share a short ID

- **GIVEN** a `code_search` reply lists `golang.function.main-go-Start` from `github-com-acme-a` and from
  `github-com-acme-b`
- **WHEN** the call asked for full IDs
- **THEN** each repository's entry maps that short ID to its own entity's full ID

#### Scenario: Dependents are included

- **WHEN** `code_impact` is called with the request and its entries carry short IDs
- **THEN** every shortened node and entry has its full ID in the map, and an ID the reply left full has no entry

