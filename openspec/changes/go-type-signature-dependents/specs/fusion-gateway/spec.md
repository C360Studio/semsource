## ADDED Requirements

### Requirement: Impact walks receiver edges

The code lens SHALL walk `code.relationship.receiver` for impact, relations and paths, with incoming role
`receiver_of`, in every code language. It SHALL NOT walk `code.relationship.parameter` or
`code.relationship.returns`.

#### Scenario: Methods of a Go type

- **GIVEN** a Go struct `T` with a method `func (t *T) M()`, a function `F(a T)` and a function `G() T`
- **WHEN** `code_impact` resolves `T`
- **THEN** its dependents list `M` under `receiver_of`, the closure counts it, and neither `F` nor `G` is listed

#### Scenario: A Python class's methods

- **GIVEN** a Python class `C` with method `m`
- **WHEN** `code_impact` resolves `C`
- **THEN** its dependents list `m` under `receiver_of`

#### Scenario: A shadowing type parameter adds nothing

- **GIVEN** a Go struct `T` beside `func Identity[T any](v T) T` and `func (b Box[T]) Echo(v T) T`
- **WHEN** `code_impact` resolves the struct `T`
- **THEN** neither `Identity` nor `Echo` is listed

## MODIFIED Requirements

### Requirement: Go type dependents disclose that functions using the type are not indexed

Each paged Go struct or named type seed SHALL carry a `dependents.note` on healthy and incomplete reads: "This
index links a Go type from type declarations, package-level variable and constant types, and its methods'
receivers in the same module, so it can omit functions and methods that take, return, build or convert it, map and
function types that use it, and references from another module." Its `dependents.complete` SHALL be `false` on
every read.

#### Scenario: A struct with methods, returned and built only by functions

- **GIVEN** semsource indexed and healthy, where `ManifestPayload` has methods `Schema`, `Validate`, `MarshalJSON`
  and `UnmarshalJSON`, is returned and built by `marshalManifest` and built by `RegisterPayloads`, and no type
  declaration names it
- **WHEN** `code_impact` is called with `{"query": "ManifestPayload"}`
- **THEN** semsource's `ManifestPayload` dependents list the four methods under `receiver_of`, do not list
  `marshalManifest` or `RegisterPayloads`, and carry `"complete": false` and that `note`

#### Scenario: A named type carries the note

- **WHEN** `code_impact` resolves a Go named type seed (`type Phase string`) on a healthy read
- **THEN** its dependents carry `"complete": false` and that `note`

#### Scenario: A failed read of a Go struct keeps the note

- **WHEN** `code_impact` resolves a Go struct seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and that `note`

#### Scenario: A healthy Go function read pages unchanged

- **WHEN** `code_impact` resolves a Go function seed with more dependents than one page on a healthy read
- **THEN** its dependents carry a `next_offset` and `"complete": false`
