# Delta: code-reference-resolution

## ADDED Requirements

### Requirement: Go types implement in-repo interfaces their declared methods satisfy

For Go sources, a non-generic concrete named type SHALL carry a `code.relationship.implements` edge to a nonempty,
non-generic in-repo interface made only of explicitly declared methods, in its own package or an in-repo package
its package imports, when it directly declares each method with a signature of supported, identical types. Any
other case SHALL emit no edge.

#### Scenario: Implementer in another package

- **GIVEN** in-repo package `graph` declares `type Graphable interface { EntityID() string; Triples() []message.Triple }`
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

### Requirement: Go package-qualified type references resolve in-repo when certain

For Go sources, a type written `q.N` SHALL resolve to the entity ID of `N`'s definition when `q` binds, by explicit
alias or an unaliased in-repo package's declared name, to an admitted directory whose package has one
unconstrained declaration of `N` in a published file. Otherwise the existing lookup SHALL run unchanged.

#### Scenario: Field typed by an in-repo package

- **GIVEN** in-repo package `natsclient` declares `type Client struct{}` once, in `natsclient/client.go`
- **AND** another package declares `type Gateway struct { c *natsclient.Client }`
- **THEN** `Gateway`'s `references` includes `Client`'s entity ID built against `natsclient/client.go`

#### Scenario: Competing declarations keep base's answer

- **GIVEN** in-repo package `p` declares `T` in both `t_linux.go` and `t_windows.go`
- **WHEN** another package references `p.T`
- **THEN** the reference is the string base produces for it, not either file's entity ID

#### Scenario: External qualified type keeps its marker

- **WHEN** a field is typed `time.Duration`
- **THEN** its reference stays `external:time.Duration`
