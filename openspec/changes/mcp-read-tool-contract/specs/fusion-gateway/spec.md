## ADDED Requirements

### Requirement: A fusion request can name one repository

A code-context or doc-context request SHALL accept an optional `repository` field naming one configured boot source
system. Natural-language resolution SHALL then be scoped to that system's lens domain prefixes, and seeds of every
other resolve mode whose entity ID has another system segment SHALL be dropped before fusion. An unknown system, or
one beside a non-empty `scope`, SHALL be refused as `invalid_request` before any graph read; without `repository`
behaviour is unchanged.

#### Scenario: NL search is scoped to one system

- **GIVEN** a code lens booted with systems `github-com-acme-a` and `github-com-acme-b`, org `acme`, platform
  `semsource-1a2b3c`
- **WHEN** a `search` request carries `"repository": "github-com-acme-b"` and no scope
- **THEN** the engine receives a scope holding only `acme.semsource-1a2b3c.github-com-acme-b.{domain}` prefixes

#### Scenario: Symbol seeds from another system are dropped

- **WHEN** a `context` request for `Start` carries `"repository": "github-com-acme-b"` and `Start` exists in both
  systems
- **THEN** only the seed from `github-com-acme-b` is fused

#### Scenario: An unknown system is refused before any read

- **WHEN** a request carries `"repository": "github-com-acme-z"`
- **THEN** the HTTP response is 400 `invalid_request`, class `invalid`, retryable `false`
- **AND** no graph dependency request is made

#### Scenario: A repository beside an explicit scope is refused

- **WHEN** a request carries `"repository": "github-com-acme-b"` and a non-empty `scope`
- **THEN** the HTTP response is 400 `invalid_request` and no graph dependency request is made

### Requirement: The code lens lists a symbol's direct dependents

The code lens SHALL serve a `dependents` verb (`code.v1.dependents`, `POST /code-context/dependents`) that resolves its
query as `impact` does and lists, for each seed, every entity with an incoming edge on a reverse role (caller,
extended_by, implemented_by, referenced_by, embedded_by). Each entry SHALL carry `role`, `name`, `kind`, `path`,
`line`, `handle`, `repository` and `test` (set by `code.artifact.test`). The reply SHALL carry `contract_version`
`"1"`.

#### Scenario: A dependent with a handle and repository

- **WHEN** a caller `processor/graph-ingest/component.go:88` in `github-com-acme-engine` is listed
- **THEN** its entry carries `"role": "caller"`, that path and line, its entity ID as `handle`,
  `"repository": "github-com-acme-engine"` and `"test": false`

#### Scenario: A seed past the hydration bound says so

- **WHEN** a seed has more incoming edges than the hydration bound (2,000)
- **THEN** that seed reports `complete: false`, and a seed within the bound reports `complete: true`

### Requirement: Dependents are listed production first, in pages

Dependent entries SHALL be ordered with `test: false` first, then by repository, path, line and role. A reply SHALL
hold at most `limit` entries (default 25, 1–100) from `offset` (default 0), report `total`, and carry `next_offset`
only when entries remain. With `tests: false`, test entries SHALL be excluded before paging and from `total`.

#### Scenario: Pages cover every dependent once

- **GIVEN** a seed with 30 callers, 10 of them tests
- **WHEN** `dependents` is called with `limit` 25, then with `offset` 25
- **THEN** the first page holds the 20 production callers then 5 tests with `next_offset` 25, the second the remaining
  5 tests with no `next_offset`, and no entry appears twice

#### Scenario: Tests are excluded before paging

- **WHEN** the same seed is listed with `tests: false`
- **THEN** 20 entries return, all `"test": false`, `total` is 20 and `next_offset` is absent
