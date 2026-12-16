## MODIFIED Requirements

### Requirement: Unresolved Go selector calls never produce a wrong edge

A Go method selector whose receiver is an interface (except #767), external (served by no indexed repository),
generic, ambiguous or otherwise unsupported SHALL emit no method edge, and SHALL never be resolved by its method name
against package functions. Package-qualified function calls keep resolving, but never through an import that does not
bind the qualifier, or to another path or definition: a blank or dot import binds none. Resolved calls SHALL be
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

#### Scenario: A hand-resolved call on an interface of the pinned version keeps a wrong edge (#767)

- **GIVEN** the caller pins a version declaring `type View interface{ Run() }`, and the indexed checkout of that library
  declares `type View struct{}` with a method `Run`
- **WHEN** a file that was not type-checked calls `v.Run()` on a parameter `v view.View`
- **THEN** the call has a `calls` edge to the indexed `View.Run`, although it selected no implementation

### Requirement: Go calls into another indexed repository resolve to that repository's admitted entity

When a Go import path equals, or has as a slash-delimited prefix, the root module path of exactly one other Go path
indexed under the same authority, and the caller's own module has no package there, a package-qualified call and a
method call the resolver confirms SHALL emit the caller's own `calls` edge to the ID that path's last successful
index admitted. Neither the caller's pinned version nor the peer's disk SHALL be read to choose that ID.

#### Scenario: A method on another repository's type through a field

- **GIVEN** semengine and semsource are indexed on one instance, and semsource's
  `processor/code-context/component.go` declares `client *natsclient.Client` on `Component`
- **WHEN** `(*Component).subscribeVerb` calls `c.client.SubscribeForRequests(…)`
- **THEN** its `calls` include semengine's `(*Client).SubscribeForRequests` entity ID, equal to the ID semengine's
  source admitted

#### Scenario: A package function declared once in another repository

- **WHEN** a consumer file calls `natsclient.NewClient(url)` and semengine admitted exactly one eligible `NewClient`
  in `natsclient`
- **THEN** the call edge targets that admitted ID, not an `external:` marker
- **AND** when `natsclient` declares `NewClient` in two files, or in a constrained file, the call stays `external:`

#### Scenario: A peer constructor's result is the peer's type

- **GIVEN** the consumer's package also declares `type Client` with a method `SubscribeForRequests`
- **WHEN** a consumer function calls `c := natsclient.NewClient(url)` then `c.SubscribeForRequests()`, where
  semengine's `NewClient` returns unqualified `*Client`
- **THEN** its `calls` include semengine's `(*Client).SubscribeForRequests` and not the consumer's own method

#### Scenario: A directory inferred from the caller's module prefix is not local

- **GIVEN** the caller's root module is `example.org/sdk` with no `v2/` directory, and a separately indexed root
  module `example.org/sdk/v2` publishes `NewClient` and `(*Client).Close` in package `sdkv2`
- **WHEN** the caller calls `sdkv2.NewClient()`, and `c := sdkv2.NewClient()` then `c.Close()`
- **THEN** the function edge targets the ID `example.org/sdk/v2` published, and the method edge its `Close`
- **AND** when the caller has a local `v2/` package whose symbol is missing or ineligible, the local result stands

#### Scenario: A symbol the other index did not admit

- **WHEN** a consumer calls `natsclient.Gone()` or a method `Gone` that semengine's last index did not admit
  (undeclared, in an unpublished directory or file, folded, declared in competing files, or not accepted by
  semengine's publisher)
- **THEN** that call emits no edge to an admitted entity

#### Scenario: An unserved or ambiguous module stays external

- **WHEN** the import path belongs to no indexed Go path's root module, to a nested module inside one, to a
  module path two registrations claim, to a path whose prefix match is not slash-delimited, or only to a path
  under another authority
- **THEN** the call resolves as before this change: a function call stays an `external:` marker and a method call
  emits no edge

#### Scenario: Links follow the other repository's index, not its disk

- **GIVEN** a frozen semengine source has completed its single pass
- **WHEN** its checkout then gains a function `Later` and is later deleted, and the consumer runs a full pass
- **THEN** a call to `natsclient.Later` stays `external:`, and the `SubscribeForRequests` call keeps its edge

#### Scenario: A repository added while running is linked once it has indexed

- **GIVEN** semsource is indexed and semengine is added while the instance runs
- **WHEN** semsource completes a full pass before semengine's first index and fold, and then another after it
- **THEN** the first pass emits no `SubscribeForRequests` edge and the second does, without a restart

#### Scenario: A removed target loses its caller at reconciliation

- **GIVEN** semsource's call is linked to `SubscribeForRequests`
- **WHEN** semengine renames the method and completes a pass, and semsource's caller file is unchanged
- **THEN** after the rename and the caller's reconciling pass, the retained old target loses the caller and the
  renamed target has no such caller

#### Scenario: A moved definition takes its unchanged caller

- **GIVEN** semsource's call is linked to `SubscribeForRequests`
- **WHEN** semengine moves the same receiver and method name to a different defining file and completes a pass,
  and semsource's caller file is unchanged
- **THEN** after semsource's reconciling pass the caller's edge targets the newly admitted ID and not the old one

#### Scenario: Sibling paths of one source link to each other

- **WHEN** one AST source indexes both the consumer and semengine roots as separate watch paths
- **THEN** the consumer's call links to semengine's admitted ID as it would across two sources

#### Scenario: A caller that renames its own module keeps its own package

- **GIVEN** the calling checkout declares module `example.org/one` with a package `api` declaring `Run`, a separately
  indexed checkout declares `example.org/two` with its own `api.Run`, and the caller's pass has parsed it
- **WHEN** the caller's `go.mod` is changed to `module example.org/two`, keeping its size and modification time, and
  its file imports `example.org/two/api` and calls `api.Run()`, on a full pass and on a watch parse
- **THEN** the call emits no edge to the other checkout's `Run`
- **AND** a caller whose own module has no package at the import still links to the other checkout's admitted ID

#### Scenario: A root that declares the module claims it without serving a package

- **GIVEN** semengine is indexed, and a second indexed root's `go.mod` declares the same module path while the
  root holds only test files, or only the `go.mod`
- **WHEN** the consumer runs a full pass
- **THEN** its `SubscribeForRequests` call emits no edge, as for any module path two registrations claim
- **AND** after the second root's source stops, the consumer's next full pass links to semengine's admitted ID

#### Scenario: A file published as a file entity only supplies nothing, and its neighbours still link

- **GIVEN** semengine holds a generated Go file that the asset guard publishes as a file entity only, in
  `natsclient` or in another directory
- **WHEN** the consumer calls a symbol declared only in that file, and `SubscribeForRequests`
- **THEN** the first call emits no edge to an admitted entity, and the `SubscribeForRequests` call links to
  semengine's admitted ID on the seed and after later sweeps

#### Scenario: A caller in a Go workspace links no other checkout

- **GIVEN** a caller file with a `go.work` in its directory or any directory above it
- **WHEN** it calls a function, a constructor's result or a method of a package another indexed repository serves,
  on a full pass or a watch parse
- **THEN** no edge goes to that repository, and none to a caller-repository ID inferred from the import path alone

#### Scenario: A replacement covering the import withholds the link

- **GIVEN** the caller's own `go.mod` has a `replace` of the imported module path or a slash-delimited parent of it,
  whatever its target or version
- **WHEN** the caller calls a function, a constructor's result or a method of that import, on a full pass or a
  watch parse
- **THEN** no edge goes to another repository, and none to a caller-repository ID inferred from the import path alone
- **AND** an import no `replace` covers still links to the one repository that serves it

#### Scenario: A package the indexer cannot inspect withholds the link until it can

- **GIVEN** two checkouts of one module, and the caller's package file is a link to an in-root file whose directory
  cannot be searched, or a file that cannot be read
- **WHEN** the caller calls into that package
- **THEN** no edge goes to the other checkout
- **AND** once the file can be read again, with no source edit, the call resolves to the caller's own declaration

### Requirement: Checked Go uses of another indexed repository's declarations link to its admitted entity

A checked use of another indexed repository's package-level type, interface, constant, variable or generic function,
or a generic type's method, SHALL give the enclosing entity a `uses` edge, or `calls` where a function or method is
called, to the ID that repository's last successful index admitted, under cross-repository calls' import conditions.
That name (a method's, on its type, not a pinned interface) SHALL have one declaration there, in an unconstrained
non-test file, or SHALL get no edge.

#### Scenario: A type, a constant and a variable of another repository

- **GIVEN** semengine and semsource are indexed on one instance, and a checked semsource function takes a
  `message.Triple`, compares with `errs.ErrorInvalid` and returns `errs.ErrInvalidConfig`
- **THEN** it has a `code.relationship.uses` edge to each of the three IDs semengine's source admitted

#### Scenario: An interface named in a declaration

- **WHEN** a checked semsource function returns `component.Discoverable`
- **THEN** it has a `uses` edge to semengine's `Discoverable` entity

#### Scenario: A generic function

- **WHEN** a checked semsource function calls `metric.RegisterOrGet(...)`, with or without explicit type arguments, and
  another passes an instantiation of it as a value
- **THEN** the first has a `calls` edge to semengine's `RegisterOrGet`, and the second a `uses` edge

#### Scenario: A generic function called from a hand-resolved package

- **GIVEN** a hand-resolved package with `v := metric.RegisterOrGet(r, c)` followed by `v.Inc()`
- **THEN** the caller has a `calls` edge to `RegisterOrGet`, and the result types no local, so `v.Inc()` adds no edge

#### Scenario: A method of a generic type

- **GIVEN** semengine declares `type View[T any] struct` with a method `Run`, and semteams' checked
  `startActivityView` calls `view.Run(ctx)` on a `*graphview.View[activityRecord]`
- **THEN** it has a `calls` edge to the `...golang.method.pkg-graphview-view-go-View-Run` ID semengine's source admitted
- **AND** a checked function that takes `view.Run` as a value has a `uses` edge to it

#### Scenario: A generic type's method reached through another type

- **WHEN** a checked function calls such a method through a struct that embeds an instantiation of the type, in either
  repository, or through an alias of an instantiation
- **THEN** its `calls` edge targets the method declared on the generic type

#### Scenario: A generic type's method called from a hand-resolved package

- **WHEN** a hand-resolved package calls `view.Run(ctx)` on a `*graphview.View[activityRecord]`
- **THEN** the call gets no edge to a method, as a call on a generic type of its own repository gets none

#### Scenario: A name that does not resolve to one declaration

- **WHEN** the other repository declares the name in two files, only in a build-constrained file, or not at all in its
  last index
- **THEN** the use gets no edge to an admitted entity

#### Scenario: A workspace or a replacement withholds the link

- **WHEN** the using file lies under a `go.work`, or its module has a `replace` covering the import
- **THEN** its use of another repository's type or constant gets no edge

#### Scenario: The other repository is indexed second

- **GIVEN** a consumer whose pass ran before the other repository's first view was installed
- **WHEN** the consumer is next swept or, indexed once, re-linked
- **THEN** its uses of that repository's types and constants are linked with no source edit

#### Scenario: A removed constant loses its user

- **WHEN** the other repository removes a linked constant and completes a pass, and the consumer is then swept
- **THEN** the unchanged consumer no longer has an edge to it

#### Scenario: The pinned version declares the receiver as an interface

- **GIVEN** the caller pins a version declaring `type View interface{ Run() }` or `type View[T any] interface{ Run() }`,
  and the indexed checkout of that library declares `type View struct{}` with a method `Run`
- **WHEN** a checked function calls `v.Run()` on such a value, and another takes `v.Run` as a value
- **THEN** neither has an edge to the indexed `View.Run`, whether the dependency is vendored or not, and whether the
  library was indexed before the caller or after it
- **AND** when the pinned version declares `View` as a struct with that method, the call links as `calls` and the value
  as `uses`
