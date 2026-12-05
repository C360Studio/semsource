## ADDED Requirements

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
for each seed missing a dependent.

#### Scenario: A read that left something out says so

- **WHEN** the seed's neighbors read reports a damaged entity, or one dependent does not hydrate
- **THEN** that seed's dependents carry `"complete": false`, and the dependents that were read are still listed

### Requirement: Dependents are listed production first, in pages, with no cutoff

Entries SHALL be ordered `test: false` first, then by repository, path, line, role and handle. A page SHALL hold at
most `limit` entries (default 25, 1–100) from `offset` (default 0), with `total`, and `next_offset` only when entries
remain. Every dependent of a healthy, stable graph SHALL be reachable by paging, with no cutoff on edge count.

#### Scenario: Pages cover every dependent once

- **GIVEN** a seed with 30 callers, 10 of them tests
- **WHEN** the impact request pages with `limit` 25, then with `offset` 25
- **THEN** the first page holds the 20 production callers then 5 tests with `next_offset` 25, the second the remaining
  5 tests with no `next_offset`, and no entry appears twice

#### Scenario: A production caller past edge 2,000 is reachable

- **GIVEN** a seed with 2,001 test callers and 1 production caller whose edge is read last
- **WHEN** the first page is requested
- **THEN** its first entry is the production caller and `total` is 2,002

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

## MODIFIED Requirements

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
