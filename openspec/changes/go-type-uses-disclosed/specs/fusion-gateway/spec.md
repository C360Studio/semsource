# Delta: fusion-gateway

## ADDED Requirements

### Requirement: Go type dependents disclose that functions using the type are not indexed

Each paged Go struct or named type seed SHALL carry a `dependents.note` on healthy and incomplete reads: "This
index links a Go type only from type declarations and package-level variable and constant types in the same
module, so it can omit its methods, functions and methods that take, return, build or convert it, map and function
types that use it, and references from another module." `note` SHALL NOT change `complete`.

#### Scenario: A struct built and returned only by functions

- **GIVEN** semsource indexed and healthy, where `ManifestPayload` is returned and built by `marshalManifest` and
  built by `RegisterPayloads`, and no type declaration names it
- **WHEN** `code_impact` is called with `{"query": "ManifestPayload"}`
- **THEN** semsource's `ManifestPayload` dependents carry `"total": 0`, `"complete": true` and that `note`

#### Scenario: A named type carries the note

- **WHEN** `code_impact` resolves a Go named type seed (`type Phase string`) on a healthy read
- **THEN** its dependents carry `"complete": true` and that `note`

#### Scenario: A failed read of a Go struct keeps the note

- **WHEN** `code_impact` resolves a Go struct seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and that `note`

## MODIFIED Requirements

### Requirement: Go interface dependents disclose what the index omits

Each paged Go interface seed SHALL carry a `dependents.note` on healthy and incomplete reads: "This index can omit
implementers declared in external test packages or build-constrained files, implementers outside the interface's
own package and its importing packages, other interfaces with the same or a larger method set, and references in
function signatures and bodies." `note` SHALL NOT change `complete`. Only Go interfaces, structs, named types,
functions and methods carry a note.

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

- **WHEN** `code_impact` resolves a Go constant or a Python class
- **THEN** its dependents carry no `note`
