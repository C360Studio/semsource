# Delta: fusion-gateway

## MODIFIED Requirements

### Requirement: Go interface dependents disclose what the index omits

Each paged Go interface seed SHALL carry a `dependents.note` on healthy and incomplete reads: "This index can omit
implementers declared in external test packages or build-constrained files, implementers outside the interface's
own package and its importing packages, other interfaces with the same or a larger method set, and references inside
function bodies." `note` SHALL NOT change `complete`, and no other seed SHALL carry it.

#### Scenario: A healthy read of a Go interface carries the note

- **GIVEN** `graph.Graphable` (a Go interface) with three indexed production and eight internal test implementers
  and a healthy graph
- **WHEN** `code_impact` is called with `{"query": "Graphable"}` and every page is followed
- **THEN** its dependents carry `"complete": true` and that `note`, which no longer names test files in general,
  and the eight test handles appear under the `implemented_by` role with `test: true`

#### Scenario: A failed read of a Go interface keeps the note

- **WHEN** `code_impact` resolves a Go interface seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and the same `note`

#### Scenario: Other seeds carry no note

- **WHEN** `code_impact` resolves a Go function, a Go struct or a Python class
- **THEN** its dependents carry no `note`
