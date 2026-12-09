## MODIFIED Requirements

### Requirement: Go function and method dependents disclose cross-repository callers that may be missing

Each paged Go function or method seed SHALL carry a `dependents.note` on healthy and incomplete reads, whatever
callers its page lists: "Go callers in another module, including a module in the same repository, may be missing
when the caller is in a Go workspace or its module has a replacement covering the import. Cross-repository callers
may also be missing when the caller's local package could not be inspected." `note` SHALL NOT change `complete` or
any dependent's `linked_by`.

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

#### Scenario: A same-repository caller withheld by a replacement is disclosed

- **GIVEN** one repository's module `example.org/one` has `replace example.org/one/api => ./api`, and its caller's
  call to the nested module's `api.Run` is withheld as `external:example.org/one/api.Run`
- **WHEN** `code_impact` resolves `api.Run` on a healthy read
- **THEN** its dependents carry no entries, `"complete": true` and that `note`
