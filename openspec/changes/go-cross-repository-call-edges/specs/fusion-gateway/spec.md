# Delta: fusion-gateway

## ADDED Requirements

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

Each paged Go function or method seed SHALL carry a `dependents.note` on healthy and incomplete reads, whether its
page lists no caller, only callers from its own repository, or callers from another repository too: "Cross-repository
Go callers may be missing when the caller is in a Go workspace, its module has a replacement covering the import, or
its local package could not be inspected." `note` SHALL NOT change `complete` or any dependent's `linked_by`.

#### Scenario: A method with a cross-repository caller carries the note

- **GIVEN** semengine and semsource are indexed on one instance and healthy
- **WHEN** `code_impact` is called with `{"query": "SubscribeForRequests"}`
- **THEN** semengine's `(*Client).SubscribeForRequests` dependents carry `"complete": true`, that `note`, and the
  `caller` `(*Component).subscribeVerb` with `"linked_by": "import_path_and_symbol"`

#### Scenario: A function with no caller carries the note

- **WHEN** `code_impact` resolves a Go function no indexed code calls
- **THEN** its dependents carry no entries, `"complete": true` and that `note`

#### Scenario: A failed read of a Go function keeps the note

- **WHEN** `code_impact` resolves a Go function seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and the same `note`

## MODIFIED Requirements

### Requirement: Go interface dependents disclose what the index omits

Each paged Go interface seed SHALL carry a `dependents.note` on healthy and incomplete reads: "This index can omit
implementers declared in external test packages or build-constrained files, implementers outside the interface's
own package and its importing packages, other interfaces with the same or a larger method set, and references inside
function bodies." `note` SHALL NOT change `complete`. No other seed SHALL carry it; a Go function or method seed
carries the cross-repository note instead, and any other seed carries no `note`.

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
