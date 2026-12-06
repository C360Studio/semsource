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
- **THEN** it states: **Go** — package-function calls (same package or in-repo import) and method
  calls on the enclosing receiver, a typed parameter, or a local its declaration types (an
  explicit type, a literal, `new`, a field, or the unique declared result of the initialising
  function or method; internal test files also see their package's test declarations), through
  declared fields, to a method declared on that type; locals from type assertions, `range`,
  channel receives or type switches, an external test package's own declarations, promoted
  methods, calls through interfaces, type parameters and external types, and callees bound to
  function-typed parameters or locals, are dropped; **Python** — the existing seeded coverage; **Java** — class-qualified static,
  own-class/`this.`, and declared-receiver instance calls through the supers walk; **TypeScript
  and Svelte** — direct calls bound through in-file definitions or in-tree imports, plus
  own-class/`this.` calls; **C** — name-bound direct calls to in-tree functions

#### Scenario: Coverage is disclosed where consumers read

- **WHEN** an operator or consumer consults the code-call-graph documentation for a supported
  language
- **THEN** the resolvable call forms and the deliberately-dropped forms for that language are
  stated, including C++'s total absence

#### Scenario: Go method coverage is disclosed on the impact tool

- **WHEN** an agent reads the `code_impact` tool description
- **THEN** it states that Go method coverage is partial, including calls through interfaces and
  promoted methods and on locals from type assertions or `range`

### Requirement: Go method calls resolve through declared receiver types

For Go sources, a call `x.M(...)` or `x.f1.f2.M(...)` SHALL resolve to the entity ID of method `M` (scoped by its
receiver type, built against the file declaring `M`) when `x` is the enclosing method's receiver, an explicitly
typed parameter, or a local typed by its declaration, each `f` is a field explicitly declared on the current type, and `M` is declared directly on the
final type, in the same package or an in-repo imported package. A selector that requires promotion SHALL give no
edge.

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

## ADDED Requirements

### Requirement: Go locals are typed only by their declaration

A Go local SHALL type a method call's receiver only when its declaration fixes its type: `var x T`, or an
initializer `T{}`, `&T{}`, `new(T)`, a field chain from a typed base, or a call whose callee is a package function
or a method on a typed base, declared in exactly one unconstrained file, non-generic, with a named type at the
local's result position. Any other local SHALL give no edge.

#### Scenario: Local from a function result

- **GIVEN** `natsclient` declaring `func NewClient(urls string) (*Client, error)` and `func (c *Client)
  SubscribeForRequests()` in production files
- **WHEN** a test in `package natsclient` calls `c, err := NewClient(url)`, then `c.SubscribeForRequests()`
  directly and inside a `t.Run` closure
- **THEN** the test's `calls` includes the `Client`-scoped `SubscribeForRequests` entity ID, and `code_impact` on
  `SubscribeForRequests` names it with `test: true`

#### Scenario: Local from a literal, a field or a method result

- **WHEN** a body declares `var a KVStore`, `b := &KVStore{}`, `c := KVStore{}`, `d := new(KVStore)`,
  `e := s.store` (`store` a declared `*KVStore` field of typed parameter `s`) and `f := s.Store()` (`Store`
  declared on `s`'s type returning `*KVStore`), and calls `Get()` on each
- **THEN** each call resolves to `KVStore`'s `Get`

#### Scenario: Ambiguous or untyped locals give no edge

- **WHEN** a body calls `Get()` on a local from a function declared in two build-variant files, declared only in a
  constrained file, generic, or returning an interface or `[]*KVStore`; from `y := v.(*KVStore)`; from
  `for _, z := range []KVStore{{}}`; from a `select` receive or a type-switch symbol; or where `new`, `KVStore` or
  the function is shadowed by a local declaration
- **THEN** no `code.relationship.calls` edge is emitted for those calls

### Requirement: Test declarations type only their own package's tests

A `_test.go` file whose package clause is its directory's package SHALL also see that directory's internal test
files when typing locals, parameters and fields and finding methods. Production files, other packages and external
test packages (`p_test`) SHALL NOT see them, and a name declared in both a production and a test file SHALL type
nothing.

#### Scenario: A test helper's result types a test caller

- **GIVEN** `func connectedRequestClient(t *testing.T) *Client` in `request_handler_root_test.go` (`package
  natsclient`)
- **WHEN** a sibling internal test calls `c := connectedRequestClient(t)` then `c.SubscribeForRequests()`
- **THEN** that call resolves to `Client`'s `SubscribeForRequests`

#### Scenario: A test struct's field types a test caller

- **GIVEN** `type tableClient struct{ c *Client }` in an internal test file
- **WHEN** `func runTableOp(tc *tableClient)` in an internal test calls `c := tc.c` then `c.SubscribeForRequests()`
- **THEN** that call resolves to `Client`'s `SubscribeForRequests`

#### Scenario: Production callers do not see test declarations

- **GIVEN** a production file calling `x := Make()` then `x.Run()`, with `Make` declared only in an internal test
  file
- **WHEN** the package is parsed
- **THEN** the production caller's `calls` are identical to a parse without that test file, and an external
  `package p_test` caller of `Make` gets no method edge from it
