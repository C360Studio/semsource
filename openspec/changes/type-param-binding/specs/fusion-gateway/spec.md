## ADDED Requirements

### Requirement: Impact walks Go signature and receiver edges

The code lens SHALL declare `code.relationship.parameter`, `code.relationship.returns` and
`code.relationship.receiver` for impact, relations and paths, with incoming roles `parameter_of`, `returned_by` and
`receiver_of`. Code-context SHALL walk, list or project an edge of these predicates only when its source is a Go
entity, in every facet and the graph projection. A function or method listed under one of these roles SHALL appear
once per role however many of its parameters name the seed.

#### Scenario: A Go function that returns a struct is its dependent

- **GIVEN** semsource indexed and healthy, where `marshalManifest` returns `ManifestPayload`
- **WHEN** `code_impact` is called with `{"query": "ManifestPayload"}` and every page is followed
- **THEN** semsource's `ManifestPayload` dependents list `marshalManifest` under `returned_by`

#### Scenario: Parameters and methods of a Go type

- **GIVEN** a Go struct `T`, a function `F(a, b T)` and a method `func (t *T) M()`
- **WHEN** `code_impact` resolves `T`
- **THEN** its dependents list `F` once under `parameter_of` and `M` under `receiver_of`, and the closure counts both

#### Scenario: A shadowing type parameter adds nothing

- **GIVEN** a Go struct `T` beside `func Identity[T any](v T) T` and `func (b Box[T]) Echo(v T) T`, parsed by the Go parser
- **WHEN** `code_impact` resolves the struct `T`
- **THEN** neither `Identity` nor `Echo` is listed

#### Scenario: A method of another build variant is not listed

- **GIVEN** `impl_darwin.go` and `impl_linux.go` each declaring `Platform` with one method, parsed by the Go parser
- **WHEN** `code_impact` resolves darwin's `Platform` and, separately, linux's
- **THEN** each lists only its own file's method under `receiver_of`

#### Scenario: Java, TypeScript and Python signature edges are not walked

- **GIVEN** a Python class `C` with method `m` and a function `build() -> C`, and a Java class `J` with method
  `J copy(J j)`, each stored with its receiver, parameter and return triples
- **WHEN** `code_impact` resolves `C` and, separately, `J`
- **THEN** neither lists an entry under `receiver_of`, `parameter_of` or `returned_by`

#### Scenario: A graph request shows no non-Go signature edge

- **GIVEN** `Server.java` with top-level `class Config {}` and `class Server { static class Config {} Config
  copy(Config c) { return c; } }`, a Python `build() -> C` beside class `C`, and a TypeScript
  `function make(x: K): K` beside class `K`, all indexed
- **WHEN** the context route is called with `want: ["graph"]` for `Server.copy`, the top-level `Config`, `build`,
  `C`, `make` and `K` in turn
- **THEN** no projected edge carries `code.relationship.parameter`, `code.relationship.returns` or
  `code.relationship.receiver`, and each projection's other edges, evidence and `truncated` are unchanged

#### Scenario: A Go graph request shows its signature edges

- **GIVEN** a Go struct `T` and `func F(t T) T`, indexed
- **WHEN** the context route is called with `want: ["graph"]` for `F` and, separately, for `T`
- **THEN** `F`'s projection has outgoing `parameter` and `returns` edges to `T`, and `T`'s has the same edges
  incoming from `F`

## MODIFIED Requirements

### Requirement: Go type dependents disclose that functions using the type are not indexed

Each paged Go struct or named type seed SHALL carry the Go type-use `dependents.note` on healthy and incomplete
reads, and its `dependents.complete` SHALL be `false` on every read.

#### Scenario: The note names what the index links and omits

- **WHEN** `code_impact` resolves a Go struct seed on a healthy read
- **THEN** its `dependents.note` is "This index links a Go type from type declarations, package-level variable and
  constant types, and function signatures and receivers in the same module, so it can omit functions that build or
  convert it in their bodies, map, channel, function, generic and variadic types that use it, uses it cannot bind
  to one declaration across build variants or test packages, and references from another module."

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

#### Scenario: A healthy Go function read pages unchanged

- **WHEN** `code_impact` resolves a Go function seed with more dependents than one page on a healthy read
- **THEN** its dependents carry a `next_offset` and `"complete": false`
