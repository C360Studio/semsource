# Delta: code-call-graph

## ADDED Requirements

### Requirement: Go method calls resolve through declared receiver types

For Go sources, a call `x.M(...)` or `x.f1.f2.M(...)` SHALL resolve to the entity ID of method `M` (scoped by its
receiver type, built against the file declaring `M`) when `x` is the enclosing method's receiver or an explicitly
typed parameter, each `f` is a field explicitly declared on the current type, and `M` is declared directly on the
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

#### Scenario: Local-variable receiver gives no edge

- **WHEN** a body declares `kv := &KVStore{}` and calls `kv.Get()`
- **THEN** no `code.relationship.calls` edge is emitted for that call

### Requirement: Unresolved Go selector calls never produce a wrong edge

A Go method selector whose receiver is an interface, external, generic, ambiguous or otherwise unsupported SHALL
emit no method edge, and SHALL never be resolved by its method name against package functions. Package-qualified
function calls keep resolving. Resolved calls SHALL be deduplicated by target, not by spelling.

#### Scenario: Interface receiver is inert

- **WHEN** a field `requester classifiedRequester` has an interface type and a body calls
  `r.requester.RequestClassified()`
- **THEN** no `code.relationship.calls` edge is emitted for that call

#### Scenario: Same-named package function is not a target

- **GIVEN** the caller's package declares `func Close()`
- **WHEN** a body calls `a.conn.Close()` where `conn`'s type is external, and `f().Close()`
- **THEN** the caller's `calls` does not include the package function `Close`

#### Scenario: Competing declarations give no edge

- **WHEN** two build-variant files each declare the method, or each declare the struct whose field a chain
  follows or the receiver type itself, or the method is declared only in a build-constrained file (a
  `//go:build` line, a GOOS/GOARCH file name judged before its first dot, or an `import "C"`)
- **THEN** no `code.relationship.calls` edge is emitted for that call

#### Scenario: A shadowed or foreign type name is not the package type

- **WHEN** the receiver's type name is declared inside the function, or the caller is an external test package
  in the same directory declaring its own type of that name
- **THEN** the call does not resolve to the package-level type's method

#### Scenario: Qualifiers bind as the compiler binds them

- **WHEN** a file blank-imports `example.org/probe/actual` and imports `example.org/probe/v2`, whose package is
  named `actual`, and calls a method through `actual.T`
- **THEN** the call resolves to `v2`'s `T`, never to the blank import; an explicit alias binds its own package;
  a method edge needs an unambiguous package name, one every candidate file of the directory declares

#### Scenario: Package-qualified function calls keep their base edges

- **WHEN** an imported package's directory declares more than one package name (generator files, a
  `package documentation` file, build variants), whatever build constraints they carry
- **THEN** a package-qualified function call that the declared-name rule leaves unbound binds as before this
  change: by an unaliased import whose final path segment is the qualifier, never a blank or dot import, only to an
  admitted in-repo directory that declares the qualifier among its package names; when several such imports
  remain, base's pick (the last import of that name) is kept only if it is one of them, otherwise the call stays
  inert; a directory declaring one package name binds by that name alone
- **AND** a bound call names a function of the package the binding confirms, never one declared by another package
  in the same directory, such as an ignored generator's

#### Scenario: Packages the source walk skips supply no target

- **WHEN** the method's package lies in an excluded or hidden directory, under a nested git root, behind a linked
  directory, or in a nested module, or its file's symbols are not published (a per-file cap, the asset guard,
  or the collision fold), or a standalone watch skips its directory or drops its file events
- **THEN** no `code.relationship.calls` edge is emitted for that call

#### Scenario: Shadowed receivers spelled alike reach distinct methods

- **WHEN** a method with receiver `c *A` calls `c.Run()`, and a nested function literal with parameter `c *B` calls
  `c.Run()`, both `A` and `B` declaring `Run`
- **THEN** the caller's `calls` includes both `A`'s and `B`'s `Run`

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
  calls on the enclosing receiver or a typed parameter, through declared fields, to a method
  declared on that type; local-variable receivers, promoted methods, calls through interfaces,
  type parameters and external types, and callees bound to function-typed parameters or locals,
  are dropped; **Python** — the existing seeded coverage; **Java** — class-qualified static,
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
  promoted methods
