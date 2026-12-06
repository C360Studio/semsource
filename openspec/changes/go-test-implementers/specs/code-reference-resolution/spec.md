# Delta: code-reference-resolution

## MODIFIED Requirements

### Requirement: Go types implement in-repo interfaces their declared methods satisfy

For Go sources, a non-generic concrete named type SHALL carry a `code.relationship.implements` edge to a nonempty,
non-generic in-repo interface made only of explicitly declared methods, among its candidates, when it directly
declares each method with a signature of supported, identical types. A production type's candidates are its own
package and the in-repo packages its package imports; the internal-test Requirement extends a test type's. Any
other case SHALL emit no edge.

#### Scenario: Implementer in another package

- **GIVEN** in-repo package `graph` declares `type Graphable interface { EntityID() string; Triples()
  []message.Triple }`
- **AND** package `inference` imports `graph` in one file and declares, in another, `type ContainerEntity struct{}`
  with `func (e *ContainerEntity) EntityID() string` and `func (e *ContainerEntity) Triples() []message.Triple`
- **WHEN** the file declaring `ContainerEntity` is parsed
- **THEN** `ContainerEntity`'s `implements` includes `Graphable`'s entity ID
- **AND** `code_impact` on `Graphable` names `ContainerEntity` under `implemented_by`

#### Scenario: An embedded interface skips the interface

- **GIVEN** package `b` declares `type Sealed interface { seal() }` and package `a` declares
  `type I interface { b.Sealed }` and `type T struct{}` with `func (T) seal()`
- **THEN** `T` carries no `implements` edge to `I`

#### Scenario: Unsupported or uncertain forms give no edge

- **WHEN** the match needs a promoted method, a type-set element, a generic type or interface, a type or method
  with competing or build-constrained declarations, an unexported method across packages, or a signature type
  other than an unambiguous named type, a predeclared type or a slice of one
- **THEN** no `implements` edge is emitted for that pair

#### Scenario: A type behind an unaliased external import gives no edge

- **GIVEN** `type Starter interface { Start(ctx context.Context) error }` with `context` imported unaliased
- **AND** a type declaring `func (c *Comp) Start(ctx context.Context) error`
- **THEN** its `implements` does not include `Starter`

#### Scenario: Go implementers are disclosed as partial

- **WHEN** an agent reads the `code_impact` tool description
- **THEN** it states that Go `implemented_by` is partial

## ADDED Requirements

### Requirement: Go internal test types implement production interfaces by the same rule

A type declared in a same-package internal test file SHALL get `implements` edges by the Go implementer rule, its
declaration and methods read from that directory's internal test files, each declared once, unconstrained, and
not in production files. Its candidates SHALL be production interfaces of the production rule's packages and of
in-module packages whose production files import its package. A production type's edges SHALL NOT depend on tests.

#### Scenario: A test double implements an imported interface

- **GIVEN** in-repo package `graph` declares `type Graphable interface { EntityID() string; Triples()
  []message.Triple }`, and a production file of package `graphingest` imports `graph`
- **AND** `component_fixture_test.go` (`package graphingest`, unconstrained) declares `type mergeTestGraphable
  struct{}` with `func (g *mergeTestGraphable) EntityID() string` and `func (g *mergeTestGraphable) Triples()
  []message.Triple`
- **WHEN** the test file is parsed
- **THEN** `mergeTestGraphable`'s `implements` includes `Graphable`'s entity ID
- **AND** `code_impact` on `Graphable` names `mergeTestGraphable` under `implemented_by` with `test: true`

#### Scenario: A test double implements an interface of a package importing its own

- **GIVEN** `graph` (production) imports `message` and declares `Graphable` as in the scenario above
- **AND** `storable_test.go` (`package message`, unconstrained) declares `type TestStoredEntity struct{}` with
  `func (t *TestStoredEntity) EntityID() string` and `func (t *TestStoredEntity) Triples() []Triple`
- **WHEN** the test file is parsed
- **THEN** `TestStoredEntity`'s `implements` includes `Graphable`'s entity ID
- **AND** a production type of `message` with the same methods gets no edge to `Graphable`

#### Scenario: Uncertain test types give no edge

- **WHEN** the test type is declared in an external `package p_test` file, a build-constrained test file (a
  `//go:build` line or a `_linux_test.go` name), twice (in one file or across files, or beside a constrained
  competitor in either order), or under a name production also declares,
  or a needed method is declared twice or only in a constrained test file, or its signature names a test-declared
  type, or the interface is declared in a test file, reachable only through a test file's imports, or in an
  importing package that is excluded, behind a link, or in a nested module
- **THEN** no `implements` edge is emitted for that pair

#### Scenario: Doubtful test signatures give no edge

- **WHEN** a test method writes `[]q.Triple` where two imports bind `q` (duplicate aliases, or an alias and an
  unaliased package named `q`, in either order), or returns `string` while a sibling internal test declares
  `type string int`
- **THEN** no `implements` edge is emitted for that pair, and the production path's edges are unchanged

#### Scenario: Importers are discovered once per pass

- **WHEN** a seed or sweep parses two qualifying test files, or a single test file is parsed cold, or a sweep runs
  after the importing package dropped its import
- **THEN** both files see the same importer map from one discovery, the cold parse finds the reverse-importer edge,
  and after the removal the edge is gone on that sweep

#### Scenario: Test files never change a production type's edges

- **GIVEN** a production type `Store` implementing production interface `Getter`, and production interface `Closer`
  with `Close()` that `Store` does not declare
- **WHEN** an internal test file declares `func (s *Store) Close()` and a second `type Store`
- **THEN** `Store`'s `implements` is exactly `Getter`'s entity ID, as without the test file
