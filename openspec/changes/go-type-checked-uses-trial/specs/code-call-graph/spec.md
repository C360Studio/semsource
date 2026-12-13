## ADDED Requirements

### Requirement: Go uses are type-checked at ingest where the toolchain can load the package

After the hand pass of a Go watch path, ast-source SHALL load each module under it with Go's package loader and, for
each package that type-checks without errors, SHALL add to the hand pass's entities: `calls` where a resolved
declaration is a call's callee, `implements` where a named type's value or pointer method set implements an
interface in the loaded packages, and `uses` from the innermost enclosing entity for every other resolved use.

#### Scenario: A constant used in a function body

- **GIVEN** a checked package whose function `NewReader` assigns the package constant `DefaultSubject` in its body
- **THEN** `NewReader` has a `code.relationship.uses` edge to `DefaultSubject`'s entity

#### Scenario: A function used as a value

- **GIVEN** a checked package whose registry function stores `CreateX` in a struct field without calling it
- **THEN** the registry function has a `code.relationship.uses` edge to `CreateX`, and no `calls` edge

#### Scenario: An implementer the hand resolver cannot key

- **GIVEN** a checked package whose struct implements an interface with a method taking `context.Context` and a
  method returning a channel
- **THEN** the struct has a `code.relationship.implements` edge to the interface

#### Scenario: A watch edit re-checks its package

- **WHEN** a file in a checked package is edited to use another package-level declaration
- **THEN** the file's republish carries the new `uses` edge from the edited function

### Requirement: Checked Go edges target only indexed declarations

A checked edge SHALL target only a package-level declaration or method that maps to an entity the hand pass minted,
by file, start line and name; a declaration in another indexed repository SHALL map through that repository's
admitted declaration as calls do. No checked edge SHALL target a local, parameter, struct field, builtin or an
unindexed module, a pair linked by `references` or `embeds` SHALL get no `uses` edge, and entity IDs SHALL NOT change.

#### Scenario: Nothing outside the index

- **GIVEN** a checked function that reads a local, a parameter, a struct field, `len` and a standard-library constant
- **THEN** it gains no checked edge for any of them, and every entity ID equals the hand pass's

### Requirement: In a checked Go package the type checker wins

In a package that loaded and type-checked without errors, a hand `calls`, `references`, `embeds` or `implements`
edge whose source is in that package and which the checker does not confirm SHALL NOT be published; confirmed hand
edges SHALL stay. `receiver`, `parameter` and `returns` edges SHALL stay hand-built.

#### Scenario: A hand edge the checker does not confirm

- **GIVEN** a checked package in which the hand resolver emitted a `calls` edge the checker resolves elsewhere
- **THEN** that hand edge is not published, and the checker's edge is

### Requirement: A Go package that cannot be checked keeps its hand edges

A package, or a whole module, that fails to load, type-check or finish within its deadline SHALL keep every hand
edge, gain no checked edge, and SHALL NOT fail the pass; the failure SHALL be logged once per pass with its reason.

#### Scenario: No toolchain, no network

- **GIVEN** a Go watch path whose module cannot be loaded (no `go` command, or no network and no module cache)
- **THEN** the pass completes, every hand edge is published as before, and no checked edge is added

#### Scenario: A package with a type error

- **GIVEN** a module in which one package has a type error
- **THEN** that package publishes exactly its hand edges, and the module's other packages are checked
