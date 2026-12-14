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

#### Scenario: Each entity names its provider

- **THEN** every Go entity of a checked package carries provider `checked`, and every other Go entity `hand`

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

#### Scenario: No network, an uncached external dependency

- **GIVEN** no network route, an empty module cache, and a module requiring an external module not in the cache
- **THEN** the pass completes, the packages that could not load publish their hand edges with provider `hand`, the
  failure is logged once with its reason, and a package of that module that did check follows the checked rules

#### Scenario: A self-contained module offline

- **GIVEN** no network route, an empty module cache, and a module with no external dependency
- **THEN** its packages are checked and follow the checked rules

#### Scenario: A package with a type error

- **GIVEN** a module in which one package has a type error
- **THEN** that package publishes exactly its hand edges, and the module's other packages are checked

### Requirement: A Go watch edit reconciles its whole package

A watch edit to a Go file SHALL re-check the file's package and republish, through the existing publisher, every
entity of that package whose edges or provider changed, unchanged sibling files included. When the re-check fails,
every file of the package SHALL be republished with its hand edges and provider `hand`. Importers outside the
package are not re-checked.

#### Scenario: An alias retarget reaches an unchanged sibling

- **GIVEN** a checked package where `a.go` declares `type Client = A`, both `A` and `B` define `Run`, and the
  untouched `b.go` declares `func use(c Client) { c.Run() }`
- **WHEN** `a.go` is edited to `type Client = B`
- **THEN** `use` is republished with a `calls` edge to `B.Run` and no edge to `A.Run`

#### Scenario: A re-check that fails restores hand edges across the package

- **GIVEN** a checked package of two files
- **WHEN** one file is edited to introduce a type error
- **THEN** both files are republished with exactly their hand edges and provider `hand`, and no checked edge remains
