## MODIFIED Requirements

### Requirement: Unresolved Go selector calls never produce a wrong edge

A Go method selector whose receiver is an interface, external (served by no indexed repository), generic,
ambiguous or otherwise unsupported SHALL emit no method edge, and SHALL never be resolved by its method name
against package functions. Package-qualified function calls keep resolving, but never through an import that does
not bind the qualifier, or to another path or definition: a blank or dot import binds none. Resolved calls SHALL be
deduplicated by target, not by spelling.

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

#### Scenario: Function-kind calls resolve as before this change, unless another repository serves them

- **WHEN** a call site is function-kind: a bare callee, or a selector on an identifier with no same-file
  declaration (a package-qualified call)
- **THEN** it resolves exactly as before this change, whatever the imported directory's files declare, except
  that a package-qualified call whose import another indexed repository serves resolves against that repository's
  admitted declarations, and that a call through an import that does not bind its qualifier gets no target
- **AND** a selector on any other receiver is a method call: when unresolved it emits no edge and never falls back
  to a same-named package function, and calls are deduplicated by resolved target, not by spelling

#### Scenario: A function-kind qualifier binds by the declared package name

- **GIVEN** the caller module `example.org/app` imports `example.org/driver/v2`, which declares `package sdk`, and
  `example.org/app/sdk`, whose `decoy.go` declares `package localname` with `Run` and `New`
- **WHEN** the caller calls `sdk.Run()` and `sdk.New()`, with no replace, under a replace covering the driver, or
  under a `go.work`, before another repository indexes the driver, while it is registered and after it stops, on a
  full pass and a watch parse
- **THEN** neither call targets an ID or marker of `example.org/app/sdk`
- **AND** a qualifier spelled like a blank or dot import's last path segment, or like an import other than the one
  an alias or a known declared package name binds it to, gets no target from that import

#### Scenario: An ordinary import beside a dot or blank import of the same path keeps its edge

- **GIVEN** `q/q.go` declares `package q` and `F`, and a caller imports `example.org/probe/q` both plainly and
  with a dot (or blank) import listed after it
- **WHEN** the caller calls `q.F()`
- **THEN** the call resolves to `q/q.go`'s `F`
- **AND** when a build-ignored file of `q` also declares `F`, or no separate import is known to bind `q` to that
  path, the call gets no target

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
