# code-call-graph Specification

## Purpose
How the AST layer extracts call sites from a function/method body and resolves
each callee to the deterministic entity ID of its definition, so
`code.relationship.calls` edges connect in the graph. Consumed by `code_context`
(caller/callee relations) and `code_impact` (call closure). Resolution is per-file
and filesystem-driven, reusing the import→module→file machinery of
`code-reference-resolution`, and FAILS INERT — a call edge is emitted only for a
confirmed target (a local module-level function, an imported top-level function
verified in its defining module, or a method defined on the current class); a
builtin, a class instantiation, an inherited/mixin method, or an attribute call on
a local variable emits nothing, never a wrong or phantom edge. Covers Go, Python,
Java, TypeScript/JavaScript, Svelte, and C, each under the per-language coverage
contract below; C++ deliberately emits none.
## Requirements
### Requirement: Function bodies emit resolved call edges
The AST layer SHALL walk each function/method body for call sites and set the
owning entity's `code.relationship.calls` to the callee entity IDs it can resolve.
A resolved callee ID MUST be built through the same `NewCodeEntity` /
`NewScopedCodeEntity` path the callee's definition uses (function/method kind,
`SystemSlug(project)` system segment), so the edge target byte-matches the
definition and is not dangling. Duplicate callees within one function are emitted
once.

#### Scenario: Same-file function call
- **GIVEN** a Python module defines `def helper(): ...` and `def run(): helper()`
- **WHEN** the module is parsed
- **THEN** `run`'s `calls` includes `helper`'s own entity ID (byte-identical to the
  `helper` definition), and the edge resolves (relations show `run` under `helper`'s `caller`)

#### Scenario: Intra-class method call
- **GIVEN** a class defines `def a(self): self.b()` and `def b(self): ...`
- **WHEN** the class is parsed
- **THEN** `a`'s `calls` includes `b`'s scoped method entity ID (same `[Class]` scope
  the `b` definition uses)

### Requirement: Imported callees resolve to their defining module
The AST layer SHALL resolve a call whose target is bound by an in-tree import to
the callee's definition in the imported module's file, using the referrer file's
import bindings and the module→file resolver. A `module.func()` call whose module
(or its head) is an import binding SHALL resolve the same way.

#### Scenario: Cross-module imported function call
- **GIVEN** `pkg/util.py` defines `def helper(): ...`
- **AND** `pkg/app.py` contains `from pkg.util import helper` and calls `helper()`
- **WHEN** `pkg/app.py` is parsed
- **THEN** the call target equals `helper`'s entity ID (built against `pkg/util.py`)

#### Scenario: Module-qualified imported call
- **GIVEN** `pkg/app.py` contains `import pkg.util` and calls `pkg.util.helper()`
- **THEN** the call target equals `helper`'s entity ID in `pkg/util.py`

### Requirement: Unresolvable and out-of-scope calls never produce a wrong edge
A call the AST layer cannot resolve to an in-tree definition SHALL NOT be mapped to
an incorrect entity. An imported out-of-tree callee SHALL be left as an `external:`
marker; a builtin call, a bare undefined name, a class instantiation, or an
attribute call on a non-`self`/`cls` receiver SHALL emit no call edge (inert),
never a fabricated in-tree target.

#### Scenario: Stdlib / third-party call stays external
- **WHEN** a call targets a function imported from a module that does not resolve
  within the source root (e.g. `import os; os.getcwd()`)
- **THEN** the call is left as an `external:` marker and no edge to an in-tree entity is emitted

#### Scenario: Builtins and unresolvable receivers are inert
- **WHEN** a body calls a builtin (`len(x)`), a bare name that is neither a local
  function nor an import, or a method on a local variable (`obj.method()`)
- **THEN** no `code.relationship.calls` edge is emitted for that call (never a wrong target)

### Requirement: Go same-package calls resolve across files

For Go sources, unqualified calls to symbols defined in sibling files of the same package SHALL
emit resolved call edges whose target byte-matches the callee's entity ID (the resolution already
required for type references extends to calls).

#### Scenario: Cross-file same-package call

- **WHEN** `entityid/scoped.go` calls `SystemSlug` defined in `entityid/entityid.go`
- **THEN** a `code.relationship.calls` edge exists from the caller to
  the `SystemSlug` entity ID (byte-matching the definition)

### Requirement: Go in-repo cross-package calls resolve to the defining entity

For Go sources, package-qualified calls SHALL resolve to the defining entity's ID whenever the import path maps to
a module indexed from the same source root, and no call SHALL ever resolve to a guessed or wrong entity. Genuinely
external imports SHALL remain `external:` markers, and so SHALL an import the caller's `go.mod` replaces or any
import under a `go.work`, unless its package is directly in the caller's own module, whatever repositories are
registered.

#### Scenario: In-repo qualified call

- **WHEN** `handler/git/entities.go` calls `entityid.SanitizeInstance` and both packages are
  indexed from the same source root
- **THEN** the call edge resolves to the `SanitizeInstance` entity ID

#### Scenario: External stays external

- **WHEN** a Go file calls `strings.Contains`
- **THEN** the callee remains an `external:` marker (no fabricated in-graph edge)

#### Scenario: A replaced import gets no ID its path alone suggests, with no other repository registered

- **GIVEN** the caller module `example.org/one` imports `example.org/one/api`, `api/go.mod` declares another module
  and `api/decoy.go` declares `Run` and `New`, and the caller's `go.mod` replaces `example.org/one/api` with
  `../peer` or with an in-repository `./fork`
- **WHEN** the caller calls `api.Run()` and `api.New()` with no other Go path registered, before one indexes, while
  it is registered and after it stops, on a full pass and a watch parse
- **THEN** neither call targets an `api/decoy.go` ID
- **AND** a call into a package directly in `example.org/one` still resolves to its own ID

#### Scenario: A nested module the caller replaces with its own directory stays unresolved

- **GIVEN** the caller module `example.org/one` has `replace example.org/one/api => ./api`, and `api/go.mod`
  declares `example.org/one/api` with `api/api.go` declaring `Run`
- **WHEN** the caller calls `api.Run()` with no other Go path registered, or with one registered
- **THEN** the call is the marker `external:example.org/one/api.Run`, and no edge goes to `api/api.go`'s `Run`

### Requirement: Impact reflects the resolved Go call graph

With the above resolution in place, the reverse-dependency closure for a Go symbol SHALL include
its cross-file and in-repo cross-package callers, so blast-radius answers match developer intuition
instead of same-file-only edges.

#### Scenario: SanitizeInstance blast radius

- **WHEN** code_impact is asked about `SanitizeInstance` with handler/git indexed
- **THEN** the closure includes the handler/git callers (non-zero cross-package impact)

### Requirement: Java call sites resolve through declared receiver types

For Java sources, the AST layer SHALL determine a call receiver's type from
**declarations alone** — class fields, formal parameters, local variable
declarations, enhanced-`for` variables, `catch` parameters, and try-with-resources
resources — and resolve `receiver.method()` to the entity ID of `method` as
declared on that type. The receiver's type SHALL be resolved to its defining file
by the same import/same-package machinery type references already use, and the
target file SHALL be confirmed to declare the method before an edge is emitted.
Generic type arguments and array dimensions are stripped before resolution, so
`List<Foo> x` types `x` as `List` and `Foo[] a` types `a` as `Foo`.

#### Scenario: Call through a field of an in-tree type

- **GIVEN** `Service.java` declares `private Repo repo;` and calls `repo.load()`
- **AND** `Repo.java` declares `public Data load()`
- **WHEN** `Service.java` is parsed
- **THEN** the calling method's `calls` includes `load`'s scoped method entity ID
  built against `Repo.java`, byte-identical to the `load` definition's own ID

#### Scenario: Call through a parameter and through a local variable

- **GIVEN** a method `void run(Repo repo) { Helper h = new Helper(); repo.load(); h.go(); }`
- **AND** `Repo` declares `load()` and `Helper` declares `go()`
- **THEN** `run`'s `calls` includes both `Repo.load` and `Helper.go` entity IDs

#### Scenario: Generic and array receiver types resolve to the element type

- **GIVEN** a field `private Repo[] repos;` and a local `Repo r = repos[0];`
  followed by a call `r.load()`
- **THEN** the call resolves to `Repo.load`'s entity ID

### Requirement: Java intra-class and static calls resolve to the declaring type

For Java sources, an unqualified call (`foo()`) and a `this.foo()` call SHALL
resolve against the enclosing class's own declared methods. A call qualified by a
type name that resolves in-tree (`Type.foo()`) SHALL resolve against that type's
declared methods. In both cases the callee's scoped entity ID MUST be built
through the same `NewScopedCodeEntity` path the definition uses, so the edge
target byte-matches the definition. Duplicate callees within one body are emitted
once.

#### Scenario: Unqualified call to a sibling method

- **GIVEN** a class declares `void a() { b(); }` and `void b() {}`
- **THEN** `a`'s `calls` includes `b`'s scoped entity ID with the same `[Class]`
  scope the `b` definition uses

#### Scenario: Static call to an in-tree type

- **GIVEN** `Util.java` declares `public static String slug(String s)`
- **AND** another file imports `Util` and calls `Util.slug(x)`
- **THEN** the call resolves to `slug`'s entity ID built against `Util.java`

#### Scenario: The same callee invoked twice yields one edge

- **WHEN** a method body calls `helper()` on three separate lines
- **THEN** `calls` contains that callee entity ID exactly once

### Requirement: Java calls to inherited methods resolve to the declaring ancestor

For Java sources, when a receiver's resolved type does not itself declare the invoked method, the AST layer SHALL follow
its `extends` and `implements` chain, an interface's parents included, to the **nearest ancestor that declares it**. The
walk SHALL be depth-capped and cycle-safe; an ancestor not resolving to one in-tree file SHALL contribute nothing. A
record's or enum's member Java supplies undeclared SHALL give no edge and hide an interface method of its signature.

#### Scenario: Method inherited from a superclass

- **GIVEN** `Base.java` declares `void start()` and `Impl extends Base` does not
- **AND** a caller holds `Impl x` and calls `x.start()`
- **THEN** the call resolves to `start`'s entity ID built against `Base.java`,
  not against `Impl.java`

#### Scenario: Method declared on an implemented interface

- **GIVEN** `IModule.java` declares `void init()` and `Module implements IModule`
  declares it too
- **AND** a caller holds `IModule m` and calls `m.init()`
- **THEN** the call resolves to `IModule.init` — the declaration named by the
  receiver's declared type, not every implementor

#### Scenario: Ancestor chain that leaves the corpus

- **GIVEN** a receiver typed as a class whose superclass is a third-party type not
  present in the source tree, and the method is declared by neither
- **THEN** no call edge is emitted for that call site

#### Scenario: A call on a record or enum links to what it declares or truly inherits

- **GIVEN** `interface Named { default String title() { return ""; } default String name() { return ""; } }`,
  `record Line(int n) implements Named { public String title() { return "line"; } }`,
  `record Other(int n) implements Named {}` and `enum Plain implements Named { ON }`
- **WHEN** a method calls `title()` on a parameter of each type
- **THEN** the call on `Line` links to `Line.title`, and those on `Other` and `Plain` to `Named.title`

#### Scenario: A member Java supplies gives no edge

- **GIVEN** the same `Named`, `record Label(String title) implements Named {}` and `enum Plain implements Named { ON }`
- **WHEN** a method calls `label.title()`, `plain.name()`, `plain.ordinal()` and `Plain.valueOf("ON")`
- **THEN** none of the calls has an edge: the accessor and `Enum`'s methods run, not `Named`'s

#### Scenario: Method declared by a parent of an interface

- **GIVEN** `interface B { void m(); }` and `interface A extends B {}`
- **WHEN** a method calls `a.m()` on a parameter `A a`
- **THEN** it has one `calls` edge, to `B`'s `m`

### Requirement: Java constructor calls emit edges to the constructor entity

For Java sources, `new Type(...)` SHALL emit a call edge to `Type`'s constructor
entity when `Type` resolves to an in-tree file that declares an explicit
constructor. A `new Type(...)` whose target declares no explicit constructor (the
implicit default constructor, which has no entity) SHALL emit no edge. A record's compact constructor SHALL be its
canonical constructor, with the record's components as parameters; an implicit canonical constructor SHALL give no edge.

#### Scenario: Instantiating a class with an explicit constructor

- **GIVEN** `Repo.java` declares `public Repo(String path)`
- **AND** a method body contains `new Repo("/tmp")`
- **THEN** the calling method's `calls` includes the `Repo` constructor's entity ID

#### Scenario: Instantiating a class with only a default constructor

- **GIVEN** `Plain.java` declares no constructor
- **WHEN** a body contains `new Plain()`
- **THEN** no call edge is emitted (no constructor entity exists to target)

#### Scenario: Instantiating a record

- **GIVEN** `record Point(int x, int y) { Point { check(x); } Point(int x) { this(x, 0); } static void check(int v) {} }` and
  `record Size(int w) { Size(String s) { this(1); } }`
- **WHEN** a body contains `new Point(1, 2)`, `new Point(1)` and `new Size(1)`
- **THEN** the first links to the compact constructor, which calls `check`, the second to `Point(int)`, and the third has
  no edge

### Requirement: Unconfirmed Java calls never produce a wrong edge

For Java sources, a call the AST layer cannot confirm SHALL NOT be mapped to an
entity. A callee whose receiver type is bound by an import that resolves outside
the source tree SHALL be left as an `external:` marker. A call SHALL emit nothing
when the receiver is a chained call, `super`, a `var`-declared variable, an
undeclared name, or a literal; when the receiver's type name matches more than one
in-tree definition; or when the resolved target and its ancestors declare no method
of that name.

#### Scenario: Third-party receiver stays external

- **WHEN** a body calls `logger.info(msg)` where `logger` is typed by an import
  that resolves outside the source tree
- **THEN** the callee is an `external:` marker and no in-tree entity edge is emitted

#### Scenario: Ambiguous type name is dropped

- **GIVEN** two files in the source tree both declare a class named `Config`
- **AND** a receiver is declared with type `Config` and the name cannot be bound to
  one file by import or same-package layout
- **THEN** no call edge is emitted for calls through that receiver

#### Scenario: Chained, super, and var receivers are inert

- **WHEN** a body contains `getRepo().load()`, `super.start()`, or
  `var r = make(); r.load()`
- **THEN** no `code.relationship.calls` edge is emitted for those call sites

#### Scenario: Resolved type that does not declare the method

- **WHEN** a receiver resolves to an in-tree class, but neither that class nor any
  ancestor declares the invoked method
- **THEN** no call edge is emitted, rather than an edge to a fabricated target

### Requirement: Java call resolution is deterministic and watch-safe

Java call edges SHALL depend only on the content of the source tree, never on the
order in which files are parsed. A cached view of another file's members SHALL be
validated against that file's current content before reuse, so a parse after an
edit observes the edited file rather than a stale member set.

#### Scenario: Parse order does not change the result

- **WHEN** the same source tree is parsed twice with the file order reversed
- **THEN** every entity's `calls` set is identical between the two runs

#### Scenario: An edited callee is observed on the next parse

- **GIVEN** `A.java` calls `b.run()` and `B.java` does not yet declare `run()`
- **WHEN** `run()` is added to `B.java` and `A.java` is parsed again
- **THEN** the call edge to `B.run` is now emitted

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
  name-bound direct calls to in-tree functions; **Rust** — calls whose path names the function (`f()`, `module::f()`,
  `Type::f()`, `Self::f()`) and `self.m()` on an inherent method, on a type with type parameters only when no other
  block or trait may give the name (#822), also inside the arguments of the standard assertion
  and printing macros; calls on any other value, trait methods, calls in other macros and functions used as values are
  dropped

#### Scenario: Coverage is disclosed where consumers read

- **WHEN** an operator or consumer consults the code-call-graph documentation for a supported
  language
- **THEN** the resolvable call forms and the deliberately-dropped forms for that language are
  stated, including C++'s total absence

#### Scenario: Go method coverage is disclosed on the impact tool

- **WHEN** an agent reads the `code_impact` tool description
- **THEN** it states that Go omits interface and promoted method calls and most local-receiver
  calls, and names the local forms that resolve

### Requirement: Java instance calls resolve through declared receiver types

For Java, a call `x.m(...)` where `x` is a local, parameter or field (an interface constant or record component
included) with an explicit declared type SHALL resolve `m` against that type with the own-class walk, and SHALL give no
edge when the type cannot be bound in-tree, is generic or inferred, or two candidates declare `m` at one depth. A
resolved edge MUST byte-match the callee's entity ID.

#### Scenario: Local-variable receiver resolves

- **GIVEN** a Java method declares `ModulePermissions p = ...` and calls `p.cloneAsTemplatePermission(...)`
- **AND** `ModulePermissions` declares `cloneAsTemplatePermission` in-tree
- **WHEN** the file is parsed
- **THEN** the calling method's `calls` includes the entity ID of
  `ModulePermissions.cloneAsTemplatePermission`, and `code_impact` on that method names the caller

#### Scenario: Ambiguous or unbindable receivers stay inert

- **WHEN** the receiver's declared type is not defined in-tree, is a type variable, or two
  ancestors at equal depth declare the method
- **THEN** no call edge is emitted for that call site

#### Scenario: An inherited interface constant wins over an imported type

- **GIVEN** `interface Codes { Helper JSON = new Helper(); }`, an in-tree `class Helper { void help() {} }`, and
  `class Use implements Codes` that imports `com.alibaba.fastjson.JSON` and calls `JSON.help()`
- **WHEN** the file is parsed
- **THEN** the call links to `Helper.help`, not to the imported `JSON`

### Requirement: Function-typed parameters never become callees

A call whose callee identifier binds to a function-typed parameter or function-typed local
variable of the enclosing scope SHALL NOT produce a call edge in any language: the parameter is
not a definition, so any such edge dangles by construction.

#### Scenario: Go function-valued parameter call is inert

- **GIVEN** a Go function `decide(..., stat func(string) bool)` whose body calls `stat(p)`
- **WHEN** the file is parsed
- **THEN** no `code.relationship.calls` edge names a `stat` entity, and graph-query resolution
  logs no missing-entity error for it

### Requirement: TypeScript and Svelte emit deterministic call edges

TS/JS and Svelte function and method bodies SHALL emit call edges for: direct calls to functions
defined in the same file; direct calls bound by in-tree import bindings, resolved through the
existing module→file machinery; and `this.`-receiver method calls resolved on the own class.
Everything else — property-chain receivers, dynamically computed callees, framework dispatch —
SHALL stay inert. Svelte components SHALL apply the same pass to their script blocks.

#### Scenario: Cross-module TS import call resolves

- **GIVEN** `lib/util.ts` exports `function helper()` and `lib/app.ts` imports and calls it
- **WHEN** `lib/app.ts` is parsed
- **THEN** the caller's `calls` includes `helper`'s entity ID built against `lib/util.ts`

#### Scenario: Svelte script block participates

- **GIVEN** a `.svelte` component whose script imports an in-tree function and calls it
- **WHEN** the component is parsed
- **THEN** the same call edge is emitted as for an equivalent `.ts` module

### Requirement: Model-assisted edge synthesis is prohibited

Call-edge extraction SHALL be a deterministic function of the corpus. No language pass may use a
model (LLM or learned ranker) to infer, disambiguate, or "recover" call edges: a guessed edge is
a fabricated fact, and zero fabrication outranks coverage. Ambiguity is always resolved by
dropping the edge.

#### Scenario: Ambiguity never escalates to inference

- **WHEN** a call site cannot be resolved by the deterministic rules of its language
- **THEN** the call site produces no edge, and no fallback inference path exists to produce one

### Requirement: Java calls to overloaded methods resolve to one overload or none
A Java call SHALL resolve to the unique overload, collected across the receiver's in-repo class hierarchy with the nearest declaration winning for an identical signature, whose parameter count accepts the call's argument count. The arity check MUST apply even when only one candidate exists, and when no in-repo candidate or more than one qualifies the call MUST emit no edge. A hierarchy that also reaches a type outside the repository does not block a unique in-repo match.

#### Scenario: Arity selects the overload
- **WHEN** a class declares `read(InputStream)` and `read(InputStream, int)`, and a method calls `read(in, 4)`
- **THEN** the caller has exactly one `calls` edge, to the two-parameter overload's entity ID

#### Scenario: Same-arity overloads emit no edge
- **WHEN** a class declares `visit(Text)` and `visit(Count)`, and a method calls `visit(x)`
- **THEN** the caller has no `calls` edge to either `visit` overload

#### Scenario: An overload inherited from a superclass is selected by arity
- **WHEN** `Base` declares `foo(int, int)`, its subclass `Sub` declares `foo(int)`, and a `Sub` method calls `foo(1, 2)`
- **THEN** the caller has exactly one `calls` edge, to `Base`'s `foo(int, int)` entity ID

#### Scenario: A single candidate with the wrong arity emits no edge
- **WHEN** a class declares only `add(Item)` and its in-repo code calls `add(0, item)` on an instance whose external superclass declares `add(int, Item)`
- **THEN** the caller has no `calls` edge to `add(Item)`

#### Scenario: A unique in-repo match links past an external ancestor
- **WHEN** a class extending the external `Exception` declares `report(String)`, and a method calls `report(msg)` on it
- **THEN** the caller has exactly one `calls` edge, to `report(String)`'s entity ID

#### Scenario: Constructor overloads follow the same rule
- **WHEN** a class declares constructors `OWSException(String)` and `OWSException(String, Throwable)`, and code calls `new OWSException(msg, e)`
- **THEN** the caller has one `calls` edge, to the two-parameter constructor's entity ID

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

### Requirement: Go locals are typed by a unique package function result

In production files and same-package internal tests, a short-declared local initialised by a call to a same-package
function, an imported in-repo package's function, or a function another indexed repository admitted, bound through
the caller's imports, SHALL type a method call's receiver only when the name binds uniquely to an unconstrained,
non-generic function, arity and result position match, and the result identifies a supported concrete receiver.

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
  position is an interface, a slice or a type parameter, with mismatched arity, by a function of a module no
  indexed repository serves, a blank- or dot-imported, excluded or nested-module package, or a qualifier bound to
  two packages, by a method call, a literal, `new`, a type assertion or `range`, or when the callee name is
  shadowed by a local
- **THEN** no `code.relationship.calls` edge is emitted for the method call

### Requirement: Test declarations type only same-package internal test callers

Only the local-typing lookup in a same-package internal test, and the implementer match of a type such a test
declares, SHALL consult that directory's same-package test declarations, for locals including a directly declared
field of an explicitly typed parameter. A call's final method SHALL resolve in the production method table.
Changes to test declarations SHALL leave every production caller's targets identical. File-name build constraints
SHALL be judged with a trailing `_test` removed.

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

### Requirement: A Go path indexed once re-links when another path's first view arrives after its peer read

A Go path with neither watching nor `index_interval` SHALL coalesce first view installs by other paths that its
last peer read missed, including installs during its seed, into one more walk that republishes, reconciled, each
file whose resolved calls changed. A lone path SHALL complete in one walk. Unless its file set, file contents and
every module, workspace and package input the re-link consumed equal its seed's, it SHALL publish nothing.

#### Scenario: Parallel one-shot seeds link both ways

- **GIVEN** semengine and semsource are added as separate sources with `watch: false` and no `index_interval`, and
  both walks begin before either view installs
- **WHEN** both seeds complete, in either order
- **THEN** semsource's `buildBodyResolver` has a `calls` edge to semengine's admitted `NewBodyResolver`, and the
  `external:` target its seed published for that call is gone

#### Scenario: Sibling paths of one frozen source link to each other

- **WHEN** one frozen AST source indexes the consumer and semengine as two watch paths, walked in sequence or
  overlapping
- **THEN** the consumer's call links to semengine's admitted ID

#### Scenario: A lone frozen path walks once

- **WHEN** a frozen source with one Go path seeds and no other path installs a view
- **THEN** it walks its checkout exactly once

#### Scenario: A changed snapshot is not re-linked

- **GIVEN** a one-shot consumer has seeded, and then a `.go` file is edited, added or deleted, or only its `go.mod`
  changes (a covering `replace` removed)
- **WHEN** a peer installs its first view
- **THEN** the consumer publishes nothing, keeps its seed's call targets and its view, and logs a WARN

#### Scenario: An unrelated excluded checkout has no effect

- **GIVEN** a one-shot consumer whose root holds an excluded nested checkout under `.worktrees/`
- **WHEN** a file in that checkout changes after the seed, and a peer then installs its first view
- **THEN** the consumer re-links and its call targets the peer's admitted ID

#### Scenario: A watched source waits for its sweep

- **WHEN** a peer installs its first view while a watched consumer is running
- **THEN** the consumer does not walk again until its next sweep

### Requirement: Go uses are type-checked at ingest where the toolchain can load the package

After the hand pass of a Go watch path, ast-source SHALL load each module under it with Go's package loader and, for
each package that type-checks without errors, SHALL add to the hand pass's entities: `calls` where a resolved
declaration is a call's callee, `implements` where a named type's value or pointer method set implements an
interface in the loaded packages, and `uses` from the innermost enclosing entity for every other resolved use.

#### Scenario: A constant used in a function body

- **GIVEN** a checked package whose function `NewReader` assigns the package constant `DefaultSubject` in its body
- **THEN** `NewReader` has a `code.relationship.uses` edge to `DefaultSubject`'s entity

#### Scenario: A function used as a value

- **GIVEN** a checked package whose registry function stores `CreateX` in a struct field without calling it
- **THEN** the registry function has a `code.relationship.uses` edge to `CreateX`, and no `calls` edge

#### Scenario: An implementer the hand resolver cannot key

- **GIVEN** a checked package whose struct implements an interface with a method taking `context.Context` and a
  method returning a channel
- **THEN** the struct has a `code.relationship.implements` edge to the interface

#### Scenario: Each entity names its provider

- **THEN** every Go entity of a checked package carries provider `checked`, and every other Go entity `hand`

### Requirement: Checked Go edges target only indexed declarations

A checked edge SHALL target only a package-level declaration or method mapping to a minted entity by file, start
line and name, or a field whose origin name's file, line and column match a field entity; an unmatched field gets no
edge. Another indexed repository's declaration SHALL map as calls do, except a field. No checked edge SHALL target
a local, parameter, builtin or unindexed module; a pair linked by `references` or `embeds` SHALL get no `uses`
edge; IDs SHALL NOT change.

#### Scenario: Nothing outside the index

- **GIVEN** a checked function that reads a local, a parameter, an unexported struct field, `len` and a
  standard-library constant
- **THEN** it gains no checked edge for any of them, and every entity ID equals the hand pass's

#### Scenario: Reads and writes of an exported field

- **GIVEN** a checked package where `mcpConfig` reads `cfg.SourceRoots`, `newConfig` builds
  `Config{SourceRoots: r}`, `wrap` reads `w.SourceRoots` through an embedded `Config`, and `box` reads `b.Val` of a
  `Box[string]` whose generic declaration has the exported field `Val`
- **THEN** `mcpConfig`, `newConfig` and `wrap` each have a `code.relationship.uses` edge to the `SourceRoots` field
  entity, and `box` to the `Val` field entity

#### Scenario: A field sharing a line and name with another declaration

- **GIVEN** a checked package declaring `type T struct{ T int }`, `func read(x T) int { return x.T }`, and on one
  line `type Outer struct{ X int; Inner struct{ X int } }` with `func get(o Outer) int { return o.X + o.Inner.X }`
- **THEN** `read` has a `uses` edge to the field `T.T` and still references the type `T`, and `get` has a `uses`
  edge to the field `Outer.X` and none for the inner `X`

#### Scenario: A field in a package that does not type-check

- **GIVEN** a package with a type error whose function reads an exported field
- **THEN** the field entity exists and no edge targets it

### Requirement: In a checked Go package the type checker wins

In a package that loaded and type-checked without errors, a hand `calls`, `references`, `embeds` or `implements`
edge whose source is in that package and which the checker does not confirm SHALL NOT be published; confirmed hand
edges SHALL stay. `receiver`, `parameter` and `returns` edges SHALL stay hand-built.

#### Scenario: A hand edge the checker does not confirm

- **GIVEN** a checked package in which the hand resolver emitted a `calls` edge the checker resolves elsewhere
- **THEN** that hand edge is not published, and the checker's edge is

### Requirement: A Go package that cannot be checked keeps its hand edges

A package, or a whole module, that fails to load, type-check or finish within its deadline SHALL keep every hand
edge, gain no checked edge, and SHALL NOT fail the pass; the failure SHALL be logged once per pass with its reason.

#### Scenario: No network, an uncached external dependency

- **GIVEN** no network route, an empty module cache, and a module requiring an external module not in the cache
- **THEN** the pass completes, the packages that could not load publish their hand edges with provider `hand`, the
  failure is logged once with its reason, and a package of that module that did check follows the checked rules

#### Scenario: A self-contained module offline

- **GIVEN** no network route, an empty module cache, and a module with no external dependency
- **THEN** its packages are checked and follow the checked rules

#### Scenario: A package with a type error

- **GIVEN** a module in which one package has a type error
- **THEN** that package publishes exactly its hand edges, and the module's other packages are checked

### Requirement: A Go watch edit reconciles its whole package

A watch edit to a Go file SHALL re-check the file's package and republish, through the existing publisher, every
entity of that package whose edges or provider changed, unchanged sibling files included. When the re-check fails,
every file of the package SHALL be republished with its hand edges and provider `hand`. Importers outside the
package are not re-checked.

#### Scenario: An alias retarget reaches an unchanged sibling

- **GIVEN** a checked package where `a.go` declares `type Client = A`, both `A` and `B` define `Run`, and the
  untouched `b.go` declares `func use(c Client) { c.Run() }`
- **WHEN** `a.go` is edited to `type Client = B`
- **THEN** `use` is republished with a `calls` edge to `B.Run` and no edge to `A.Run`

#### Scenario: A re-check that fails restores hand edges across the package

- **GIVEN** a checked package of two files
- **WHEN** one file is edited to introduce a type error
- **THEN** both files are republished with exactly their hand edges and provider `hand`, and no checked edge remains

### Requirement: Exported Go struct fields are entities

The Go parser SHALL mint one `field` entity for each exported, named field of a top-level struct type declaration,
with the ID `<authority>.<system>.golang.field.<path>-<Struct>-<Field>`. Blank, embedded and unexported fields, and
fields of a nested anonymous struct type, SHALL get none. Other entities' IDs and parsed edges SHALL be unchanged; a
package loaded only to find field owners (one `./...` skips) SHALL get normal checked edges.

#### Scenario: A config field

- **GIVEN** `config/config.go` declaring `type Config` with the fields `SourceRoots []string` (tagged
  `json:"source_roots"`), `secret string`, an embedded `Base`, `_ int`, and `Inner struct{ X int }`
- **THEN** the file yields field entities `SourceRoots` and `Inner` and no other; `SourceRoots` has an ID ending
  `golang.field.config-config-go-Config-SourceRoots`, title `SourceRoots`, signature `SourceRoots []string`, its
  doc or line comment as its comment, and its file as container

#### Scenario: Existing IDs and edges are unchanged

- **THEN** every entity the file yielded before this change has the same ID and the same parsed edges

#### Scenario: A field owner loaded beside ./... gets normal checked edges

- **GIVEN** a module whose `use` package imports `testdata/config`, which declares `type Config struct{ SourceRoots
  []string }`, `type Doer interface{ Do() }`, `const K = 42` and `func Read() int { return K }`, and whose `use`
  declares `type Impl struct{}` with `func (Impl) Do() {}` and `func Roots(c config.Config) []string`
- **THEN** a seed gives `Roots` a `uses` edge to `SourceRoots`, `Impl` an `implements` edge to `Doer`, and `Read`
  provider `checked` with a `uses` edge to `K`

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

### Requirement: Rust calls link only where the path names the function

A Rust body SHALL emit a call edge for `f()`, `module::f()`, `Type::f()` and `Self::f()` when the path resolves, as Rust
scopes names, to exactly one function or inherent method in the watch path, and for `self.m()` when `m` is an inherent
method of the impl's type. On a type with type parameters, "Methods of generic Rust types link only when certain"
decides. The method MAY be in any file of the crate. Every edge SHALL name an ID the source emits.

#### Scenario: A function in another module

- **GIVEN** `src/main.rs` holds `mod plan; use plan::split as cut; fn run() { cut(); plan::join(); crate::plan::join(); }`
  and `src/plan.rs` declares `pub fn split()` and `pub fn join()`
- **WHEN** `src/main.rs` is parsed
- **THEN** `run` has exactly two call edges, to `split` and `join` in `src/plan.rs`

#### Scenario: Associated functions and self

- **GIVEN** `struct Q` in `src/q.rs` and, in `src/ops.rs`, `impl Q { fn new() -> Self { Self::zero() } fn zero() -> Self
  { .. } fn go(&self) { self.step() } fn step(&self) {} }`, and elsewhere a function calling `Q::new()`
- **WHEN** the crate is indexed
- **THEN** the caller links to `new`, `new` to `zero`, and `go` to `step`

#### Scenario: A test calls its parent module through a glob

- **GIVEN** `fn plan()` beside `#[cfg(test)] mod tests { use super::*; #[test] fn t() { assert_eq!(plan(), 1); } }`
- **WHEN** the file is parsed
- **THEN** `t` links to `plan`

#### Scenario: Type arguments and a type alias

- **GIVEN** `struct B<T>(T); impl<T> B<T> { fn new() {} } type I = B<u8>; fn conv<T>() {}`
- **WHEN** one function calls `B::<u8>::new()`, another `I::new()` and a third `conv::<u8>()`
- **THEN** the first two link to `new` and the third to `conv`

### Requirement: Methods of generic Rust types link only when certain

On a type that declares type or const parameters, `Type::f()`, `Self::f()` and `self.m()` SHALL link only when the type
has exactly one inherent function of that name, with or without `self`, and no trait may give the type that name. A
`self.m()` call also needs `m` to take `self`. Type arguments and bounds SHALL
NOT be compared, so a call they would settle has no edge (#822). On any other type an inherent method SHALL win over a
trait's.

#### Scenario: Two blocks with one method name

- **GIVEN** `impl Buffer<u8> { fn new() -> Self { .. } }` and `impl Buffer<u16> { fn new() -> Self { .. } }`
- **WHEN** functions call `Buffer::<u8>::new()`, `Buffer::<u16>::new()` and `Buffer::new()`
- **THEN** none has an edge

#### Scenario: Two blocks, one method taking self

- **GIVEN** `impl Buffer<u8> { fn size(&self) {} fn go(&self) { self.size() } }` and `impl Buffer<u16> { fn size() {} }`
- **WHEN** the file is parsed
- **THEN** `go` has no edge

#### Scenario: An alias, a macro argument and self follow the same rule

- **GIVEN** the types of the next two scenarios
- **WHEN** the call is written through a type alias, inside `dbg!(..)`, as `Self::reset(self)` or as `self.reset()`
- **THEN** it has an edge only where the direct path has one

#### Scenario: A trait gives the same name

- **GIVEN** `impl<T: Default> Cache<T> { fn reset(&mut self) { .. } fn go(&mut self) { self.reset(); Self::reset(self) } }`
  and `impl Reset for Cache<Session> { fn reset(&mut self) { .. } }`
- **WHEN** functions call `Cache::<Session>::reset(c)` and `Cache::<u32>::reset(c)`
- **THEN** neither has an edge, and `go` has none

#### Scenario: A block that covers only some arguments

- **GIVEN** `struct Cache<T, Store = Local>(T, Store)`, `impl<T> Cache<T> { fn reset(&mut self) {} }` and
  `impl<T> Reset for Cache<T, Remote> { fn reset(&mut self) {} }`
- **WHEN** a function calls `Cache::<u32, Remote>::reset(c)`
- **THEN** it has no edge

#### Scenario: Where a trait's method can come from

- **WHEN** the name is one the trait declares with a default body, or comes from a blanket impl, a derive, a trait of
  another crate in the watch path, or an implemented trait outside it that is not known to lack the name
- **THEN** the trait may give it, and the call has no edge

#### Scenario: One method and no trait

- **GIVEN** `struct Key<T = u64>(T); impl Key<u64> { fn new(id: u64) -> Self { .. } } type UserKey = Key<u64>;`
- **WHEN** functions call `Key::<u64>::new(1)` and `UserKey::new(1)`
- **THEN** both link to `new`

#### Scenario: A type without type parameters

- **GIVEN** `struct Plain; impl Plain { fn reset(&self) {} fn go(&self) { self.reset() } }` and a trait impl for `Plain`
  that also has `reset`
- **WHEN** a function calls `Plain::reset(&p)`
- **THEN** it and `go` link to the inherent `reset`

### Requirement: Uncertain Rust calls never produce an edge

A Rust call SHALL emit no edge when it is a call on a value other than `self`, resolves to a trait method or a tuple
constructor, names a local binding, is inside a macro other than the standard assertion and printing macros, reaches a
function the source does not publish, or resolves to no definition or to more than one.

#### Scenario: A call on a value

- **WHEN** a function with parameter `q: &Q` calls `q.step()`
- **THEN** it has no edge to `step`

#### Scenario: A trait method

- **WHEN** `impl Drop for G { fn drop(&mut self) {} }` exists and a function calls `drop(x)`, `G::default()` and
  `<G as Drain>::drain(&g)`
- **THEN** it has no call edge

#### Scenario: A local that shadows a function

- **GIVEN** `fn load()` and `fn run() { let load = || 1; load(); }`
- **WHEN** the file is parsed
- **THEN** `run` has no edge to `load`

#### Scenario: Two definitions for two platforms

- **GIVEN** `#[cfg(unix)] #[path = "unix.rs"] mod sys;` and `#[cfg(windows)] #[path = "windows.rs"] mod sys;`, each
  file declaring `pub fn open()`
- **WHEN** a function calls `sys::open()`
- **THEN** it has no edge

### Requirement: Rust calls link between crates of one watch path

A path that starts with a crate name SHALL resolve into that crate only when the calling package's `Cargo.toml` names it
as its own library or as a dependency with a `path`, directly or through the workspace, inside the watch path.

#### Scenario: A workspace dependency

- **GIVEN** `cli/Cargo.toml` with `core-lib = { path = "../core" }`, where `core` declares `pub fn run()`
- **WHEN** `cli/src/main.rs` calls `core_lib::run()`
- **THEN** it links to `run` in `core/src/lib.rs`

#### Scenario: A registry dependency with a local namesake

- **GIVEN** the same workspace, and `cli/Cargo.toml` with `core-lib = "1.2"`
- **WHEN** `cli/src/main.rs` calls `core_lib::run()`
- **THEN** it has no edge

### Requirement: The nearest Java ancestor follows Java's inheritance rules

For each signature, the walk SHALL take the nearest inherited superclass method first, skipping package-private methods
where inheritance crosses a package boundary. Among eligible interface declarations, it SHALL discard those overridden
by a more specific interface; if unrelated declarations remain, no edge, regardless of distance. Private methods, and an
interface's static ones, SHALL NOT be inherited.

#### Scenario: A superclass's method wins over an interface's

- **GIVEN** `class Base { public int id() { return 1; } }`, `class Mid extends Base {}`, `interface HasId { int id(); }` and
  `class Item extends Mid implements HasId {}`
- **WHEN** a method calls `item.id()` on a parameter `Item item`
- **THEN** it has one `calls` edge, to `Base`'s `id`

#### Scenario: An override of a generic parent's method links

- **GIVEN** `interface Repo<T> { void save(T t); }` and `interface Users extends Repo<User> { void save(User u); }`
- **WHEN** a method calls `users.save(u)` on a parameter `Users users`
- **THEN** it has one `calls` edge, to `Users`'s `save`, because `save(User)` overrides `save(T)` with `T` bound to `User`

#### Scenario: A type argument passes through a superclass chain

- **GIVEN** `class Base<T> { void save(T t) {} }`, `class Mid<U> extends Base<U> {}` and
  `class Leaf extends Mid<User> { void save(User u) {} }`
- **WHEN** a method calls `leaf.save(u)` on a parameter `Leaf leaf`
- **THEN** it has one `calls` edge, to `Leaf`'s `save`

#### Scenario: A raw supertype keeps the parent's method erased

- **GIVEN** the same `Base<T>` and `class RawImpl extends Base { void save(User u) {} }`
- **WHEN** a method calls `raw.save(u)` on a parameter `RawImpl raw`
- **THEN** it has no `calls` edge, because `save(User)` is an overload of `save(Object)`

#### Scenario: An overload beside an inherited generic method

- **GIVEN** the same `Repo<T>` and `interface Batches extends Repo<User> { void save(Batch b); }`
- **WHEN** a method calls `batches.save(u)` on a parameter `Batches batches`
- **THEN** it has no `calls` edge, because both methods take one argument

### Requirement: Java calls into another indexed repository resolve to that repository's admitted entity

A call on a type proved outside the tree and declared once by exactly one other Java path of its authority SHALL
link the one explicit candidate that path admitted and its argument count selects, reading neither the pinned
version nor the peer's disk. Withhold peer method selection when an unread ancestor could supply a competing method.
Constructors are never inherited and remain eligible under the same unique-arity and admission rules. Otherwise no
edge SHALL go to another repository.

#### Scenario: A method an imported interface inherits

- **GIVEN** repository B declares `org.b.api.IModule` with `String getId()` and `org.b.api.ISensor extends IModule`,
  and repository A, indexed under the same authority, imports `org.b.api.ISensor`
- **WHEN** a method in A calls `s.getId()` on a parameter `ISensor s`
- **THEN** its `calls` include the entity ID B admitted for `IModule.getId()`

#### Scenario: Overloads select by argument count

- **GIVEN** B's `org.b.data.Block` declares `double get(int)` and `double get()`
- **WHEN** A calls `b.get(0)` on a `Block b`
- **THEN** the edge targets B's `get(int)`
- **AND** when B declares two one-argument `get` overloads, `b.get(0)` emits no edge to B

#### Scenario: An implicit constructor takes part in selection

- **GIVEN** B declares `public record Key(String value) { public Key(int i) { this(String.valueOf(i)); } public Key()
  { this(0); } }`: implicit `Key(String)`, explicit `Key(int)` and `Key()`
- **WHEN** A calls `new Key("abc")`, `new Key(3)` and `new Key()`
- **THEN** neither one-argument call emits an edge, because two candidates accept one argument, and only `new Key()`
  links, to B's `Key()`

#### Scenario: A library ancestor withholds the peer type's methods

- **GIVEN** B declares `public class Log extends java.util.ArrayList<String> { public Log() {} public boolean
  add(int count) {…} }`
- **WHEN** A calls `log.add("x")` on a `Log log`, and `new Log()`
- **THEN** no edge targets B's `add(int)`, and `new Log()` targets B's `Log()`

#### Scenario: Ownership counts every declaring path

- **GIVEN** B declares `org.shared.Client` in two modules and C declares it once, each with `send()`
- **WHEN** A imports `org.shared.Client` and calls `c.send()`
- **THEN** no edge targets B's or C's `send()`
- **AND** with C alone, the edge targets C's `send()`, even when another method of C's `Client` was not admitted

#### Scenario: A split package's bare name never links

- **GIVEN** A and B both declare classes in package `org.x`, and only B declares `org.x.Helper` with `run()`
- **WHEN** a class of A in `org.x` calls `h.run()` on a `Helper h` without importing it
- **THEN** no edge targets B's `run()`
- **AND** with `import org.x.Helper;` the edge targets B's `run()`

#### Scenario: A nearer binding withholds the imported name

- **GIVEN** A imports `api.Client`, which B declares with `send()`
- **WHEN** A calls `c.send()` on `Client c` in a class extending a library `lib.Base` (whose member type `Client`
  javac binds), in `<Client extends Sender> void run(Client c)`, beside a local class `Client`, or where `Client`
  comes from `import static api.Outer.Client;`
- **THEN** no edge targets B's `Client.send()`

#### Scenario: A receiver declared twice keeps one proved type

- **WHEN** A declares `Client c` in two sibling blocks of one method and calls `c.send()`
- **THEN** the edge targets B's `send()` when both declarations prove `api.Client`, and none when one names
  another type

#### Scenario: B indexed after A

- **GIVEN** A was indexed before B's first view, and A's call to `org.b.data.Block.get(int)` had no edge to B
- **WHEN** B's first full pass is accepted
- **THEN** A's next full pass, or its re-link when A is indexed once (Java only, or Java and Go), emits the edge
- **AND** after B's source stops, A's next full pass emits no edge to B

