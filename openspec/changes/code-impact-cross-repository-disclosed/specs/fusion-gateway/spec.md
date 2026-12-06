# Delta: fusion-gateway

## ADDED Requirements

### Requirement: Dependents say that other indexed repositories are not linked

When the code lens has more than one boot source system, each paged seed SHALL carry, on healthy and incomplete
reads, a `dependents.note` that ends with: "This list holds dependents in the seed's own repository only: calls and
references from other indexed repositories are not linked." `note` SHALL NOT change `complete`. With one boot source
system, and on the docs lens, no seed SHALL carry this sentence.

#### Scenario: A multi-repository instance discloses unlinked callers

- **GIVEN** a code lens over `github-com-acme-engine` and `github-com-acme-app`, and a healthy graph
- **WHEN** `code_impact` resolves the Go function `SubscribeForRequests` in `github-com-acme-engine`
- **THEN** its dependents carry `"complete": true` and `note` equal to that sentence

#### Scenario: A failed read keeps the disclosure

- **GIVEN** the same two-repository code lens
- **WHEN** a seed's neighbors read fails
- **THEN** its dependents carry `"complete": false` and the same `note`

#### Scenario: A single-repository instance carries no disclosure

- **GIVEN** a code lens over one boot source system
- **WHEN** `code_impact` resolves a Go function
- **THEN** its dependents carry no `note`

## MODIFIED Requirements

### Requirement: Go interface dependents disclose what the index omits

Each paged Go interface seed SHALL carry a `dependents.note` on healthy and incomplete reads that begins with: "This
index can omit implementers declared in test files, implementers outside the interface's own package and its
importing packages, other interfaces with the same or a larger method set, and references inside function bodies."
When present, the cross-repository sentence SHALL follow it after one space. `note` SHALL NOT change
`complete`; no other seed SHALL carry this sentence.

#### Scenario: A healthy read of a Go interface carries the note

- **GIVEN** `graph.Graphable` (a Go interface) with three indexed implementers, a healthy graph and one boot source
  system
- **WHEN** `code_impact` is called with `{"query": "Graphable"}`
- **THEN** its dependents carry `"complete": true`, `total` 3 and `note` equal to that sentence

#### Scenario: A failed read of a Go interface keeps the note

- **WHEN** `code_impact` resolves a Go interface seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and the same `note`

#### Scenario: A Go interface on a multi-repository instance carries both sentences

- **GIVEN** a code lens with two boot source systems
- **WHEN** `code_impact` resolves a Go interface seed
- **THEN** its `note` is the interface sentence, one space, then the cross-repository sentence

#### Scenario: Other seeds carry no note

- **GIVEN** a code lens with one boot source system
- **WHEN** `code_impact` resolves a Go function, a Go struct or a Python class
- **THEN** its dependents carry no `note`
