# Delta: fusion-gateway

## ADDED Requirements

### Requirement: Go function and method dependents disclose uses as a value

Each paged Go function or method seed SHALL carry a `dependents.note` on healthy and incomplete reads that begins
with: "This index links only calls made inside function and method bodies, so it can omit uses as a value (a struct
field, an argument, a map or slice entry) and calls in package-level variable initializers." `note` SHALL NOT change
`complete`. On a Go function or method the note is that sentence, one space, and the cross-repository sentence.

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

### Requirement: Go function and method dependents disclose cross-repository callers that may be missing

Each paged Go function or method seed SHALL carry a `dependents.note` on healthy and incomplete reads, whether its
page lists no caller, only callers from its own repository, or callers from another repository too, that ends with
one space followed by: "Cross-repository Go callers may be missing when the caller is in a Go workspace, its module
has a replacement covering the import, or its local package could not be inspected." `note` SHALL NOT change
`complete` or any dependent's `linked_by`.

#### Scenario: A method with a cross-repository caller carries the note

- **GIVEN** semengine and semsource are indexed on one instance and healthy
- **WHEN** `code_impact` is called with `{"query": "SubscribeForRequests"}`
- **THEN** semengine's `(*Client).SubscribeForRequests` dependents carry `"complete": true`, a `note` ending with
  that sentence, and the `caller` `(*Component).subscribeVerb` with `"linked_by": "import_path_and_symbol"`

#### Scenario: A function with no caller carries the note

- **WHEN** `code_impact` resolves a Go function no indexed code calls
- **THEN** its dependents carry no entries, `"complete": true` and a `note` ending with that sentence

#### Scenario: A failed read of a Go function keeps the note

- **WHEN** `code_impact` resolves a Go function seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` ending with that sentence
