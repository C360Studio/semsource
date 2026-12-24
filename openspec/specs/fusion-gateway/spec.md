# fusion-gateway Specification

## Purpose
The fusion gateway (`processor/code-context`) answers fused `code_context` /
`doc_context` queries over NATS request/reply and HTTP/JSON by driving the
deterministic fusion engine (`semstreams/pkg/fusion`) against the graph
(`graph.query.*`). It is lens-parameterized — one factory run as a `code`
instance and a `docs` instance — so the same component serves both domains
(ADR-0004). This spec is seeded lazily — it records the gateway behavior that
changes have touched to date (domain-scoped NL retrieval, the HTTP error
envelope and its failure classification, impact seed resolution, and
passage-scoped doc evidence) and is not a full description of the gateway.
## Requirements
### Requirement: Domain-scoped NL retrieval per lens

The fusion gateway SHALL constrain natural-language seed resolution to the
querying lens's own domain, so that in a corpus where one domain is much larger
than another, the smaller domain is not diluted by the larger co-resident one.

When a request does not carry an explicit retrieval scope, the gateway SHALL
default `fusion.Request.Scope` to the entity-ID prefixes of the lens's domain(s),
formed as `{org}.{platform}.{domain}` where `org` is the deployment's single
global org (platform identity), `platform` is `semsource`, and `domain` is each
domain the lens covers:

- the `docs` lens covers the `web` domain;
- the `code` lens covers the AST-parsed language domains (`golang`, `python`,
  `typescript`, `javascript`, `java`, `svelte`).

Scoping is a filter on NL seed resolution only; symbol and prefix resolve modes
are unaffected (per the SemStreams `fusion.Request.Scope` contract). The default
SHALL NOT override a caller-provided scope, and SHALL be omitted (no filter) when
the org is unknown, preserving prior unfiltered behavior.

#### Scenario: A doc-shaped NL query is not diluted by a larger code corpus

- **GIVEN** a corpus with many `{org}.semsource.golang.*` code entities and few
  `{org}.semsource.web.*` doc entities
- **WHEN** a natural-language query is fused through the `docs` lens without an
  explicit scope
- **THEN** the gateway defaults the scope to `{org}.semsource.web` and the
  resolved seeds are doc entities, not code entities

#### Scenario: A code NL query scopes to code-language domains

- **WHEN** a natural-language query is fused through the `code` lens without an
  explicit scope
- **THEN** the gateway defaults the scope to the code-language domain prefixes
  (`{org}.semsource.golang`, `.python`, `.typescript`, `.javascript`, `.java`,
  `.svelte`), so NL seeds resolve from code, not from `web`/`config`/`git`/`media`

#### Scenario: A caller-provided scope is respected

- **WHEN** a request already carries a non-empty `Scope`
- **THEN** the gateway uses that scope verbatim and does not apply the per-lens
  default

#### Scenario: No org identity means no scope filter

- **WHEN** the gateway has no org (empty platform identity, e.g. a standalone or
  test context) and the request carries no scope
- **THEN** no scope is applied and NL seed resolution runs unfiltered, exactly as
  before this capability existed

### Requirement: Versioned fusion HTTP error envelope

Every unsuccessful response produced by a `/code-context/*` or `/doc-context/*` fusion route SHALL
use `Content-Type: application/json` and SHALL contain an `error` object with
`contract_version`, `code`, `class`, `message`, and `retryable`. The contract version SHALL be `1`;
codes SHALL be stable lowercase snake case; class SHALL be `invalid`, `transient`, or `fatal`; and
messages SHALL be sanitized summaries that do not expose raw dependency or internal error text.

#### Scenario: Dependency detail is not exposed

- **GIVEN** a dependency failure contains an internal NATS subject, storage identifier, or entity ID
- **WHEN** either fusion HTTP instance returns the failure
- **THEN** the JSON envelope contains the stable public code and sanitized message
- **AND** the raw internal text is absent from the response body
- **AND** logs contain safe route, verb, code, and class context without requiring verbatim cause text

#### Scenario: Method is not allowed

- **WHEN** a caller uses a method other than POST on a fusion HTTP route
- **THEN** the response is 405 with code `method_not_allowed`, class `invalid`, and retryable `false`
- **AND** the response includes `Allow: POST`

### Requirement: Honest local request classification

The fusion HTTP boundary SHALL classify failures attributable to the caller before invoking or while
decoding the local request. An oversized request SHALL return 413 `request_too_large`; malformed JSON
SHALL return 400 `invalid_json`; and a locally invalid request such as a blank query SHALL return 400
`invalid_request`. These errors SHALL have class `invalid` and retryable `false`. Unknown JSON fields
SHALL remain compatible and SHALL NOT be rejected solely because the server does not use them.

#### Scenario: Oversized body is distinct from malformed JSON

- **WHEN** a request body exceeds the configured fusion HTTP limit
- **THEN** the response is 413 with code `request_too_large`
- **AND** it is not reported as malformed JSON or a dependency failure

#### Scenario: JSON cannot decode

- **WHEN** a bounded request body is not valid JSON
- **THEN** the response is 400 with code `invalid_json`
- **AND** retryable is `false`

#### Scenario: Query is blank

- **WHEN** a decoded fusion request has an empty or whitespace-only query
- **THEN** the response is 400 with code `invalid_request`
- **AND** no graph dependency request is made

### Requirement: Honest dependency and server classification

The fusion HTTP boundary SHALL distinguish lifecycle readiness, dependency availability, deadlines,
upstream contract defects, fatal upstream failures, and local internal failures. A fusion component
that has not started SHALL return 503 `component_not_ready`. Explicit transient dependency failures
and `natsclient.IsNoResponders`, `natsclient.ErrNotConnected`, or
`natsclient.ErrCircuitOpen` SHALL return 503 `dependency_unavailable`; a server-side deadline or NATS
request timeout SHALL return 504 `upstream_timeout`; an internally generated upstream request
rejected as invalid or an undecodable upstream response SHALL return 502
`upstream_contract_error`; an explicit fatal or otherwise unclassified dependency-origin failure
SHALL return 502 `upstream_failure`; and an unclassified SemSource-local failure SHALL return 500
`internal_error`. The implementation SHALL preserve request, dependency, and local origin through
typed stages or separated control flow and SHALL NOT classify failures by matching error-message
text. Caller cancellation SHALL stop work without requiring a synthetic response.

#### Scenario: Component has not started

- **WHEN** a fusion HTTP route is called before its component has completed startup
- **THEN** the response is 503 with code `component_not_ready`, class `transient`, and retryable `true`

#### Scenario: Upstream invalid does not blame the caller

- **GIVEN** the fusion engine constructed the graph request
- **WHEN** the graph dependency rejects it as invalid or returns an undecodable contract payload
- **THEN** the HTTP response is 502 with code `upstream_contract_error`
- **AND** it is not returned as a caller-attributable 400

#### Scenario: Temporary dependency failure can be retried

- **WHEN** a graph dependency has no responders, is disconnected, has an open circuit, or returns an
  explicitly transient failure
- **THEN** the response is 503 with code `dependency_unavailable`, class `transient`, and retryable `true`

#### Scenario: Server deadline expires

- **WHEN** the fusion operation exceeds its server-side deadline
- **THEN** the response is 504 with code `upstream_timeout`, class `transient`, and retryable `true`

#### Scenario: Unknown local failure is not made transient

- **WHEN** SemSource encounters an unclassified local failure while serving a fusion HTTP request
- **THEN** the response is 500 with code `internal_error`, class `fatal`, and retryable `false`
- **AND** a generic classifier default does not convert it to a retryable 503

#### Scenario: Unknown dependency failure is not treated as local

- **WHEN** an unclassified error originates in the fusion engine or graph dependency stage
- **THEN** the response is 502 with code `upstream_failure`, class `fatal`, and retryable `false`
- **AND** error-message text is not used to distinguish it from a local failure

### Requirement: Successful fusion semantics remain unchanged

Every successful fusion HTTP request SHALL continue to return the SemStreams `fusion.Response`
unchanged with HTTP 200, except that an impact request carrying a `dependents` page SHALL also receive one top-level
`dependents` field. A not-ready index response and a ready response containing `misses` SHALL be
treated as successful honesty states, not transport failures. The same success and error behavior
SHALL apply to every registered verb under both the code and docs route prefixes.

#### Scenario: Index is not ready

- **WHEN** fusion returns an honesty envelope with `index.ready` false
- **THEN** the HTTP response remains 200 with the original `fusion.Response`
- **AND** it is not converted to `component_not_ready` or `dependency_unavailable`

#### Scenario: Ready query has no result

- **WHEN** fusion returns a ready response containing a miss
- **THEN** the HTTP response remains 200 with the original `misses`
- **AND** it is not converted to 404 or an error envelope

#### Scenario: Code and docs routes stay aligned

- **WHEN** the same success or failure class is exercised through any registered code or docs verb
- **THEN** both component instances return the same status and wire shape

#### Scenario: A paged impact reply adds only its dependents

- **WHEN** an impact request carries a `dependents` page
- **THEN** the reply is the same `fusion.Response` with one added top-level `dependents` field
- **AND** the same request without a page returns a byte-identical `fusion.Response` to today's

### Requirement: Config and git domains are reachable through the query surface

The query surface SHALL be able to answer questions about ingested config-domain entities (e.g.
declared dependency versions) and git-domain entities: their domains participate in an NL lens
scope or a dedicated tool, and their entities carry name-index-visible titles, so no ingested
domain is unreachable through every MCP tool.

#### Scenario: Dependency version is answerable

- **WHEN** an agent asks the MCP surface for the version of a dependency declared in the indexed
  repo's go.mod
- **THEN** a tool returns the declared version from the config-domain entity (not a miss, not a
  code-lens-only result set)

#### Scenario: No silently unreachable domains

- **WHEN** a source type publishes entities into the graph in a default deployment
- **THEN** at least one MCP tool can retrieve those entities, or the source's documentation states
  the gap explicitly

### Requirement: Impact seeds resolve exactly

Symbol-mode resolution SHALL be byte-exact on the display name for the code lens's answer
verbs (context, callers, callees, impact); case-insensitive lookalikes SHALL NOT enter the seed
set or the closure, and zero exact matches SHALL yield the engine's ready+absent miss (with
near-name suggestions), never a lookalike answer. Search keeps case-folded recall — discovery
is where case-insensitivity is a feature. When a name is genuinely ambiguous across packages,
each exact-match candidate SHALL be surfaced as its own explicitly-located seed node, never
silently collapsed into one.

#### Scenario: Case lookalikes excluded

- **WHEN** code_impact is asked about `SystemSlug` while unexported `systemSlug` helpers exist in
  other packages
- **THEN** the lookalikes contribute nothing to the closure and only the exact-match seed(s) are
  reported

#### Scenario: Search recall unchanged

- **WHEN** code_search is asked the same query
- **THEN** case-folded recall still surfaces the lookalikes as candidates

### Requirement: Impact names its dependents

Impact SHALL retain closure counts and `impact.truncated`. By default it SHALL name direct dependents in capped
reverse-role relations. Per-role truncation markers remain a recorded framework ask for this form. A request with a
dependents page SHALL name direct dependents through that page.

#### Scenario: Dependents listed

- **WHEN** the fusion impact verb returns a non-zero closure for a symbol and the request carries no `dependents` page
- **THEN** the response names the direct dependents in the seed node's reverse-role relations
  (up to the documented per-role bound), and the closure counts carry the truncation label

#### Scenario: MCP code_impact names them in pages

- **WHEN** `code_impact` returns a non-zero closure for a symbol
- **THEN** its seed nodes carry no `relations`, and every direct dependent is reachable through the seed's paged
  `dependents`

### Requirement: Doc evidence is passage-scoped

A `doc_context` answer SHALL return passage bodies as evidence rather than whole file bodies. A
returned evidence node MUST correspond to one passage of one document, and its body MUST be the
verbatim stored passage resolved through the passage's own body handle — the gateway MUST NOT slice,
trim, or window a document body itself, consistent with the substrate's pre-sliced-handle contract.

#### Scenario: A query matches part of a long document

- **WHEN** a `doc_context` query matches content inside a document larger than one passage
- **THEN** the evidence node is the matching passage, not the whole document
- **AND** its body is byte-identical to the stored passage body

#### Scenario: A whole document is not returned as one node

- **WHEN** a `doc_context` query resolves against a multi-passage document
- **THEN** no single evidence node carries the concatenated document body

#### Scenario: The gateway performs no body arithmetic

- **WHEN** any docs-lens answer is assembled
- **THEN** each node body is returned exactly as hydrated from its handle
- **AND** no line, offset, or character math is applied to it by SemSource

### Requirement: The docs lens declares passage containment edges

The docs lens SHALL declare the passage-containment predicate in its edge specification with both an
outgoing role resolving a passage to its parent document and an incoming role resolving a document
to its passages. The declaration MUST restrict the edge to the relations facet, so passage
containment does not participate in impact or paths walks.

#### Scenario: Passage expands to its document

- **WHEN** a docs-lens relations query is seeded on a passage entity
- **THEN** the parent document is present under the declared outgoing role

#### Scenario: Document expands to its passages

- **WHEN** a docs-lens relations query is seeded on a parent document entity
- **THEN** its passage entities are present under the declared incoming role

#### Scenario: Containment stays out of the impact walk

- **WHEN** an impact or paths facet is computed for a doc-domain seed
- **THEN** the passage-containment predicate contributes no edges to that walk

#### Scenario: Passage neighbours render with usable references

- **WHEN** a passage appears as a neighbour in a relations listing
- **THEN** its reference carries a name identifying its document and section, and a path

### Requirement: The fusion graph client maps onto graph query verbs

The `fusionnats` client SHALL serve the fusion engine's graph reads over the `graph.query.*` verbs. Its
status read SHALL succeed against a ready graph. A batch entity read SHALL return each requested entity. A
single-entity read of an absent ID SHALL return no entity and no error. A relationship read SHALL return outgoing
edges with the target as the related entity and incoming edges with the source as related. A prefix
resolve SHALL return the IDs of the ingested entities under that prefix.

#### Scenario: Reads against an ingested caller and callee

- **GIVEN** a caller and a callee entity ingested through graph-ingest, with a call edge between them
- **WHEN** the client reads status, both entities in a batch, an absent ID, both edge directions, and the prefix
- **THEN** status succeeds, the batch returns both entities, the absent read returns nothing without error, the
  outgoing edge names the callee, the incoming edge names the caller, and the prefix resolve includes both IDs

#### Scenario: A batch refused as too large is read in halves

- **WHEN** a code-context or doc-context batch read of more than one ID is refused as `response_too_large`
- **THEN** each half is read instead, halving again until each part fits, and the parts return as one read in request
  order

#### Scenario: Any other refused batch fails

- **WHEN** a batch read fails for another reason, or a batch of one ID is refused as `response_too_large`
- **THEN** the read fails and is not split

#### Scenario: Dependents over the payload limit are all listed

- **GIVEN** a seed with 60 callers of about 30 KB each, so a batch of 50 exceeds the 1,048,576-byte NATS limit
- **WHEN** an impact request pages the seed's dependents
- **THEN** all 60 callers are reachable, `total` is 60, and the note names no unread dependent

### Requirement: Code-lens fusion hydrates verbatim bodies from the content store

A code entity whose body was offloaded SHALL carry body-store and body-key handle triples. Fusion requests that
want bodies SHALL dereference those handles over the same content store the producer wrote and return the body
verbatim, alongside the entity's relations, its stamped class, and deterministic provenance.

#### Scenario: A handle written directly is hydrated

- **GIVEN** a function entity whose body is stored under a key and referenced by handle triples
- **WHEN** the code lens fuses it, wanting body and relations
- **THEN** the node's body equals the stored bytes, its relations name the callee, its class is the stamped
  software-code class, and the provenance is deterministic

#### Scenario: A body offloaded by ast-source is hydrated

- **GIVEN** ast-source indexing a real Go tree, offloading bodies to the content store
- **WHEN** a fusion request resolves a function by name and wants its body
- **THEN** the returned body is the function's verbatim source, not a placeholder

### Requirement: A fusion request can name one repository

A code-context or doc-context request SHALL accept an optional `repository` naming one configured boot source system.
Every seed SHALL then belong to that system in every resolve mode, on search and answer verbs alike, and the filter
SHALL apply before the engine's candidate limit. An unknown system, or one beside a non-empty `scope`, SHALL be refused as `invalid_request` before any
graph read. Dependents SHALL stay unscoped; without `repository`, behaviour is unchanged.

#### Scenario: NL search is scoped to one system

- **GIVEN** a code lens booted with systems `github-com-acme-a` and `github-com-acme-b`, org `acme`, platform
  `semsource-1a2b3c`
- **WHEN** a `search` request carries `"repository": "github-com-acme-b"` and no scope
- **THEN** the engine receives a scope holding only `acme.semsource-1a2b3c.github-com-acme-b.{domain}` prefixes

#### Scenario: The 41st exact match is still a seed

- **GIVEN** 40 symbols named `Start` in `github-com-acme-a` that the name index returns ahead of the one `Start` in
  `github-com-acme-b`
- **WHEN** a `context` request for `Start` carries `"repository": "github-com-acme-b"`
- **THEN** the answer is the `github-com-acme-b` `Start`, not a miss

#### Scenario: A scoped symbol search keeps folded matches past the 40th

- **GIVEN** the same 40 `Start` symbols in `github-com-acme-a`, and `Start` and `start` in `github-com-acme-b`
- **WHEN** a `search` request for `Start` carries `"repository": "github-com-acme-b"`
- **THEN** both `github-com-acme-b` symbols are returned and no `github-com-acme-a` symbol is

#### Scenario: An unknown system is refused before any read

- **WHEN** a request carries `"repository": "github-com-acme-z"`
- **THEN** the HTTP response is 400 `invalid_request`, class `invalid`, retryable `false`
- **AND** no graph dependency request is made

#### Scenario: A repository beside an explicit scope is refused

- **WHEN** a request carries `"repository": "github-com-acme-b"` and a non-empty `scope`
- **THEN** the HTTP response is 400 `invalid_request` and no graph dependency request is made

### Requirement: An impact request can page its seeds' direct dependents

An impact request MAY carry a `dependents` page. For each seed node the impact reply returns, the code lens SHALL make
one incoming neighbors read over the lens’s impact predicates. It SHALL hydrate all distinct source IDs from those
reads in batches of at most 50 IDs before ordering and paging each seed’s entries. Each entry SHALL carry `role`,
`name`, `kind`, `path`, `line`, `handle`, `repository` and `test` (set by `code.artifact.test`).

#### Scenario: A dependent with a handle and repository

- **WHEN** a caller `processor/graph-ingest/component.go:88` in `github-com-acme-engine` is listed
- **THEN** its entry carries `"role": "caller"`, that path and line, its entity ID as `handle`,
  `"repository": "github-com-acme-engine"` and `"test": false`

#### Scenario: A failed neighbors read is not an empty list

- **WHEN** the seed's neighbors read fails
- **THEN** that seed's dependents carry `"complete": false` with zero entries, never `"complete": true` and `total` 0

### Requirement: A dependents read that leaves a dependent out says so

If a batch fails or omits a source, the reply SHALL retain entries from successful reads and set `complete: false`
for each seed missing a dependent. A seed's `complete` SHALL be `true` only when its reads left nothing out **and**
the coverage table has a row for the seed's language and kind saying the index records every use of that kind; a
row MAY say so only when a named test shows it. A seed with no row, or with a row that does not say so, SHALL carry
`complete: false`.

#### Scenario: A read that left something out says so

- **WHEN** the seed's neighbors read reports a damaged entity, or one dependent does not hydrate
- **THEN** that seed's dependents carry `"complete": false`, and the dependents that were read are still listed

#### Scenario: A healthy read of a kind the index does not fully record

- **WHEN** `code_impact` resolves a Go constant or a Python class on a healthy read
- **THEN** its dependents carry `"complete": false`

#### Scenario: A row that records every use

- **GIVEN** a coverage row saying the index records every use of its language and kind
- **WHEN** `code_impact` resolves a seed of that kind on a healthy read
- **THEN** its dependents carry `"complete": true`, and on a failed read `"complete": false`

#### Scenario: The note opens with what a read left out

- **WHEN** a seed's reads leave something out, whatever its language
- **THEN** its note opens with each sentence below that applies, before every other sentence, and `total` counts only
  the dependents that were read; a seed whose reads left nothing out carries none of these sentences

#### Scenario: Dependents that did not hydrate are counted

- **WHEN** 50 of a seed's 195 dependents do not hydrate
- **THEN** its `total` is 145 and its note begins "Dependents that could not be read, so they are missing from entries
  and total: 50."

#### Scenario: A failed neighbors read is named

- **WHEN** a C function seed's neighbors read fails
- **THEN** its note is "The read of this symbol's dependents failed, so entries and total do not count them."

#### Scenario: Damaged entities are named

- **WHEN** a seed's neighbors read reports 2 damaged entities
- **THEN** its note begins "The index reported 2 damaged entities on this read, so dependents may be missing from
  entries and total."

### Requirement: Dependents are listed production first, in pages, with no cutoff

Entries SHALL be ordered `test: false` first; within each group, the seed's own members (every entry of a
source with a `receiver_of` edge to the seed) after its other dependents; then repository, path, line, role, handle.
A page SHALL hold at most `limit` entries (default 25, 1–100) from `offset` (default 0), with `total`, and
`next_offset` only when entries remain. Every dependent of a healthy, stable graph SHALL be reachable by paging, with
no cutoff on edge count.

#### Scenario: Pages cover every dependent once

- **GIVEN** a seed with 30 callers, 10 of them tests
- **WHEN** the impact request pages with `limit` 25, then with `offset` 25
- **THEN** the first page holds the 20 production callers then 5 tests with `next_offset` 25, the second the remaining
  5 tests with no `next_offset`, and no entry appears twice

#### Scenario: A production caller past edge 2,000 is reachable

- **GIVEN** a seed with 2,001 test callers and 1 production caller whose edge is read last
- **WHEN** the first page is requested
- **THEN** its first entry is the production caller and `total` is 2,002

#### Scenario: A type's subclass comes before its own methods

- **GIVEN** a Java class `Base` with methods `a()`, `b()` and `Base c(Base other)`, and `class Sub extends Base` in
  a file whose path sorts after `Base`'s, all production code
- **WHEN** the impact request for `Base` pages with `limit` 2
- **THEN** the first entry is `Sub` under `extended_by`, `total` is 6, and paging on lists `a`, `b` and `c` under
  `receiver_of` and `c` under `parameter_of` and `returned_by`

#### Scenario: An own production method still precedes an outside test

- **GIVEN** a Go struct `T` with method `func (t *T) M()` and a test function that takes `T`
- **WHEN** the impact request for `T` is made
- **THEN** `M` under `receiver_of` comes before the test function under `parameter_of`

### Requirement: A full handle resolves as one exact seed

A query that parses as a full entity ID in one of the lens's domains SHALL resolve to exactly that entity, under the
request's `repository` scope, or to a miss when it is absent. An entity whose ID merely starts with the query SHALL
NOT be a seed. Partial-prefix and path queries SHALL keep their existing resolution.

#### Scenario: A code handle beside a similarly named neighbour

- **GIVEN** functions with IDs ending `.golang.function.Start` and `.golang.function.StartAll`
- **WHEN** the code lens is queried with the full `Start` ID
- **THEN** exactly one node returns, the `Start` function

#### Scenario: A docs handle beside a similarly numbered passage

- **GIVEN** passages whose IDs end `-1` and `-10` of one document
- **WHEN** the docs lens is queried with the full `-1` ID
- **THEN** exactly one node returns, the `-1` passage

#### Scenario: An absent handle is a miss

- **WHEN** either lens is queried with a well-formed ID that no entity has
- **THEN** the reply is a miss with no nodes

### Requirement: Go interface dependents disclose what the index omits

Each paged Go interface seed's `dependents.note`, on healthy and incomplete reads, SHALL end with the interface
sentence, scoped to hand-resolved packages. `complete` SHALL be `false`. Go interfaces, structs, named types,
functions, methods, constants and variables carry a note.

#### Scenario: The interface sentence

- **THEN** it reads "In hand-resolved packages, this index can omit implementers declared in external test packages
  or build-constrained files, implementers outside the interface's own package and its importing packages, other
  interfaces with the same or a larger method set, and references in function signatures and bodies."

#### Scenario: A healthy read of a Go interface carries the note

- **GIVEN** `graph.Graphable` (a Go interface) with three indexed production and eight internal test implementers
  and a healthy graph
- **WHEN** `code_impact` is called with `{"query": "Graphable"}` and every page is followed
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence, which no longer names test
  files in general, and the eight test handles appear under the `implemented_by` role with `test: true`

#### Scenario: A failed read of a Go interface keeps the note

- **WHEN** `code_impact` resolves a Go interface seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence

#### Scenario: Other seeds carry no note

- **WHEN** `code_impact` resolves a C function on a healthy read
- **THEN** its dependents carry no `note`

### Requirement: Code answers leave out symbols removed from a live file

The code lens SHALL exclude entities marked `symbol_removed` before counting and paging `code_impact` dependents
and when selecting exact symbol seeds for its answer verbs. If every exact match is excluded, the reply SHALL be a
miss. Their misses SHALL suggest only other symbol-routed names with an eligible seed in the request's repository.
Other stale reasons SHALL stay visible, and a full handle SHALL resolve any entity. Engine-computed relations and
impact counts MAY still include one.

#### Scenario: A removed caller is not a dependent

- **GIVEN** a seed with two callers, one marked `symbol_removed`
- **WHEN** an impact request pages the seed's dependents
- **THEN** only the unmarked caller is listed and `total` is 1

#### Scenario: A name that matches only removed code is a miss

- **GIVEN** the only function titled `subscribeQueries` in scope is marked `symbol_removed`
- **WHEN** `code_context` is asked for `subscribeQueries`
- **THEN** the reply is a miss, not that function

#### Scenario: A miss does not suggest the removed name

- **GIVEN** the only function titled `invalidQueryRequest` is marked `symbol_removed` and a live function is titled
  `InvalidQueryRequest`
- **WHEN** `code_context` is asked for `invalidQueryRequest`
- **THEN** the reply is a miss whose `did_you_mean` is `["InvalidQueryRequest"]`

#### Scenario: A suggestion names a live match in the request's repository

- **GIVEN** a request naming a repository, and a suggested name whose only live match is in another repository
- **WHEN** a code answer verb misses
- **THEN** that name is not in `did_you_mean`; without a repository it is

#### Scenario: A miss does not suggest a name the lens would route as a path

- **GIVEN** a live Go module entity titled `github.com/c360studio/semsource` and no file at that path
- **WHEN** `code_context` is asked for `github.com/c360studio/SemSource`
- **THEN** the reply is a miss whose `did_you_mean` omits `github.com/c360studio/semsource`, as it omits any
  candidate routed as a path, handle or natural-language query

#### Scenario: A live match is kept beside a removed one

- **GIVEN** two functions titled `subscribeQueries`, one marked `symbol_removed`
- **WHEN** `code_context` is asked for `subscribeQueries`
- **THEN** only the unmarked function is a seed

#### Scenario: A deleted file's symbol is still an exact match

- **GIVEN** the only function titled `Run` is marked `path_missing` because its file was deleted
- **WHEN** `code_context` is asked for `Run`
- **THEN** that function is returned

#### Scenario: A marked entity is reachable by handle

- **WHEN** the code lens is queried with the full handle of a marked function
- **THEN** that function is returned

### Requirement: A caller in another repository says how it is linked

A paged dependent whose role is `caller` and whose `repository` differs from its seed's SHALL carry `"linked_by":
"import_path_and_symbol"`: it was linked by import path and symbol name against the other repository's index, not
by the version the caller pins. No other dependent SHALL carry `linked_by`, and `linked_by` SHALL NOT change
`complete`. A dependent's `line` stays its declaration start.

#### Scenario: semsource's call to semengine's method

- **GIVEN** semengine and semsource are indexed on one instance and healthy
- **WHEN** `code_impact` is called with `{"query": "SubscribeForRequests"}`
- **THEN** semengine's `(*Client).SubscribeForRequests` dependents include the `caller` `(*Component).subscribeVerb`
  at `processor/code-context/component.go:281`, the declaration containing the call at line 283, with
  `"repository": "github-com-c360studio-semsource"` and `"linked_by": "import_path_and_symbol"`, and its semengine
  callers carry no `linked_by`

#### Scenario: Other cross-repository roles carry no label

- **WHEN** a seed's `implemented_by` or `referenced_by` dependent lies in another repository
- **THEN** that dependent carries no `linked_by`

### Requirement: Go function and method dependents disclose cross-repository callers that may be missing

On healthy and incomplete reads, every paged Go function or method seed SHALL carry a `dependents.note` holding,
after one space, the other-module text. `complete` SHALL be `false`; the note SHALL NOT change `linked_by`.

#### Scenario: The other-module text

- **THEN** it reads "Go callers in another module, including a module in the same repository, may be missing when the
  caller is in a Go workspace or its module has a replacement covering the import. Cross-repository callers may also
  be missing when the caller's local package could not be inspected."

#### Scenario: A method with a cross-repository caller carries the note

- **GIVEN** semengine and semsource are indexed on one instance and healthy
- **WHEN** `code_impact` is called with `{"query": "SubscribeForRequests"}`
- **THEN** semengine's `(*Client).SubscribeForRequests` dependents carry `"complete": false`, a `note` holding that
  text, and the `caller` `(*Component).subscribeVerb` with `"linked_by": "import_path_and_symbol"`

#### Scenario: A function with no indexed dependents carries the note

- **WHEN** `code_impact` resolves a Go function with no incoming indexed impact edge
- **THEN** its dependents carry no entries, `"complete": false` and a `note` holding that text

#### Scenario: A failed read of a Go function keeps the note

- **WHEN** `code_impact` resolves a Go function seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` holding that text

#### Scenario: A same-repository caller withheld by a replacement is disclosed

- **GIVEN** one repository's module `example.org/one` has `replace example.org/one/api => ./api`, and its caller's
  call to the nested module's `api.Run` is withheld as `external:example.org/one/api.Run`
- **WHEN** `code_impact` resolves `api.Run` on a healthy read
- **THEN** its dependents carry no entries, `"complete": false` and a `note` that ends with the value-use sentence,
  one space, that text, one space, and the one-shot sentence

### Requirement: Go function and method dependents disclose uses as a value

Each paged Go function or method seed's `dependents.note`, on healthy and incomplete reads, SHALL hold after the
stale-importer sentence the value-use sentence, scoped to hand-resolved packages, then the other-module text, then
the one-shot sentence, one space apart. Its `dependents.complete` SHALL be `false` on every read.

#### Scenario: The value-use sentence

- **THEN** it reads "In hand-resolved packages, this index links only calls made inside function and method bodies,
  so it can omit uses as a value (a struct field, an argument, a map or slice entry) and calls in package-level
  variable initializers."

#### Scenario: A factory used only as a value

- **GIVEN** semengine indexed and healthy, where `CreateGraphIndexSpatial` is called only from test files and its
  one production use is `Factory: CreateGraphIndexSpatial` inside `Register`
- **WHEN** `code_impact` is called with `{"query": "CreateGraphIndexSpatial"}`
- **THEN** its dependents carry `"complete": false` and a `note` holding that sentence; where `Register`'s package was
  checked, `Register` is listed with the role `used_by`

#### Scenario: A Go method carries the note

- **WHEN** `code_impact` resolves a Go method seed on a healthy read
- **THEN** its dependents carry `"complete": false` and a `note` holding that sentence

#### Scenario: A failed read of a Go function keeps the note

- **WHEN** `code_impact` resolves a Go function seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` holding that sentence

### Requirement: Go type dependents disclose that functions using the type are not indexed

Each paged Go struct or named type seed's `dependents.note`, on healthy and incomplete reads, SHALL end with the type
sentence, scoped to hand-resolved packages. Its `dependents.complete` SHALL be `false` on every read.

#### Scenario: The type sentence

- **THEN** it reads "In hand-resolved packages, this index links a Go type from type declarations, package-level
  variable and constant types, and function signatures and receivers in the same module, so it can omit functions
  that build or convert it in their bodies, map, channel, function, generic and variadic types that use it, uses it
  cannot bind to one declaration across build variants or test packages, and references from another module."

#### Scenario: A struct built and returned only by functions

- **GIVEN** semsource indexed and healthy, where `ManifestPayload` is returned and built by `marshalManifest` and
  built in a function literal inside `RegisterPayloads`, and no type declaration names it
- **WHEN** `code_impact` is called with `{"query": "ManifestPayload"}`
- **THEN** semsource's `ManifestPayload` dependents list `marshalManifest` under `returned_by` and carry
  `"complete": false` and a `note` ending with that sentence; with `processor/source-manifest` checked, both
  functions are also listed under `used_by`, and with it on hand fallback `RegisterPayloads` is not listed

#### Scenario: A named type carries the note

- **WHEN** `code_impact` resolves a Go named type seed (`type Phase string`) on a healthy read
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence

#### Scenario: A failed read of a Go struct keeps the note

- **WHEN** `code_impact` resolves a Go struct seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence

#### Scenario: A healthy Go function read pages unchanged

- **WHEN** `code_impact` resolves a Go function seed with more dependents than one page on a healthy read
- **THEN** its dependents carry a `next_offset` and `"complete": false`

### Requirement: Go function and method dependents disclose one-shot callers that could not be re-linked

Every paged Go function or method seed's `dependents.note` SHALL end, after one space, with: "A caller indexed once
may be missing if its walk began before the target repository’s declarations were available and its original
checkout could not be verified for re-linking." Its `dependents.complete` SHALL be `false` on every read.

#### Scenario: A one-shot caller whose checkout changed is disclosed

- **GIVEN** a one-shot consumer's checkout was edited after its seed and before semengine's view installed, so its
  call to `NewBodyResolver` is not re-linked
- **WHEN** `code_impact` resolves semengine's `NewBodyResolver` on a healthy read
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence

### Requirement: Impact walks Go checked uses

The code lens SHALL walk `code.relationship.uses` for impact with the incoming role `used_by`, so an impact
request's closure and its paged dependents include each entity with a `uses` edge to the seed. No coverage row SHALL
gain completeness.

#### Scenario: A constant's user is a dependent

- **GIVEN** a function with a `code.relationship.uses` edge to a Go constant
- **WHEN** `code_impact` resolves the constant with a dependents page
- **THEN** the function is listed with the role `used_by`, and the seed's dependents carry `"complete": false`

### Requirement: A Go seed's note says which provider answered

Every paged Go seed, constants, variables and struct fields included, SHALL stay `complete: false` and carry a note naming its
package's provider, read from the seed's published provider in the existing hydration batch (none reads as hand):
the provider sentence, the either-provider sentence, the stale-importer sentence, the other-repository sentences its
kind has, then its kind's sentences, one space apart. Hand limitations SHALL be scoped to hand-resolved packages.

#### Scenario: The provider sentence

- **THEN** after any sentence naming what a read left out, the note of a seed whose provider is `checked` begins with "This symbol's package was type-checked, so uses from
  type-checked packages, functions used as values included, are linked by the type checker.", and any other Go seed
  with "This symbol's package was not type-checked and uses the hand resolver."

#### Scenario: Either provider and stale importers

- **THEN** the provider sentence is followed by "Dependents can come from either provider; the limits below apply
  only to dependents in hand-resolved packages." and "An importer not re-checked since this symbol changed can still
  point to the wrong live target until it is edited or reindexed."

#### Scenario: A checked and a hand Go function

- **WHEN** `code_impact` resolves a Go function whose provider is `checked`, and one whose provider is `hand`
- **THEN** each carries `"complete": false` and its provider sentence, the either-provider and stale-importer
  sentences, the value-use, other-module and one-shot sentences, and no sentence saying the index links only calls

#### Scenario: A Go constant

- **WHEN** `code_impact` resolves a Go constant whose provider is `checked`
- **THEN** its dependents carry `"complete": false` and a note of its provider sentence, the either-provider and
  stale-importer sentences, the other-repository sentence, and "In hand-resolved packages, this index links no use of
  a Go constant or variable."

#### Scenario: A Go struct field

- **WHEN** `code_impact` resolves the Go field `SourceRoots` whose provider is `checked`, read by
  `mcpGatewayComponentConfig` and `ingestHandlerConfig` in a checked package
- **THEN** both are listed as `used_by` dependents, the page carries `"complete": false`, and its note is the
  provider sentence, the either-provider and stale-importer sentences, and "In hand-resolved packages, this index
  links no use of a Go struct field, and it links no use from another repository."

### Requirement: Code search finds Go symbols by the string literals and struct tags they hold

`code_search` SHALL seed, after its normal resolve and in every resolve mode, each live Go symbol in the request's
scope that holds a string literal or struct tag byte-equal to the trimmed query, adding holders the normal resolve
did not already seed. It SHALL NOT change other verbs or the docs lens, SHALL keep literal text out of every
ranking text, and a failed lookup SHALL fail the search.

#### Scenario: A wire subject finds the symbols holding it

- **GIVEN** Go function `QueryVerbs` holds the literal `graph.query.entity` and no symbol is named that
- **WHEN** an agent calls `code_search` with query `graph.query.entity`
- **THEN** the reply's nodes include `QueryVerbs`

#### Scenario: Only a whole, byte-equal literal matches

- **GIVEN** `QueryVerbs` holds `graph.query.entity` and no symbol holds `graph.query` or `Graph.Query.Entity`
- **WHEN** an agent searches `graph.query` or `Graph.Query.Entity`
- **THEN** `QueryVerbs` is not seeded by a literal

#### Scenario: A struct tag finds its struct

- **GIVEN** struct `ManifestSource` has a field tagged `json:"index_interval,omitempty"`
- **WHEN** an agent calls `code_search` with query `json:"index_interval"`
- **THEN** the reply's nodes include `ManifestSource`

#### Scenario: Searching a value finds only its holder

- **GIVEN** `var a, b = "x", "y"` and no other holder of `x`
- **WHEN** an agent calls `code_search` with query `x`
- **THEN** `a` is seeded by a literal and `b` is not

#### Scenario: Raw and ignored tags do not match

- **GIVEN** a struct field tagged `json:"index_interval,omitempty"` and another tagged `json:"-"`
- **WHEN** an agent searches `json:"index_interval,omitempty"` or `json:"-"`
- **THEN** the struct is not seeded by a literal

#### Scenario: A query no value can equal skips the lookup

- **GIVEN** a query empty after trimming or longer than 200 bytes
- **WHEN** an agent calls `code_search`
- **THEN** no literal lookup is sent and the answer is the normal resolve's

#### Scenario: Exact verbs ignore literals

- **GIVEN** only literals hold `graph.query.entity`
- **WHEN** an agent calls `code_context` or `code_impact` with that query
- **THEN** the answer is a miss, as before

#### Scenario: Literals stay out of ranking text

- **GIVEN** the text suffixes graph-lexical, graph-embedding and graph-clustering are configured with
- **WHEN** any literal predicate is matched against them
- **THEN** none selects it, and no literal predicate is a label or alias predicate

#### Scenario: A failed lookup fails the search

- **GIVEN** the literal lookup times out
- **WHEN** an agent calls `code_search`
- **THEN** the search fails with a classified dependency error, not the name hits alone

### Requirement: Go type and value dependents disclose uses from other repositories that may be missing

Each paged Go struct, named type, interface, constant or variable seed's `dependents.note`, on healthy and incomplete
reads, SHALL hold the other-repository sentence after the stale-importer sentence, and an interface's SHALL then hold
the implementer sentence. The kind's sentence SHALL follow them, last. Function, method and field notes SHALL NOT
carry either sentence.

#### Scenario: The other-repository sentence

- **THEN** it reads "Whatever the provider, a use from another repository can be missing when the using module is in a
  Go workspace or has a replacement covering the import, when the using file is under a build constraint, when that
  repository was last indexed before this one, or when this symbol is declared more than once or in a
  build-constrained file."

#### Scenario: The implementer sentence

- **THEN** it reads "A type in another repository that implements this interface without naming it is not linked."

#### Scenario: A type used from another repository

- **GIVEN** semengine and semsource are indexed on one instance and healthy, and semengine's package is hand-resolved
- **WHEN** `code_impact` is called with `{"query": "Triple"}` scoped to semengine
- **THEN** its dependents list semsource's checked users under `used_by` with semsource's `repository`, carry
  `"complete": false`, and a note holding the other-repository sentence and ending with the type sentence

#### Scenario: An interface with no dependents

- **WHEN** `code_impact` resolves a Go interface with no incoming indexed edge
- **THEN** its note holds both sentences in order and ends with the interface sentence

### Requirement: Impact walks signature and receiver edges

The code lens SHALL declare `code.relationship.parameter`, `code.relationship.returns` and
`code.relationship.receiver` for impact, relations and paths, with incoming roles `parameter_of`, `returned_by` and
`receiver_of`. Code-context SHALL walk, list or project these edges only when the source is a Go, Java or Python
entity, in every facet and the graph projection. A function or method listed under one of these roles SHALL appear
once per role however many of its parameters name the seed.

#### Scenario: A Go function that returns a struct is its dependent

- **GIVEN** semsource indexed and healthy, where `marshalManifest` returns `ManifestPayload`
- **WHEN** `code_impact` is called with `{"query": "ManifestPayload"}` and every page is followed
- **THEN** semsource's `ManifestPayload` dependents list `marshalManifest` under `returned_by`

#### Scenario: Parameters and methods of a Go type

- **GIVEN** a Go struct `T`, a function `F(a, b T)` and a method `func (t *T) M()`
- **WHEN** `code_impact` resolves `T`
- **THEN** its dependents list `F` once under `parameter_of` and `M` under `receiver_of`, and the closure counts both

#### Scenario: Methods of a generic Go type

- **GIVEN** a generic Go type `View[T any]` with a method `func (v *View[T]) Run()`
- **WHEN** `code_impact` resolves `View`
- **THEN** its dependents list `Run` under `receiver_of`

#### Scenario: A shadowing type parameter adds nothing

- **GIVEN** a Go struct `T` beside `func Identity[T any](v T) T` and `func (b Box[T]) Echo(v T) T`, parsed by the Go parser
- **WHEN** `code_impact` resolves the struct `T`
- **THEN** neither `Identity` nor `Echo` is listed

#### Scenario: A method of another build variant is not listed

- **GIVEN** `impl_darwin.go` and `impl_linux.go` each declaring `Platform` with one method, parsed by the Go parser
- **WHEN** `code_impact` resolves darwin's `Platform` and, separately, linux's
- **THEN** each lists only its own file's method under `receiver_of`

#### Scenario: Java and Python types list their methods and signature users

- **GIVEN** a Python class `C` with method `m` and a function `build() -> C`, and a Java class `J` with method
  `J copy(J j)`, each indexed
- **WHEN** `code_impact` resolves `C` and, separately, `J`
- **THEN** `C` lists `m` under `receiver_of` and `build` under `returned_by`, and `J` lists `copy` once under each of
  `receiver_of`, `parameter_of` and `returned_by`

#### Scenario: The shadowed type is not a dependent's target

- **GIVEN** `Server.java` with top-level `class Config {}` and `class Server { static class Config {} Config cfg; Config
  copy(Config c) { return c; } }`, indexed
- **WHEN** `code_impact` resolves `Server.Config` and, separately, the top-level `Config`
- **THEN** `Server.Config` lists `cfg` and `copy`, and the top-level `Config` lists neither

#### Scenario: TypeScript signature edges are not walked or projected

- **GIVEN** a TypeScript `function make(x: K): K` beside class `K`, indexed
- **WHEN** `code_impact` resolves `K`, and the context route is called with `want: ["graph"]` for `make` and `K`
- **THEN** `K` lists no entry under `parameter_of` or `returned_by`, no projected edge carries
  `code.relationship.parameter` or `code.relationship.returns`, and each projection's other edges, evidence and
  `truncated` are unchanged

#### Scenario: A Go graph request shows its signature edges

- **GIVEN** a Go struct `T` and `func F(t T) T`, indexed
- **WHEN** the context route is called with `want: ["graph"]` for `F` and, separately, for `T`
- **THEN** `F`'s projection has outgoing `parameter` and `returns` edges to `T`, and `T`'s has the same edges
  incoming from `F`

### Requirement: Rust dependents disclose what the index omits

Each paged Rust seed's `dependents` SHALL carry `"complete": false` and a `note` ending with its kind's text, on healthy
and incomplete reads. The function text SHALL serve functions and methods, the type text structs, enums, traits and type
aliases, and the last text every other kind.

#### Scenario: The function text

- **THEN** it reads "This index links a Rust function only to calls whose path names it: f(), module::f(), Type::f(),
  Self::f(), and self.m() on a method of the type itself. It never links a call on any other value, a trait method, a
  function used as a value, a call inside a macro other than the standard assertion and printing macros, or a call from
  another repository (#800). On a type with type parameters it also omits a method whose name another impl block or a
  trait may give (#822)."

#### Scenario: The type text

- **THEN** it reads "This index links a Rust type or trait only to its impl blocks. It never links a derive, a field,
  parameter or return type, a supertrait, a use inside a body, or a use from another repository (#800)."

#### Scenario: The text for every other kind

- **THEN** it reads "This index links no use of this kind of Rust symbol (#800)."

#### Scenario: A method called only on values

- **GIVEN** `semembed` indexed, where `next_wave` is called only as `queue.next_wave()`
- **WHEN** `code_impact` resolves `next_wave`
- **THEN** its dependents list no caller, carry `"complete": false`, and the note holds the function text

#### Scenario: A struct

- **GIVEN** `semembed` indexed, where `InferenceQueue` has one impl block and is the type of two fields
- **WHEN** `code_impact` resolves `InferenceQueue`
- **THEN** its dependents list the impl block, carry `"complete": false`, and the note holds the type text

#### Scenario: A failed read keeps the note

- **WHEN** the neighbors read of a Rust seed fails
- **THEN** its dependents carry `"complete": false` and a note ending with its kind's text

### Requirement: Code search finds TypeScript, JavaScript and Svelte literal holders

`code_search` SHALL seed TypeScript, JavaScript and Svelte entities holding a literal byte-equal to the trimmed query
exactly as it seeds Go symbols, in the same lookup and reply, and its tool description SHALL name those languages
with Go.

#### Scenario: A route finds both halves of a contract

- **GIVEN** Go function `prepareFullMux` and TypeScript constant `TRIPLES_ENDPOINT` both hold `/graph/triples`
- **WHEN** an agent calls `code_search` with query `/graph/triples`
- **THEN** the reply's nodes include `prepareFullMux` and `TRIPLES_ENDPOINT`

#### Scenario: A literal only TypeScript holds is found

- **GIVEN** only a TypeScript symbol holds `/flowbuilder/flows`
- **WHEN** an agent calls `code_search` with that query
- **THEN** the reply's nodes include that symbol and the answer is not a miss

### Requirement: TypeScript, JavaScript and Svelte dependents disclose what the index omits

Each paged TypeScript, JavaScript or Svelte seed's `dependents` SHALL carry `"complete": false` and a `note` ending
with its kind's text, on healthy and incomplete reads. The function text SHALL serve functions and methods, the
hierarchy text TypeScript and JavaScript classes and interfaces, the unlinked type text TypeScript and JavaScript type
aliases and enums and Svelte interfaces and type aliases, the component text Svelte components, and the last text
constants, variables and files.

#### Scenario: The function text

- **THEN** it reads "This index links a TypeScript, JavaScript or Svelte function only to calls inside a function's
  body that name it: f() on a function of the same file or one imported from a module in the same tree, ns.f()
  through a namespace import, and this.m() on a method of the class itself. It never links a call at a file's or
  script's top level or in Svelte markup, a call on any other value, a call chain, a computed call, a call through a
  re-export past one hop, a function used as a value, or a call through an unresolved package import or from another
  repository (#799)."

#### Scenario: The hierarchy text

- **THEN** it reads "This index links a TypeScript or JavaScript class only to the classes that extend it, and an
  interface only to the classes that implement it and the interfaces that extend it. It never links a parameter or
  return type, even in its own file, a new expression, a field or variable type, a type argument such as Promise<T>,
  a use inside a body, an extends or implements in a Svelte script, or a use through an unresolved package import or
  from another repository (#799)."

#### Scenario: The unlinked type text

- **THEN** it reads "This index links no use of a TypeScript or JavaScript type alias or enum, or of a Svelte
  interface or type alias: an extends or implements naming it, a parameter or return type, a field or variable type
  and a use inside a body are not linked (#799)."

#### Scenario: The component text

- **THEN** it reads "This index links a Svelte component only to the components whose markup renders it as <X />
  through a default import whose specifier itself ends in .svelte and names its file in the same tree: relative, or
  through $lib or tsconfig or jsconfig paths. It never links an import whose specifier does not end in .svelte, even
  one a paths alias maps to the file, a component from a package, a dotted tag such as <UI.Button>, a dynamic
  component, an import { default as X }, a use outside markup such as mount(App), or a use from another repository."

#### Scenario: The text for every other kind

- **THEN** it reads "This index links no use of this kind of TypeScript, JavaScript or Svelte symbol (#799)."

#### Scenario: A method called on a value

- **GIVEN** a TypeScript method `load` called only as `store.load()`
- **WHEN** `code_impact` resolves `load`
- **THEN** its dependents list no caller, carry `"complete": false`, and the note holds the function text

#### Scenario: A component rendered by another

- **GIVEN** `Button.svelte`, and `App.svelte` whose script default-imports `./Button.svelte` and whose markup renders
  `<Button />`
- **WHEN** `code_impact` resolves `Button`
- **THEN** its dependents list `App` under `referenced_by`, carry `"complete": false`, and the note holds the
  component text

#### Scenario: A component imported through a paths alias

- **GIVEN** a `jsconfig.json` mapping `@ui/*` to `./*`, and `App.svelte` importing `@ui/Button.svelte` and rendering
  `<Button />`
- **WHEN** `code_impact` resolves `Button`
- **THEN** its dependents list `App` under `referenced_by`; with `@button` mapped to `./Button.svelte` and imported as
  `@button`, in a `tsconfig.json` or a `jsconfig.json`, they list none, and the note holds the component text either way

#### Scenario: A failed read keeps the note

- **WHEN** the neighbors read of a TypeScript, JavaScript or Svelte seed fails
- **THEN** its dependents carry `"complete": false` and a note ending with its kind's text

### Requirement: Java dependents disclose what the index omits

Each paged Java seed's `dependents` SHALL carry `"complete": false` and a `note` ending with its kind's text, on
healthy and incomplete reads. The method text SHALL serve methods and constructors, the type text classes,
interfaces, enums and records, and the last text fields and files.

#### Scenario: The method text

- **THEN** it reads "This index links a Java method or constructor only to calls whose receiver it can read from a
  declaration: m() and this.m() in its own class or a subclass, x.m() on a declared parameter, local variable or
  field, Type.m(), and new Type(...). It never links a call among overloads that take the same number of arguments,
  a call made through an interface or superclass method it overrides, a call chain, super.m(), a field access such as
  this.x.m(), a var-declared variable, a method reference, a statically imported method, a call in a field
  initializer or initializer block, or a call inside an anonymous or local class (#801)."

#### Scenario: The type text

- **THEN** it reads "This index links a Java type to the types that extend or implement it and to its own methods. It
  links a field, parameter or return type naming it only when the type is declared in the same file or is a member
  type in scope. It never links a field, parameter or return type naming a top-level type from another file or by
  its package name, a type argument such as List<T>, a local variable, a new expression, a static call, an
  annotation, a cast or instanceof, or a use from another repository (#801)."

#### Scenario: The text for every other kind

- **THEN** it reads "This index links no use of this kind of Java symbol (#801)."

#### Scenario: A field typed with a class from another file

- **GIVEN** public class `C` in `p/C.java`, and `package p; class App extends p.C { C field; C run(C x) { return x;
  } }` in `p/App.java`
- **WHEN** `code_impact` resolves `C`
- **THEN** its dependents list `App` under `extended_by` and neither `field` nor `run`, carry `"complete": false`,
  and the note holds the type text

#### Scenario: A failed read keeps the note

- **WHEN** the neighbors read of a Java seed fails
- **THEN** its dependents carry `"complete": false` and a note ending with its kind's text

### Requirement: Python dependents disclose what the index omits

Each paged Python seed's `dependents` SHALL carry `"complete": false` and a `note` ending with its kind's text, on
healthy and incomplete reads. The function text SHALL serve functions and methods, the type text classes and
dataclasses, and the last text constants, variables and files.

#### Scenario: The function text

- **THEN** it reads "This index links a Python function only to calls inside a function's body that name it: f() on
  a function of the same module or one imported from a module in the same tree, m.f() through an imported module or
  its alias, and self.m() or cls.m() on a method of the class itself. It never links a call at a module's top level
  or in a class body, a call on any other object, self.m() on a method a parent class defines, a class
  instantiation, a function used as a value, a call in a parameter default, or a call from another repository
  (#802)."

#### Scenario: The type text

- **THEN** it reads "This index links a Python class only to its subclasses, its methods, and the parameters, return
  types and module variables annotated with its name, bare or through an imported module or its alias (m.C). It
  never links an instantiation, an annotation that wraps it such as Optional[C], list[C] or C | None, a use inside a
  body, or a use from another repository (#802)."

#### Scenario: The text for every other kind

- **THEN** it reads "This index links no use of this kind of Python symbol (#802)."

#### Scenario: A failed read keeps the note

- **WHEN** the neighbors read of a Python seed fails
- **THEN** its dependents carry `"complete": false` and a note ending with its kind's text

