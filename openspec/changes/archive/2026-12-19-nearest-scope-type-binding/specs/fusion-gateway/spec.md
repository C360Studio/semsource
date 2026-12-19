## RENAMED Requirements

- FROM: `### Requirement: Impact walks Go signature and receiver edges`
- TO: `### Requirement: Impact walks signature and receiver edges`

## MODIFIED Requirements

### Requirement: Impact walks signature and receiver edges

The code lens SHALL declare `code.relationship.parameter`, `code.relationship.returns` and
`code.relationship.receiver` for impact, relations and paths, with incoming roles `parameter_of`, `returned_by` and
`receiver_of`. Code-context SHALL walk, list or project these edges only when the source is a Go, Java or Python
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

#### Scenario: Methods of a generic Go type

- **GIVEN** a generic Go type `View[T any]` with a method `func (v *View[T]) Run()`
- **WHEN** `code_impact` resolves `View`
- **THEN** its dependents list `Run` under `receiver_of`

#### Scenario: A shadowing type parameter adds nothing

- **GIVEN** a Go struct `T` beside `func Identity[T any](v T) T` and `func (b Box[T]) Echo(v T) T`, parsed by the Go parser
- **WHEN** `code_impact` resolves the struct `T`
- **THEN** neither `Identity` nor `Echo` is listed

#### Scenario: A method of another build variant is not listed

- **GIVEN** `impl_darwin.go` and `impl_linux.go` each declaring `Platform` with one method, parsed by the Go parser
- **WHEN** `code_impact` resolves darwin's `Platform` and, separately, linux's
- **THEN** each lists only its own file's method under `receiver_of`

#### Scenario: Java and Python types list their methods and signature users

- **GIVEN** a Python class `C` with method `m` and a function `build() -> C`, and a Java class `J` with method
  `J copy(J j)`, each indexed
- **WHEN** `code_impact` resolves `C` and, separately, `J`
- **THEN** `C` lists `m` under `receiver_of` and `build` under `returned_by`, and `J` lists `copy` once under each of
  `receiver_of`, `parameter_of` and `returned_by`

#### Scenario: The shadowed type is not a dependent's target

- **GIVEN** `Server.java` with top-level `class Config {}` and `class Server { static class Config {} Config cfg; Config
  copy(Config c) { return c; } }`, indexed
- **WHEN** `code_impact` resolves `Server.Config` and, separately, the top-level `Config`
- **THEN** `Server.Config` lists `cfg` and `copy`, and the top-level `Config` lists neither

#### Scenario: TypeScript signature edges are not walked or projected

- **GIVEN** a TypeScript `function make(x: K): K` beside class `K`, indexed
- **WHEN** `code_impact` resolves `K`, and the context route is called with `want: ["graph"]` for `make` and `K`
- **THEN** `K` lists no entry under `parameter_of` or `returned_by`, no projected edge carries
  `code.relationship.parameter` or `code.relationship.returns`, and each projection's other edges, evidence and
  `truncated` are unchanged

#### Scenario: A Go graph request shows its signature edges

- **GIVEN** a Go struct `T` and `func F(t T) T`, indexed
- **WHEN** the context route is called with `want: ["graph"]` for `F` and, separately, for `T`
- **THEN** `F`'s projection has outgoing `parameter` and `returns` edges to `T`, and `T`'s has the same edges
  incoming from `F`
