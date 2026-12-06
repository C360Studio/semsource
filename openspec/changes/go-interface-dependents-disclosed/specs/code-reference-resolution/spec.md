# Delta: code-reference-resolution

## MODIFIED Requirements

### Requirement: Go types implement in-repo interfaces their declared methods satisfy

For Go sources, a non-generic concrete named type, including one in a `_test.go` file of its own package, SHALL
carry a `code.relationship.implements` edge to a nonempty, non-generic in-repo interface made only of explicitly
declared methods, in its own package or an in-repo package its package (test files included) imports, when it
directly declares each method with a signature of supported, identical types. Any other case SHALL emit no edge.

#### Scenario: Implementer in another package

- **GIVEN** in-repo package `graph` declares `type Graphable interface { EntityID() string; Triples() []message.Triple }`
- **AND** package `inference` imports `graph` in one file and declares, in another, `type ContainerEntity struct{}`
  with `func (e *ContainerEntity) EntityID() string` and `func (e *ContainerEntity) Triples() []message.Triple`
- **WHEN** the file declaring `ContainerEntity` is parsed
- **THEN** `ContainerEntity`'s `implements` includes `Graphable`'s entity ID
- **AND** `code_impact` on `Graphable` names `ContainerEntity` under `implemented_by`

#### Scenario: Test double in an importing package

- **GIVEN** in-repo package `graph` declares `Graphable` as above and package `objectstore` imports `graph` in a
  production file
- **AND** `objectstore/stored_message_test.go` (`package objectstore`) declares `type testGraphable struct{}` with
  `EntityID() string` and `Triples() []message.Triple`
- **WHEN** the test file is parsed
- **THEN** `testGraphable`'s `implements` includes `Graphable`'s entity ID
- **AND** `code_impact` on `Graphable` lists `testGraphable` under `implemented_by` with `"test": true`

#### Scenario: A test declaration never resolves a production lookup

- **GIVEN** package `p` declares `T` only in `p_test.go`
- **WHEN** a production file of another package references `p.T`
- **THEN** the reference is the string base produces for it

#### Scenario: An external test package gives no edge

- **WHEN** a type satisfying `Graphable` is declared in a file of `package objectstore_test`
- **THEN** it carries no `implements` edge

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
