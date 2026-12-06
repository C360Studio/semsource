# Delta: fusion-gateway

## ADDED Requirements

### Requirement: Dependents name the classes the index does not record

A seed's dependents SHALL carry `note`, one sentence naming the dependent classes the index never records for the
seed's language and kind, when there are any, and SHALL omit it otherwise. For a Go interface the note SHALL name
implementers in packages that neither declare nor import the interface's package, interfaces whose methods include
it, implementers in external test packages, and uses inside function bodies. `note` SHALL NOT change `complete`.

#### Scenario: A Go interface's dependents say what is not listed

- **GIVEN** a healthy read of `graph.Graphable` (a Go interface) returning three implementers
- **WHEN** an impact request pages its dependents
- **THEN** its dependents carry `"complete": true`, `total` 3 and a `note` naming each of those four classes

#### Scenario: A failed read stays incomplete with its note

- **WHEN** the neighbors read of a Go interface seed fails
- **THEN** its dependents carry `"complete": false` and the same `note`

#### Scenario: A Go function has no note

- **WHEN** an impact request pages the dependents of a Go function
- **THEN** its dependents carry no `note`
