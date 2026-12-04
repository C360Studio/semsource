# Delta: code-reference-resolution

## ADDED Requirements

### Requirement: Go types implement in-repo interfaces their declared methods satisfy

For Go sources, a named non-generic, non-interface type SHALL carry a `code.relationship.implements` edge to an
in-repo interface, byte-matching its entity ID, when the interface is in the type's package or an in-repo package
the type's package imports, and every method of its method set is declared directly on the type with an identical
normalized signature. Where declarations cannot establish that, no edge SHALL be emitted.

#### Scenario: Implementer in another package

- **GIVEN** in-repo package `graph` declares `type Graphable interface { EntityID() string; Triples() []message.Triple }`
- **AND** package `inference` imports `graph` in one file and declares, in another, `type ContainerEntity struct{}`
  with `func (e *ContainerEntity) EntityID() string` and `func (e *ContainerEntity) Triples() []message.Triple`
- **WHEN** the file declaring `ContainerEntity` is parsed
- **THEN** `ContainerEntity`'s `implements` includes `Graphable`'s entity ID
- **AND** `code_impact` on `Graphable` names `ContainerEntity` under `implemented_by`

#### Scenario: A signature the parser cannot prove gives no edge

- **GIVEN** `type Starter interface { Start(ctx context.Context) error }` with `context` imported unaliased
- **AND** a type declaring `func (c *Comp) Start(ctx context.Context) error`
- **WHEN** the type's file is parsed
- **THEN** its `implements` does not include `Starter`

#### Scenario: Unprovable forms give no edge

- **WHEN** the match needs a promoted method, an external or unreadable embedded interface, a type-set element, a
  generic type or interface, a type or method declared in several files or a build-constrained file, or an
  unexported method across packages
- **THEN** no `implements` edge is emitted for that pair

#### Scenario: A promoted method gives no edge

- **GIVEN** `type Base struct{}` with `func (Base) Run()`, `type Outer struct{ Base }` and `type Runner interface { Run() }`
- **THEN** `Base` implements `Runner` and `Outer` carries no `implements` edge to it

#### Scenario: Go implementers are disclosed as partial

- **WHEN** an agent reads the `code_impact` tool description
- **THEN** it states that Go `implemented_by` is partial

### Requirement: Go package-qualified type references resolve in-repo

For Go sources, a type written `q.N` (a struct field, `var` type, alias, embed, parameter or result) SHALL resolve
to the entity ID of `N`'s definition when `q` binds, by an explicit alias or by the declared name of an unaliased
in-repo package, to a directory the source walk admits whose package declares `N` in a published file. Every other
qualified type SHALL keep the `external:<import path>.N` marker.

#### Scenario: Field typed by an in-repo package

- **GIVEN** in-repo package `natsclient` declares `type Client struct{}` in `natsclient/client.go`
- **AND** another package declares `type Gateway struct { c *natsclient.Client }`
- **THEN** `Gateway`'s `references` includes `Client`'s entity ID built against `natsclient/client.go`

#### Scenario: External qualified type keeps its marker

- **WHEN** a field is typed `time.Duration`
- **THEN** its reference stays `external:time.Duration`
