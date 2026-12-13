## MODIFIED Requirements

### Requirement: Go type dependents disclose that functions using the type are not indexed

Each paged Go struct or named type seed SHALL carry a `dependents.note` on healthy and incomplete reads: "This
index links a Go type only from type declarations and package-level variable and constant types in the same
module, so it can omit its methods, functions and methods that take, return, build or convert it, map and function
types that use it, and references from another module." Its `dependents.complete` SHALL be `false` on every read.

#### Scenario: A struct built and returned only by functions

- **GIVEN** semsource indexed and healthy, where `ManifestPayload` is returned and built by `marshalManifest` and
  built by `RegisterPayloads`, and no type declaration names it
- **WHEN** `code_impact` is called with `{"query": "ManifestPayload"}`
- **THEN** semsource's `ManifestPayload` dependents carry `"total": 0`, `"complete": false` and that `note`

#### Scenario: A named type carries the note

- **WHEN** `code_impact` resolves a Go named type seed (`type Phase string`) on a healthy read
- **THEN** its dependents carry `"complete": false` and that `note`

#### Scenario: A failed read of a Go struct keeps the note

- **WHEN** `code_impact` resolves a Go struct seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and that `note`

#### Scenario: A healthy Go function read stays complete

- **WHEN** `code_impact` resolves a Go function seed with more dependents than one page on a healthy read
- **THEN** its dependents carry `"complete": true` and a `next_offset`
