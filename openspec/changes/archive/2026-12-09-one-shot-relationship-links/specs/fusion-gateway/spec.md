# Delta: fusion-gateway

## ADDED Requirements

### Requirement: Go function and method dependents disclose one-shot callers that could not be re-linked

Every paged Go function or method seed's `dependents.note` SHALL end, after one space, with: "A caller indexed once
may be missing if its walk began before the target repository’s declarations were available and its original
checkout could not be verified for re-linking." `note` SHALL NOT change `complete`.

#### Scenario: A one-shot caller whose checkout changed is disclosed

- **GIVEN** a one-shot consumer's checkout was edited after its seed and before semengine's view installed, so its
  call to `NewBodyResolver` is not re-linked
- **WHEN** `code_impact` resolves semengine's `NewBodyResolver` on a healthy read
- **THEN** its dependents carry `"complete": true` and a `note` ending with that sentence

## MODIFIED Requirements

### Requirement: Go function and method dependents disclose cross-repository callers that may be missing

On healthy and incomplete reads, every paged Go function or method seed SHALL carry a `dependents.note` holding,
after one space: "Go callers in another module, including a module in the same repository, may be missing when the
caller is in a Go workspace or its module has a replacement covering the import. Cross-repository callers may also
be missing when the caller's local package could not be inspected." `note` SHALL NOT change `complete` or any
dependent's `linked_by`.

#### Scenario: A method with a cross-repository caller carries the note

- **GIVEN** semengine and semsource are indexed on one instance and healthy
- **WHEN** `code_impact` is called with `{"query": "SubscribeForRequests"}`
- **THEN** semengine's `(*Client).SubscribeForRequests` dependents carry `"complete": true`, a `note` holding that
  text, and the `caller` `(*Component).subscribeVerb` with `"linked_by": "import_path_and_symbol"`

#### Scenario: A function with no caller carries the note

- **WHEN** `code_impact` resolves a Go function no indexed code calls
- **THEN** its dependents carry no entries, `"complete": true` and a `note` holding that text

#### Scenario: A failed read of a Go function keeps the note

- **WHEN** `code_impact` resolves a Go function seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and a `note` holding that text

#### Scenario: A same-repository caller withheld by a replacement is disclosed

- **GIVEN** one repository's module `example.org/one` has `replace example.org/one/api => ./api`, and its caller's
  call to the nested module's `api.Run` is withheld as `external:example.org/one/api.Run`
- **WHEN** `code_impact` resolves `api.Run` on a healthy read
- **THEN** its dependents carry no entries, `"complete": true` and a `note` that is the value-use sentence, one
  space, that text, one space, and the one-shot sentence

### Requirement: Go function and method dependents disclose uses as a value

Each paged Go function or method seed SHALL carry a `dependents.note` on healthy and incomplete reads that begins
with: "This index links only calls made inside function and method bodies, so it can omit uses as a value (a struct
field, an argument, a map or slice entry) and calls in package-level variable initializers." `note` SHALL NOT change
`complete`. The note is that sentence, then the other-module text, then the one-shot sentence, one space apart.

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
