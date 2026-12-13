## ADDED Requirements

### Requirement: Impact walks signature and receiver edges

The code lens SHALL walk `code.relationship.parameter`, `code.relationship.returns` and
`code.relationship.receiver` for impact, relations and paths, with incoming roles `parameter_of`, `returned_by` and
`receiver_of`, in every code language. A function or method listed under one of these roles SHALL appear once per
role however many of its parameters name the seed.

#### Scenario: A Go function that returns a struct is its dependent

- **GIVEN** semsource indexed and healthy, where `marshalManifest` returns `ManifestPayload`
- **WHEN** `code_impact` is called with `{"query": "ManifestPayload"}` and every page is followed
- **THEN** semsource's `ManifestPayload` dependents list `marshalManifest` under `returned_by`

#### Scenario: Parameters and methods of a Go type

- **GIVEN** a Go struct `T`, a function `F(a, b T)` and a method `func (t *T) M()`
- **WHEN** `code_impact` resolves `T`
- **THEN** its dependents list `F` once under `parameter_of` and `M` under `receiver_of`, and the closure counts both

#### Scenario: A Python class's methods

- **GIVEN** a Python class `C` with method `m` and a function `build() -> C`
- **WHEN** `code_impact` resolves `C`
- **THEN** its dependents list `m` under `receiver_of` and `build` under `returned_by`

#### Scenario: A built-in parameter type adds nothing

- **WHEN** a function's only parameters are built-in types
- **THEN** no seed gains it as a dependent and no dangling entry appears

## MODIFIED Requirements

### Requirement: Go type dependents disclose that functions using the type are not indexed

Each paged Go struct or named type seed SHALL carry a `dependents.note` on healthy and incomplete reads: "This
index links a Go type from type declarations, package-level variable and constant types, and function signatures
and receivers in the same module, so it can omit functions that build or convert it in their bodies, map, channel,
function, generic and variadic types that use it, and references from another module." Its `dependents.complete` SHALL be `false` on every read.

#### Scenario: A struct returned by one function and built by another

- **GIVEN** semsource indexed and healthy, where `ManifestPayload` is returned and built by `marshalManifest` and
  built in a function literal inside `RegisterPayloads`, and no type declaration names it
- **WHEN** `code_impact` is called with `{"query": "ManifestPayload"}`
- **THEN** semsource's `ManifestPayload` dependents list `marshalManifest` under `returned_by`, do not list
  `RegisterPayloads`, and carry `"complete": false` and that `note`

#### Scenario: A named type carries the note

- **WHEN** `code_impact` resolves a Go named type seed (`type Phase string`) on a healthy read
- **THEN** its dependents carry `"complete": false` and that `note`

#### Scenario: A failed read of a Go struct keeps the note

- **WHEN** `code_impact` resolves a Go struct seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and that `note`

#### Scenario: A healthy Go function read stays complete

- **WHEN** `code_impact` resolves a Go function seed with more dependents than one page on a healthy read
- **THEN** its dependents carry `"complete": true` and a `next_offset`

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

#### Scenario: A parameter of the interface type is listed

- **GIVEN** a Go function `Publish(g Graphable)`
- **WHEN** `code_impact` resolves `Graphable`
- **THEN** its dependents list `Publish` under `parameter_of`

#### Scenario: A failed read of a Go interface keeps the note

- **WHEN** `code_impact` resolves a Go interface seed and its neighbors read fails
- **THEN** its dependents carry `"complete": false` and the same `note`

#### Scenario: Other seeds carry no note

- **WHEN** `code_impact` resolves a Go constant or a Python class
- **THEN** its dependents carry no `note`
