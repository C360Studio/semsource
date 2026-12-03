# Delta: code-call-graph

## ADDED Requirements

### Requirement: Go method calls resolve through declared receiver types

For Go sources, a call `x.M(...)` or `x.f1.f2.M(...)` SHALL resolve to the entity ID of method `M` (scoped by its
receiver type, built against the file declaring `M`) when the receiver's type is known from a declaration in reach,
followed through struct field types in the same package or an in-repo imported package. When that type does not
declare `M`, the shallowest embedded struct type that does SHALL be used; two at one depth SHALL give no edge.

#### Scenario: Call on the method receiver

- **GIVEN** `func (kv *KVStore) Update() { kv.UpdateWithRetryRead() }` and `UpdateWithRetryRead` declared on
  `*KVStore` in a sibling file
- **WHEN** the file is parsed
- **THEN** `Update`'s `calls` includes the `KVStore`-scoped `UpdateWithRetryRead` entity ID built against the
  sibling file

#### Scenario: Call through a field typed in an in-repo package

- **GIVEN** a struct field `natsClient *natsclient.Client`, `natsclient` an in-repo package declaring
  `func (c *Client) RequestClassified()`
- **WHEN** a method of that struct calls `c.natsClient.RequestClassified()`
- **THEN** its `calls` includes the `Client`-scoped `RequestClassified` entity ID, and `code_impact` on
  `RequestClassified` names the caller

#### Scenario: Declarations that type a receiver

- **WHEN** the receiver is the enclosing method's receiver, a parameter, a `var x T`, or a short variable declared
  from `T{}`, `&T{}`, `new(T)` or `pkg.T{}`
- **THEN** a call on it resolves against `T`

#### Scenario: Value from an in-tree constructor

- **WHEN** a body declares `kv, err := natsclient.NewKVStore()`, whose first declared result is `*KVStore`, and calls
  `kv.Get()`
- **THEN** the call resolves to `KVStore`'s `Get`

#### Scenario: Promoted method

- **WHEN** `type Store struct{ *Base }`, `Base` declares `Close`, and a body calls `s.Close()` on a `*Store`
- **THEN** the call resolves to `Base`'s `Close`; when two embedded fields at one depth both declare `Close`, or an
  embedded type outside the tree sits at `Base`'s depth or shallower, no edge is emitted

### Requirement: Unresolved Go selector calls never produce a wrong edge

A Go selector call whose receiver type is not known under the requirement above — an interface, a type parameter,
an external type, a type not declared in the tree, an undeclared or untyped receiver, or a call result — SHALL emit
no call edge. A selector call SHALL never be resolved by its method name alone against package functions.

#### Scenario: Interface receiver is inert

- **WHEN** a field `requester classifiedRequester` has an interface type and a body calls
  `r.requester.RequestClassified()`
- **THEN** no `code.relationship.calls` edge is emitted for that call

#### Scenario: Same-named package function is not a target

- **GIVEN** the caller's package declares `func Close()`
- **WHEN** a body calls `a.conn.Close()` where `conn`'s type is external
- **THEN** the caller's `calls` does not include the package function `Close`

## MODIFIED Requirements

### Requirement: Caller-edge coverage is a per-language contract

The AST layer SHALL document and honor, per supported language, which call forms produce
`code.relationship.calls` edges and which are deliberately dropped, so an empty `code_impact`
closure reads as "no resolvable dependents under the stated coverage", not an unstated parser
gap. **C++** SHALL emit no call edges (deferred whole to a build-integration decision); that
absence is part of this contract.

#### Scenario: Per-language call forms

- **WHEN** the contract is read for a language
- **THEN** it states: **Go** — package-function calls (same package or in-repo import) and method
  calls whose receiver type is declared in reach, promoted methods included; calls through
  interfaces, type parameters and external types, and callees bound to function-typed parameters
  or locals, are dropped; **Python** — the existing seeded coverage; **Java** — class-qualified
  static, own-class/`this.`, and declared-receiver instance calls through the supers walk;
  **TypeScript and Svelte** — direct calls bound through in-file definitions or in-tree imports,
  plus own-class/`this.` calls; **C** — name-bound direct calls to in-tree functions

#### Scenario: Coverage is disclosed where consumers read

- **WHEN** an operator or consumer consults the code-call-graph documentation for a supported
  language
- **THEN** the resolvable call forms and the deliberately-dropped forms for that language are
  stated, including C++'s total absence

#### Scenario: Go interface limit is disclosed on the impact tool

- **WHEN** an agent reads the `code_impact` tool description
- **THEN** it states that Go calls through interfaces are not resolved
