# Delta: code-call-graph

## MODIFIED Requirements

### Requirement: Caller-edge coverage is a per-language contract

The AST layer SHALL document and honor, per supported language, which call forms produce
`code.relationship.calls` edges and which are deliberately dropped, so an empty `code_impact`
closure reads as "no resolvable dependents under the stated coverage", not an unstated parser
gap. **C++** SHALL emit no call edges (deferred whole to a build-integration decision); that
absence is part of this contract.

#### Scenario: Per-language call forms

- **WHEN** the contract is read for a language
- **THEN** it states: **Go** — package-function calls (same package or in-repo import) and method calls on the
  enclosing receiver, a typed parameter, a short-declared local initialised by a same-package or in-repo imported
  function's unique concrete result, or (in same-package tests) a local initialised by a typed parameter's declared
  field, through declared fields, to a method declared on that type; other local-variable receivers, promoted
  methods, calls through interfaces, type parameters and external types, and callees bound to function-typed
  parameters or locals, are dropped; **Python** — the existing seeded coverage; **Java** — class-qualified static,
  own-class/`this.`, and declared-receiver instance calls through the supers walk; **TypeScript and Svelte** —
  direct calls bound through in-file definitions or in-tree imports, plus own-class/`this.` calls; **C** —
  name-bound direct calls to in-tree functions

#### Scenario: Coverage is disclosed where consumers read

- **WHEN** an operator or consumer consults the code-call-graph documentation for a supported
  language
- **THEN** the resolvable call forms and the deliberately-dropped forms for that language are
  stated, including C++'s total absence

#### Scenario: Go method coverage is disclosed on the impact tool

- **WHEN** an agent reads the `code_impact` tool description
- **THEN** it states that Go omits interface and promoted method calls and most local-receiver
  calls, and names the local forms that resolve

### Requirement: Go method calls resolve through declared receiver types

For Go sources, a call `x.M(...)` or `x.f1.f2.M(...)` SHALL resolve to the entity ID of method `M` (scoped by its
receiver type, built against the file declaring `M`) when `x` is the enclosing method's receiver, an explicitly
typed parameter, or a local the rules below type, each `f` is a field explicitly declared on the current type, and
`M` is declared directly on the final type, in the same package or an in-repo imported package. A selector that
requires promotion SHALL give no edge.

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

#### Scenario: Call through a typed parameter's field

- **GIVEN** `func NewComponentManager(deps *Dependencies)`, `Dependencies` declaring `Manager *config.Manager`, and
  `config` an in-repo package declaring `func (m *Manager) Started() bool`
- **WHEN** the body calls `deps.Manager.Started()`
- **THEN** the call resolves to `Manager`'s `Started`

#### Scenario: A dependency edit moves the caller's edge

- **GIVEN** an unchanged caller `func Call(d dep.Deps) { d.Client.Run() }` and `Deps.Client` edited from `*A` to `*B`
- **WHEN** the periodic sweep runs, including after watch events published the caller under another target, after
  an earlier publication of it was refused in whole or in part, or after a body-store fault deferred its reconcile
- **THEN** the caller is republished and reconciled, and its edge names `B`'s `Run` and no longer `A`'s

#### Scenario: Promoted method gives no edge

- **WHEN** `type Store struct{ *Base }`, `Base` declares `Close`, `Store` does not, and a method of `Store` calls
  `s.Close()`
- **THEN** no `code.relationship.calls` edge is emitted for that call

#### Scenario: Local-variable receiver gives no edge

- **WHEN** a body declares `kv := &KVStore{}` and calls `kv.Get()`
- **THEN** no `code.relationship.calls` edge is emitted for that call

## ADDED Requirements

### Requirement: Go locals are typed by a unique package function result

In production files and same-package internal tests, a short-declared local initialised by a call to a same-package
function, or an imported in-repo package's function bound through the caller's imports, SHALL type a method call's
receiver only when the name binds uniquely to an unconstrained, non-generic package function, the assignment arity
and result position match, and the written result identifies a supported concrete receiver. At any ambiguous or
unsupported step no edge SHALL be emitted.

#### Scenario: Constructor result in a test, directly and in a closure

- **GIVEN** `natsclient` declaring `func NewClient(urls string) (*Client, error)` and `func (c *Client)
  SubscribeForRequests()` in production files
- **WHEN** a test in `package natsclient` calls `c, err := NewClient(url)`, then `c.SubscribeForRequests()`
  directly and inside a `t.Run` closure
- **THEN** the test's `calls` includes the `Client`-scoped `SubscribeForRequests` entity ID, and `code_impact` on
  `SubscribeForRequests` names it with `test: true`

#### Scenario: Constructor result in production

- **WHEN** a production function of `natsclient` calls `c, err := NewClient(url)` then `c.Close()`
- **THEN** its `calls` includes `Client`'s `Close`, and its other targets are unchanged

#### Scenario: Constructor result from an imported package

- **GIVEN** an in-repo package `natsclient` declaring `func NewClient(urls string) (*Client, error)` and
  `func (c *Client) Close()`
- **WHEN** a production function in another package calls `c, err := natsclient.NewClient(url)` then `c.Close()`
- **THEN** its `calls` includes `Client`'s `Close`, and its other targets are unchanged

#### Scenario: Ambiguous or unsupported initialisers give no edge

- **WHEN** the local is initialised by a function declared in two files, by one declared in a constrained file
  alongside an unconstrained one (in either file order), by a generic function, by one whose result at that
  position is an interface, a slice or a type parameter, with mismatched arity, by a function of an external module, a
  blank- or dot-imported, excluded or nested-module package, or a qualifier bound to two packages, by a method
  call, a literal, `new`, a type assertion or `range`, or when the callee name is shadowed by a local
- **THEN** no `code.relationship.calls` edge is emitted for the method call

### Requirement: Test declarations type only same-package internal test callers

Only the local-typing lookup in a same-package internal test SHALL consult that directory's same-package test
helpers and struct fields, including a local initialised by a directly declared field of an explicitly typed
parameter. The final method SHALL resolve against the production method table. Changes to test declarations SHALL
leave every production caller's targets identical. File-name build constraints SHALL be judged with a trailing
`_test` removed.

#### Scenario: A test helper's result types a test caller

- **GIVEN** `func connectedRequestClient(t *testing.T) *Client` in `request_handler_root_test.go` (`package
  natsclient`)
- **WHEN** a sibling internal test calls `c := connectedRequestClient(t)` then `c.SubscribeForRequests()`
- **THEN** that call resolves to `Client`'s `SubscribeForRequests`

#### Scenario: A test struct's field types a test caller

- **GIVEN** `type tableClient struct{ c *Client }` in an internal test file
- **WHEN** `func runTableOp(t *testing.T, tc *tableClient)` in an internal test calls `c := tc.c` then
  `c.SubscribeForRequests()`
- **THEN** that call resolves to `Client`'s `SubscribeForRequests`

#### Scenario: Test declarations never change production targets

- **GIVEN** a production function `NewStore` and a production caller `s, _ := NewStore(); s.Get()`
- **WHEN** an internal test file also declares a competing `NewStore`, or `helper_linux_test.go` declares one, in
  either parse order
- **THEN** the production caller's targets equal the literal set expected without the test file, an internal test
  caller of `NewStore` gets no edge, and an external `package p_test` caller gets none from test declarations
