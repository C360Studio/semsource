# Delta: fusion-gateway

## ADDED Requirements

### Requirement: Go function and method dependents disclose uses as a value

Each paged Go function or method seed SHALL carry a `dependents.note` on healthy and incomplete reads that begins
with: "This index links only calls made inside function and method bodies, so it can omit uses as a value (a struct
field, an argument, a map or slice entry) and calls in package-level variable initializers." `note` SHALL NOT change
`complete`.

#### Scenario: A factory used only as a value

- **GIVEN** semengine indexed and healthy, where `CreateGraphIndexSpatial` is called only from test files and its
  one production use is `Factory: CreateGraphIndexSpatial` inside `Register`
- **WHEN** `code_impact` is called with `{"query": "CreateGraphIndexSpatial"}`
- **THEN** its dependents list the test callers with `"complete": true` and a `note` beginning with that sentence

#### Scenario: A Go method carries the note

- **WHEN** `code_impact` resolves a Go method seed on a healthy read
- **THEN** its dependents carry `"complete": true` and a `note` beginning with that sentence

#### Scenario: A failed read of a Go function keeps the note

- **WHEN** `code_impact` resolves a Go function seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` beginning with that sentence

## MODIFIED Requirements

### Requirement: Go interface dependents disclose what the index omits

Each paged Go interface seed SHALL carry a `dependents.note` on healthy and incomplete reads: "This index can omit
implementers declared in external test packages or build-constrained files, implementers outside the interface's
own package and its importing packages, other interfaces with the same or a larger method set, and references inside
function bodies." `note` SHALL NOT change `complete`. Only Go interfaces, functions and methods carry a note.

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

- **WHEN** `code_impact` resolves a Go struct or a Python class
- **THEN** its dependents carry no `note`
