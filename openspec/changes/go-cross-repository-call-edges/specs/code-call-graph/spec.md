# Delta: code-call-graph

## ADDED Requirements

### Requirement: Go calls into another indexed repository resolve to that repository's entity

When a Go import path lies in the root module of exactly one other repository indexed by a running AST source of
the same deployment, a package-qualified call and a method call the resolver confirms SHALL resolve against that
repository's checkout and emit a `calls` edge to the entity ID that repository mints, under its walk and publish
rules. The caller's pinned version SHALL NOT be consulted. No other call SHALL gain an edge.

#### Scenario: A method on another repository's type through a field

- **GIVEN** semengine and semsource are indexed on one instance, and semsource's
  `processor/code-context/component.go` declares `client *natsclient.Client` on `Component`
- **WHEN** `(*Component).subscribeVerb` calls `c.client.SubscribeForRequests(…)`
- **THEN** its `calls` include semengine's `(*Client).SubscribeForRequests` entity ID, byte-equal to the ID
  semengine's source publishes

#### Scenario: A package function in another repository

- **WHEN** a consumer file calls `natsclient.NewClient(url)` and semengine declares `NewClient` in `natsclient`
- **THEN** the call edge targets semengine's `NewClient` entity ID, not an `external:` marker

#### Scenario: A symbol the indexed checkout does not declare

- **WHEN** a consumer calls `natsclient.Gone()` or a method `Gone` that semengine's checkout does not declare, or
  declares only in a directory or file semengine's source does not publish
- **THEN** no `calls` edge is emitted for that call

#### Scenario: An unindexed or ambiguous module stays external

- **WHEN** the import path belongs to no indexed repository's root module, to a nested module inside one, or to a
  module path two indexed repositories both declare
- **THEN** the call resolves as before this change: a function call stays an `external:` marker and a method call
  emits no edge

#### Scenario: A repository added while running is linked at the next reindex

- **GIVEN** semsource is indexed and semengine is added while the instance runs
- **WHEN** semsource's source completes its next full reindex after semengine's source has started
- **THEN** the `SubscribeForRequests` call edge is published, without a restart

## MODIFIED Requirements

### Requirement: Unresolved Go selector calls never produce a wrong edge

A Go method selector whose receiver is an interface, external (served by no indexed repository), generic,
ambiguous or otherwise unsupported SHALL emit no method edge, and SHALL never be resolved by its method name
against package functions. Package-qualified function calls keep resolving. Resolved calls SHALL be deduplicated by
target, not by spelling.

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
  a method edge needs an unambiguous package name, one every candidate file of the directory declares, where a
  `package documentation` file never counts

#### Scenario: Function-kind calls resolve as before this change

- **WHEN** a call site is function-kind: a bare callee, or a selector on an identifier with no same-file
  declaration (a package-qualified call)
- **THEN** it resolves exactly as before this change, whatever the imported directory's files declare
- **AND** a selector on any other receiver is a method call: when unresolved it emits no edge and never falls back
  to a same-named package function, and calls are deduplicated by resolved target, not by spelling

#### Scenario: Packages the source walk skips supply no target

- **WHEN** the method's package lies in an excluded or hidden directory, under a nested git root, behind a linked
  directory, or in a nested module, or its file's symbols are not published (a per-file cap, the asset guard,
  or the collision fold), or a standalone watch skips its directory or drops its file events, in the caller's
  repository or in the other indexed repository that serves the import
- **THEN** no `code.relationship.calls` edge is emitted for that call

#### Scenario: Shadowed receivers spelled alike reach distinct methods

- **WHEN** a method with receiver `c *A` calls `c.Run()`, and a nested function literal with parameter `c *B` calls
  `c.Run()`, both `A` and `B` declaring `Run`
- **THEN** the caller's `calls` includes both `A`'s and `B`'s `Run`
