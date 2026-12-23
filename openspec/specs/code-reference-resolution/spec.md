# code-reference-resolution Specification

## Purpose
How the AST layer resolves a referenced type/symbol name (a base class in
`class X(Base)`, a type annotation) to the deterministic entity ID of its
definition, so that `extends` / `implements` / `references` edges connect in the
graph. Resolution is same-file (a bare local name resolves to a same-file class)
and cross-file (an imported name resolves to its definition in the importing
module's file). Consumed by `code_context` / `code_impact` (fusion code lens) and
any downstream that walks code dependency edges.
## Requirements
### Requirement: Reference edges resolve to the definition's entity ID
The AST layer SHALL set every emitted type-dependency edge
(`code.relationship.extends`, `code.relationship.implements`,
`code.relationship.references`, `code.relationship.embeds`) to the exact
deterministic entity ID of the referenced symbol's **definition** — never an ID
derived from the referrer's location. A referenced name that resolves MUST produce
a target ID byte-identical to the ID the definition constructs for itself (the same
`NewCodeEntity` path: 6-part ID, `SystemSlug(project)` system segment, definition
entity-type segment). This holds for **every supported language** — Python, Java,
TypeScript/JavaScript, and Go — not only Python.

#### Scenario: Same-file base class
- **WHEN** a Python file defines `class Base:` and `class Derived(Base):`
- **THEN** `Derived`'s `extends` edge target equals `Base`'s own entity ID
- **AND** the edge resolves in the graph (relations show `Derived` under `Base`'s `extended_by`)

#### Scenario: Reference id must equal definition id
- **WHEN** a type reference is resolved to a definition in a known file
- **THEN** the constructed target ID is identical to that definition's entity ID
  (segment-for-segment), so the edge is not dangling

#### Scenario: Java / TS same-file hierarchy edge equals definition id
- **WHEN** a Java or TypeScript file defines a base `class Animal` (or interface)
  and a subtype in the same file (`class Dog extends Animal`, `class C implements I`)
- **THEN** the subtype's `extends`/`implements` target equals the base's own entity
  ID segment-for-segment — the kind segment is `class`/`interface` (not `type`) and
  the system segment is `SystemSlug(project)` (not the raw project)

#### Scenario: Go same-file embed equals definition id
- **WHEN** a Go file defines `type Base struct{}` and `type Derived struct{ Base }`
- **THEN** `Derived`'s `embeds` target equals `Base`'s own entity ID — the kind
  segment is `struct` (the definition's real kind), not the hard-coded `type`

### Requirement: Imported type references resolve to their defining module
When a referenced type name is bound by an in-tree import, the AST layer SHALL
resolve the edge target against the **defining module's file**, so cross-file
`extends` / `references` edges connect. Resolution SHALL use the referrer file's own
import bindings and a module-name→file resolver rooted at the ingested source root.

#### Scenario: Cross-module base class via from-import
- **GIVEN** `pkg/base.py` defines `class BaseClient:`
- **AND** `pkg/client.py` contains `from pkg.base import BaseClient` and `class AsyncClient(BaseClient):`
- **WHEN** `pkg/client.py` is parsed
- **THEN** `AsyncClient`'s `extends` target equals `BaseClient`'s entity ID (built against `pkg/base.py`)

#### Scenario: Recognized import binding forms
- **WHEN** a name is bound by `import m`, `import m as a`, `from m import N`, `from m import N as A`, or a relative import (`from . import x`, `from ..p import y`)
- **THEN** the resolver maps the locally-bound name to its origin module and original name for target-ID construction

#### Scenario: Order-independent resolution
- **WHEN** the referrer file is parsed before the file that defines the referenced type
- **THEN** the edge target is still the correct definition ID (IDs are intrinsic and deterministic), and the edge resolves once both entities are present

### Requirement: Unresolvable references never produce a wrong edge
A reference that cannot be resolved to an in-tree definition SHALL NOT be silently
mapped to an incorrect entity. It SHALL remain inert — either a dangling target the
graph engine drops, or an `external:` / `builtin:` marker — never a target that
resolves to a different real entity. In Go, Java, TypeScript and Python, a use of
a name bound as a type parameter in scope SHALL give no edge.

#### Scenario: Third-party / stdlib reference
- **WHEN** a referenced type is imported from a module that does not resolve within the source root (e.g. a stdlib or third-party package)
- **THEN** the reference is left as an external/inert target and no edge to an in-tree entity is emitted

#### Scenario: Out-of-scope reference forms stay inert
- **WHEN** a name would only be resolvable via a star-import (`from m import *`), a re-export through a package `__init__`, or a dynamic import
- **THEN** the reference is left inert (no edge), not resolved to a wrong target

#### Scenario: A function's type parameter never binds
- **GIVEN** a file declaring a type `T` and a generic function binding `T` (Go `func Identity[T any](v T) T`, Java `<T> T identity(T x)`, TypeScript `function identity<T>(x: T): T`, Python `def identity[T](x: T) -> T`)
- **WHEN** the file is parsed
- **THEN** the function has no `code.relationship.parameter` or `code.relationship.returns` edge to `T`

#### Scenario: An enclosing generic type's or class's parameter never binds
- **GIVEN** a file declaring a type `T` and a generic type or class binding `T` (Go `type Box[T any] struct{ v T }` with method `func (b Box[U]) Echo(v U) U`; Java `class Box<T>` with field `T v`, method `T get()`; TypeScript and Python `class Box` binding `T` with method `get(x: T): T`)
- **WHEN** the file is parsed
- **THEN** neither the type nor its members has a `code.relationship.references`, `code.relationship.parameter` or `code.relationship.returns` edge to `T` or to any declaration named `U`

#### Scenario: A genuine use beside a binder of another name keeps its edge
- **GIVEN** a file declaring a type `T` and a generic function binding only `U` that takes a `T` (Go `func Real[U any](v T) U`, and the same shape in Java, TypeScript and Python), and a non-generic member returning `T` in a class that binds nothing
- **WHEN** the file is parsed
- **THEN** each has its `parameter` or `returns` edge to the declared `T`, and no edge for `U`

#### Scenario: A module-level Python TypeVar binds until a class rebinds the name
- **GIVEN** a Python file with `from typing import TypeVar`, `T = TypeVar("T")`, `def identity(x: T) -> T`, then `class T`, then `def real(x: T) -> T`
- **WHEN** the file is parsed
- **THEN** `identity` has no `parameter` or `returns` edge to the class `T`, and `real` has both

### Requirement: Type-dependency edge kind is inferred from syntactic position

The AST layer SHALL infer an edge's target kind from syntactic position where the grammar fixes it: a class `extends`
targets a class; `implements` and an interface `extends` target an interface. For a field, parameter, return or alias
type, a **same-file** definition SHALL resolve to its real kind, and a cross-file one of unknown kind SHALL stay inert
rather than guess. In Java and Python the nearest-scope requirements decide which definition a bare name denotes.

#### Scenario: implements targets an interface, extends targets a class
- **WHEN** a Java or TS class declares `extends Base` and `implements Iface`
- **THEN** the `extends` target is built with kind `class` and the `implements`
  target with kind `interface`, each matching its definition's kind segment

#### Scenario: interface extends targets an interface
- **WHEN** a Java or TS interface declares `extends Other`
- **THEN** the `extends` target is built with kind `interface`

#### Scenario: same-file unknown-kind reference resolves via the file's definitions
- **WHEN** a field/return type denotes a class/interface/enum defined in the same file
- **THEN** the reference resolves to that definition's real kind and its entity ID

### Requirement: Cross-file references resolve per-language to the defining file
The AST layer SHALL resolve a cross-file type reference — in Java, TypeScript/
JavaScript, and Go — against the **defining file's** repo-root-relative path using a
language-appropriate resolver, so the edge target byte-matches that definition.
Resolution stays per-file and filesystem-driven (no whole-project index) and
order-independent. TS/JS imports also resolve through the nearest tsconfig `paths`
and SvelteKit's `$lib`, for references and calls alike.

#### Scenario: Java import resolves to the package file
- **GIVEN** `a/b/Animal.java` defines `class Animal`
- **AND** `x/Dog.java` contains `import a.b.Animal;` and `class Dog extends Animal`
- **WHEN** `x/Dog.java` is parsed
- **THEN** `Dog`'s `extends` target equals `Animal`'s entity ID (built against `a/b/Animal.java`)

#### Scenario: Java same-package reference without an import
- **GIVEN** `a/b/Animal.java` and `a/b/Dog.java` share package `a.b`
- **AND** `Dog.java` contains `class Dog extends Animal` (no import — same package)
- **THEN** `Dog`'s `extends` target resolves to `Animal`'s entity ID via the referrer's package directory

#### Scenario: TS relative import resolves to the module file
- **GIVEN** `base.ts` exports `class Base`
- **AND** `client.ts` contains `import { Base } from './base'` and `class Derived extends Base`
- **WHEN** `client.ts` is parsed
- **THEN** `Derived`'s `extends` target equals `Base`'s entity ID (built against `base.ts`)

#### Scenario: TS `$lib` import resolves under a SvelteKit project
- **GIVEN** `ui/svelte.config.js` exists and `ui/src/lib/contracts/m.ts` exports `function parse()`
- **AND** `ui/src/lib/api/w.ts` imports `parse` from `$lib/contracts/m` and calls it
- **WHEN** `ui/src/lib/api/w.ts` is parsed
- **THEN** the caller's call target equals `parse`'s entity ID built against `ui/src/lib/contracts/m.ts`

#### Scenario: TS tsconfig `paths` import resolves
- **GIVEN** `tsconfig.json` sets `baseUrl` `.` and `paths` `{"@app/*": ["src/app/*"]}`, and `src/app/base.ts` exports `class Base`
- **AND** `src/x/client.ts` contains `import { Base } from '@app/base'` and `class Derived extends Base`
- **WHEN** `src/x/client.ts` is parsed
- **THEN** `Derived`'s `extends` target equals `Base`'s entity ID (built against `src/app/base.ts`)

#### Scenario: Go same-package cross-file embed
- **GIVEN** `a.go` defines `type Base struct{}` and `b.go` (same directory/package)
  defines `type Derived struct{ Base }`
- **WHEN** `b.go` is parsed
- **THEN** `Derived`'s `embeds` target equals `Base`'s entity ID (built against `a.go` with kind `struct`)

#### Scenario: Out-of-tree and out-of-scope references stay inert
- **WHEN** a reference resolves only via a bare/`node_modules` specifier, a
  fully-qualified stdlib/third-party name, a wildcard/star import, a re-export
  through a barrel/package, a namespace package, a `paths` entry inherited
  through tsconfig `extends`, or an alias whose target is missing or outside the
  source root
- **THEN** the reference is left `external:`/`builtin:`/inert — never mapped to a wrong in-tree entity

### Requirement: Java type resolution spans a repo's module source roots

Java SHALL probe other roots of the referrer's layout after its own; a full name under exactly one binds, under
several none and is not external. A same-package simple name SHALL bind in its own directory, then in its module's
roots its set compiles against (test: main, testFixtures; testFixtures: main), only when the occurrence excludes a
nearer binding. Doubt, several matches or one in another set SHALL give no edge, marker or signature proof. Discovery
SHALL be bounded and order-independent.

#### Scenario: Type imported from a sibling module resolves

- **GIVEN** `lib/core/src/main/java/a/Repo.java` declares `public class Repo`
- **AND** `app/src/main/java/x/Svc.java` imports `a.Repo` and references it
- **WHEN** `Svc.java` is parsed
- **THEN** the reference resolves to `Repo`'s entity ID built against
  `lib/core/src/main/java/a/Repo.java`

#### Scenario: Test sources reach main sources

- **GIVEN** `app/src/main/java/a/Repo.java` declares `Repo`
- **AND** `app/src/test/java/a/RepoTest.java` references `Repo`
- **THEN** the reference resolves, because a referrer under one standard layout
  still reaches roots of the sibling layout

#### Scenario: The same fully-qualified name in two modules resolves to neither

- **GIVEN** `m1/src/main/java/a/Dup.java` and `m2/src/main/java/a/Dup.java` both
  declare `a.Dup`
- **WHEN** a third module imports `a.Dup`
- **THEN** no edge is emitted for that reference, and it is NOT reported as an
  `external:` third-party type

#### Scenario: A flat repo layout is unaffected

- **GIVEN** a repository whose sources are not under a `src/<phase>/java` layout
- **THEN** resolution behaves exactly as before, probing the referrer's own root
  and the repository root only

#### Scenario: A same-package name in a test binds to its module's main source

- **GIVEN** `svc/src/main/java/org/u/ModuleUtils.java` declares `ModuleUtils.expand(String)`
- **AND** `svc/src/test/java/org/u/TestExpansion.java`, in package `org.u` with no import, calls `ModuleUtils.expand("x")`
- **AND** `other/src/main/java/org/u/ModuleUtils.java` declares the same type in another module
- **WHEN** `TestExpansion.java` is parsed
- **THEN** the call links to `expand` in `svc/src/main/java/org/u/ModuleUtils.java`

#### Scenario: A test class shadowing a main class binds to the test's own

- **GIVEN** `svc/src/main/java/org/u/Helper.java` and `svc/src/test/java/org/u/Helper.java` both declare `org.u.Helper`
- **WHEN** a test in `svc/src/test/java/org/u` calls `run()` on a `Helper`
- **THEN** the call links to the test's `Helper.run`, and main sources never bind a test class

#### Scenario: A same-package name the module cannot prove gives no edge

- **GIVEN** `org.u.Shared` declared under both `svc/src/main/java` and `svc/src/testFixtures/java`, and `org.u.ModuleUtils` under `svc/src/main/java`
- **WHEN** a test under `svc/src/test/java/org/u` calls a method of `Shared`, and a class under `svc/src/integrationTest/java/org/u` calls `ModuleUtils.expand`
- **THEN** neither call has an edge or a marker

#### Scenario: A cross-root match an unread ancestor could shadow gives no edge

- **GIVEN** `app/src/main/java/app/Listener.java` with `interface Listener { void changed(); }`, and `app/src/test/java/app/Screen.java` with `class Screen extends ext.Framework { static class K implements Listener { public void changed() {} } void go(Listener l) { l.changed(); } }`, where `ext.Framework` is outside the tree and declares a public nested `Listener` with `changed()`
- **WHEN** `Screen.java` is parsed
- **THEN** neither `Screen.K`'s parent nor `go`'s call links to `app/src/main/java/app/Listener.java`, and a proved same-type call in `Screen` keeps its link

### Requirement: Go types implement in-repo interfaces their declared methods satisfy

For Go sources, a non-generic concrete named type SHALL carry a `code.relationship.implements` edge to a nonempty,
non-generic in-repo interface made only of explicitly declared methods, among its candidates, when it directly
declares each method with a signature of supported, identical types. A production type's candidates are its own
package and the in-repo packages its package imports; the internal-test Requirement extends a test type's. Any
other case SHALL emit no edge.

#### Scenario: Implementer in another package

- **GIVEN** in-repo package `graph` declares `type Graphable interface { EntityID() string; Triples()
  []message.Triple }`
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

### Requirement: Go internal test types implement production interfaces by the same rule

A type declared in a same-package internal test file SHALL get `implements` edges by the Go implementer rule, its
declaration and methods read from that directory's internal test files, each declared once, unconstrained, and
not in production files. Its candidates SHALL be production interfaces of the production rule's packages and of
in-module packages whose production files import its package. A production type's edges SHALL NOT depend on tests.

#### Scenario: A test double implements an imported interface

- **GIVEN** in-repo package `graph` declares `type Graphable interface { EntityID() string; Triples()
  []message.Triple }`, and a production file of package `graphingest` imports `graph`
- **AND** `component_fixture_test.go` (`package graphingest`, unconstrained) declares `type mergeTestGraphable
  struct{}` with `func (g *mergeTestGraphable) EntityID() string` and `func (g *mergeTestGraphable) Triples()
  []message.Triple`
- **WHEN** the test file is parsed
- **THEN** `mergeTestGraphable`'s `implements` includes `Graphable`'s entity ID
- **AND** `code_impact` on `Graphable` names `mergeTestGraphable` under `implemented_by` with `test: true`

#### Scenario: A test double implements an interface of a package importing its own

- **GIVEN** `graph` (production) imports `message` and declares `Graphable` as in the scenario above
- **AND** `storable_test.go` (`package message`, unconstrained) declares `type TestStoredEntity struct{}` with
  `func (t *TestStoredEntity) EntityID() string` and `func (t *TestStoredEntity) Triples() []Triple`
- **WHEN** the test file is parsed
- **THEN** `TestStoredEntity`'s `implements` includes `Graphable`'s entity ID
- **AND** a production type of `message` with the same methods gets no edge to `Graphable`

#### Scenario: Uncertain test types give no edge

- **WHEN** the test type is declared in an external `package p_test` file, a build-constrained test file (a
  `//go:build` line or a `_linux_test.go` name), twice (in one file or across files, or beside a constrained
  competitor in either order), or under a name production also declares,
  or a needed method is declared twice or only in a constrained test file, or its signature names a test-declared
  type, or the interface is declared in a test file, reachable only through a test file's imports, or in an
  importing package that is excluded, behind a link, or in a nested module
- **THEN** no `implements` edge is emitted for that pair

#### Scenario: Doubtful test signatures give no edge

- **WHEN** a test method writes `[]q.Triple` where two imports bind `q` (duplicate aliases, or an alias and an
  unaliased package named `q`, in either order), or returns `string` while a sibling internal test declares
  `type string int`
- **THEN** no `implements` edge is emitted for that pair, and the production path's edges are unchanged

#### Scenario: Importers are discovered once per pass

- **WHEN** a seed or sweep parses two qualifying test files, or a single test file is parsed cold, or a sweep runs
  after the importing package dropped its import
- **THEN** both files see the same importer map from one discovery, the cold parse finds the reverse-importer edge,
  and after the removal the edge is gone on that sweep

#### Scenario: Test files never change a production type's edges

- **GIVEN** a production type `Store` implementing production interface `Getter`, and production interface `Closer`
  with `Close()` that `Store` does not declare
- **WHEN** an internal test file declares `func (s *Store) Close()` and a second `type Store`
- **THEN** `Store`'s `implements` is exactly `Getter`'s entity ID, as without the test file

### Requirement: Go local type names bind within the package and build variant

A bare Go type name SHALL resolve, for every edge kind including a method's receiver, to a top-level type of that
name in the same file; else to the one declaration of that name in the package's own compiled files whose build
constraint is empty or equal to the referring file's, only when the referring file belongs to that package and
exactly one such declaration exists; else it SHALL give no edge.

#### Scenario: An external test package's type keeps its methods
- **GIVEN** `fix.go` (`package fix`) declaring `type T struct{}` with method `M`, and `fix_test.go` (`package fix_test`) declaring `type T struct{}` with method `TestOnly`
- **WHEN** both files are parsed
- **THEN** `M`'s receiver is `fix.go`'s `T` and `TestOnly`'s receiver is `fix_test.go`'s `T`

#### Scenario: Build variants keep their own methods
- **GIVEN** `impl_darwin.go` and `impl_linux.go` each declaring `type Platform struct{}` with a method, and `types_linux.go` declaring `type Conn struct{}` used as a parameter in `impl_linux.go`
- **WHEN** the files are parsed
- **THEN** each method's receiver is its own file's `Platform`, and the `impl_linux.go` parameter binds to `types_linux.go`'s `Conn`

#### Scenario: An ordinary sibling still binds
- **GIVEN** `types.go` declaring `type T struct{}` and `methods.go` in the same package declaring `func (t *T) M()` and `func F(t T)`
- **WHEN** `methods.go` is parsed
- **THEN** `M`'s receiver and `F`'s parameter are `types.go`'s `T`

#### Scenario: An ambiguous name gives no edge
- **GIVEN** `Platform` declared only in `impl_darwin.go` and `impl_linux.go`, and an unconstrained `common.go` with `func Use(p Platform)`
- **WHEN** `common.go` is parsed
- **THEN** `Use` has no `parameter` edge

### Requirement: Go symbols record their string literals and struct tags

The Go parser SHALL record on each function, method, type, `var` and `const` entity the string literals of its own
declaration, field tags excluded, and on a struct type each field tag key as `key:"name"` with options cut, skipping
`-` and empty names. Values SHALL be deduplicated after normalization, then bounded once in source order to 1-200
bytes and 64 per symbol, outside every text suffix. A multi-name `var` or `const` name SHALL take only its own
initializer. No entity ID SHALL change.

#### Scenario: A function's literals are recorded once each

- **GIVEN** a function body using `"a.b"` twice and the raw string `` `c d` ``
- **WHEN** the file is parsed
- **THEN** the function records exactly `a.b` and `c d`

#### Scenario: Long and excess literals are left out

- **GIVEN** a function with a 201-byte literal and 70 distinct short literals
- **WHEN** the file is parsed
- **THEN** it records the first 64 short literals in source order and not the 201-byte one

#### Scenario: Struct tags are recorded per key, never raw

- **GIVEN** a struct field tagged `json:"index_interval,omitempty" schema:"type:string"` and another tagged `json:"-"`
- **WHEN** the file is parsed
- **THEN** the struct records exactly `json:"index_interval"` and `schema:"type:string"`
- **AND** neither the raw composite tag nor `json:"-"` is recorded

#### Scenario: Each name keeps its own initializer

- **GIVEN** `var a, b = "x", "y"`
- **WHEN** the file is parsed
- **THEN** `a` records `x` only and `b` records `y` only

#### Scenario: A method's literals stay on the method

- **GIVEN** method `(T) M` using `"m"` and type `T` holding no literal
- **WHEN** the file is parsed
- **THEN** `M` records `m` and `T` records nothing

### Requirement: A Java signature or field type binds to the nearest scope or to nothing

A Java type and each method, constructor or field it declares SHALL be an entity it contains. A bare field, parameter
or return type SHALL bind the first type so named from the declaring type outward: each enclosing type's own
member type, else its nearest ancestors' visible one; then the file's top-level types. Two ancestors declaring it at
one depth, or an unreadable one first, SHALL give no edge. A built-in name binds alike; a miss, or a farther match a
nearer one may hide, proves nothing.

#### Scenario: A nested enum used in its own class binds
- **GIVEN** a file whose only top-level type is `class Job { enum Status { NEW } Status status; Status next(Status s) { return s; } }`
- **WHEN** it is parsed
- **THEN** `status` references `Job.Status`, and `next` has a `parameter` and a `returns` edge to it

#### Scenario: A nested type wins over a top-level namesake
- **GIVEN** `class Config {}` beside `class Server { static class Config {} Config cfg; class Inner { Config deep(Config c) { return c; } } }`
- **WHEN** the file is parsed
- **THEN** `cfg` and `deep` bind to `Server.Config` and nothing binds to the top-level `Config`

#### Scenario: An inherited member type binds across files
- **GIVEN** `Base.java` with `public class Base { public static class Node {} }`, and `Sub.java` with `class Node {}` and `public class Sub extends Base { Node get() { return null; } }`
- **WHEN** `Sub.java` is parsed
- **THEN** `get` returns `Base.Node`, by the ID built against `Base.java`

#### Scenario: A private member type is not inherited
- **GIVEN** the same files with `Node` declared `private` in `Base`
- **WHEN** `Sub.java` is parsed
- **THEN** `get` returns the top-level `Node` of `Sub.java`

#### Scenario: A nested record is an entity and binds over a top-level namesake
- **GIVEN** `class Line {}` beside `class Order { record Line(int n) {} Line first; }`
- **WHEN** the file is parsed
- **THEN** `Order` contains the entity `Order.Line`, `first` references it, and nothing references the top-level `Line`

#### Scenario: A type nested in an interface is an entity and is inherited
- **GIVEN** `Codec.java` with `public interface Codec { enum Kind { JSON } }`, and `Json.java` with `class Json implements Codec { Kind kind; }`
- **WHEN** both files are parsed
- **THEN** `Codec` contains the public entity `Codec.Kind`, and `kind` references it by the ID built against `Codec.java`

#### Scenario: An annotation is an interface entity, nested or not
- **GIVEN** `@interface Info { @interface Field { enum Type { A } } }` as a file's only top-level type
- **WHEN** the file is parsed
- **THEN** the file contains the interface `Info`, `Info` contains the interface `Info.Field`, and that contains the enum `Info.Field.Type`

#### Scenario: A name inherited from a class and an interface gives no edge
- **GIVEN** `class P { static class Kind {} }`, `interface Q { class Kind {} }` and `class Both extends P implements Q { Kind k; }`
- **WHEN** the file is parsed
- **THEN** `k` has no `references` edge to an entity

#### Scenario: An unreadable ancestor gives no edge
- **GIVEN** `class Node {}` beside `class Sub extends com.vendor.Base { enum Kind { A } Node node; Kind kind; }`, with `com.vendor.Base` outside the source root
- **WHEN** the file is parsed
- **THEN** `node` has no `references` edge to an entity, and `kind` references `Sub.Kind`

#### Scenario: A basic Java ancestor does not remove edges
- **GIVEN** `class Version implements Comparable<Version> { Version parent; }` and no in-tree `Comparable`
- **WHEN** the file is parsed
- **THEN** `parent` references `Version`

#### Scenario: What a record, enum, interface or annotation declares is an entity
- **GIVEN** `enum Status { NEW; private int n; Status() {} boolean open() { return true; } static class Map {} }`, `record Point(int x) { Point {} static int ZERO = 0; int twice() { return 2 * x; } }`, `interface Limits { int MAX = 10, MIN = 1; }` and `@interface Tag { String value(); }`
- **WHEN** the file is parsed
- **THEN** `Status` contains `n`, its constructor, `open` and `Map`; `Point` contains its constructor, `ZERO` and `twice`; `Limits` contains the public fields `MAX` and `MIN`; `Tag` contains the method `value`; and no entity exists for `NEW`, `Point.x()` or `Status.values()`

#### Scenario: A package type named like a java.lang type wins over it

- **GIVEN** `model/Boolean.java` with `public interface Boolean {}`, `model/Sink.java` with `public class Sink { public void put(Boolean value) {} }`, and `app/Child.java` with `public class Child extends model.Sink { public void put(Boolean value) {} public void go(model.Boolean value) { put(value); } }`
- **WHEN** they are parsed
- **THEN** `go` has no `calls` edge to `Child.put`, and a call on a `Boolean` receiver in package `model` binds `model/Boolean.java`'s interface

#### Scenario: A built-in name an unread ancestor could supply proves nothing

- **GIVEN** `app/Logger.java` with `public class Logger { public void log(Error e) {} }`, and `app/Screen.java` with `class Screen extends ext.Framework { static class Kid extends Logger { public void log(Error e) {} void go(java.lang.Error e) { log(e); } } }`, where `ext.Framework` is outside the tree
- **WHEN** they are parsed
- **THEN** `Kid.go` has no `calls` edge to `Kid.log`

#### Scenario: A built-in name another module's same package declares proves nothing

- **GIVEN** `model/Error.java` and `app/Logger.java` in the main source root of a module at `core/` or at `services/billing/core/`, `Logger` declaring `public class Logger { public void log(Error e) {} }`, and `other/src/main/java/model/Hub2.java` with `class Hub2 extends app.Logger { public void log(Error e) {} void go(java.lang.Error e) { log(e); } }`
- **WHEN** they are parsed
- **THEN** `Hub2.go` has no `calls` edge to `Hub2.log`

#### Scenario: A built-in name a nearer unread ancestor could supply does not bind a same-directory type

- **GIVEN** `app/Error.java` with `public class Error { public void report() {} }`, and `app/Screen.java` with `class Screen extends ext.Framework { void go(Error e) { e.report(); } }`, where `ext.Framework` is outside the tree and declares `public static class Error { public void report() {} }`
- **WHEN** they are parsed
- **THEN** `go` has no `calls` edge to `app/Error.java`'s `report`, and without `extends ext.Framework` it has one

### Requirement: A Python annotation binds only a name its module binds once

A Python parameter, return or module-variable annotation that is a bare name SHALL give an edge only when the module
binds that name exactly once and no enclosing class body binds it, for eager and postponed annotations alike. A star
import SHALL NOT count as binding a name. A base-class name bound more than once SHALL take its latest binding before
the class statement: an unconditional import or class binds, and anything else gives no edge.

#### Scenario: A class reusing an imported name
- **GIVEN** `from .base import Client`, then `class Client(Client)`, then `def wrap(x: Client) -> Client`, then `class Sub(Client)`
- **WHEN** the module is parsed, with or without `from __future__ import annotations`
- **THEN** the class extends `base.Client`, `wrap` has no `parameter` or `returns` edge, and `Sub` extends the module's own `Client`

#### Scenario: A reassigned import
- **GIVEN** `from .base import Other`, then `Other = int`, then `def alias(x: Other) -> Other`
- **WHEN** the module is parsed
- **THEN** `alias` has no `parameter` or `returns` edge to an entity

#### Scenario: A class-body name
- **GIVEN** a module-level `class Config` beside `class Server` whose body declares `class Config` and `def copy(self, c: Config) -> Config`
- **WHEN** the module is parsed
- **THEN** `copy` has no `parameter` or `returns` edge to an entity

#### Scenario: A name bound once still binds
- **GIVEN** `from .base import Client` and `from .extra import *`, then `def use(x: Client) -> Client`
- **WHEN** the module is parsed
- **THEN** `use` has both edges to `base.Client`

### Requirement: A Java parent type binds as Java resolves its name

Java parents SHALL link to proved in-tree types. Search enclosing members innermost first, then file, imports,
package. For an imported nested type or the first type of a dotted name, stop if a nearer binding is possible,
including via an unread ancestor. Never retry uncertainty as a package. A first segment binding no type is a
package: bind the in-tree outer type it names. Resolve later members strictly. Other bare names, except built-in ones,
skip unread ancestors. Doubt SHALL give no edge.

#### Scenario: A Java interface extends several interfaces
- **GIVEN** `A.java` with `interface A extends B, Repo<String> {}`, and `B.java` and `Repo.java` in the same package
- **WHEN** `A.java` is parsed
- **THEN** `A` has an `extends` edge to `B` and one to `Repo`, by the IDs built against their own files

#### Scenario: A Java parent nested beside its subtype
- **GIVEN** `Node.java` with `class Node {}`, and `Tree.java` with `class Tree { static class Node {} static class Leaf extends Node {} }`, in one package
- **WHEN** `Tree.java` is parsed
- **THEN** `Tree.Leaf` extends `Tree.Node`, not the `Node` of `Node.java`

#### Scenario: A Java parent written through its outer type
- **GIVEN** `Outer.java` with `class Outer { static class Inner {} }`, `Inner.java` with `class Inner {}`, and `Sub.java` with `class Sub extends Outer.Inner {}`, in one package
- **WHEN** `Sub.java` is parsed
- **THEN** `Sub` extends `Outer.Inner`, by the ID built against `Outer.java`, not the `Inner` of `Inner.java`

#### Scenario: A Java parent written through an outer type that inherits it
- **GIVEN** `Base.java` with `class Base { static class Inner {} }`, `Outer.java` with `class Outer extends Base {}`, and `Sub.java` with `class Sub extends Outer.Inner {}`, in one package
- **WHEN** `Sub.java` is parsed
- **THEN** `Sub` extends `Base.Inner`, by the ID built against `Base.java`

#### Scenario: A Java dotted parent whose first segment an unread ancestor could supply
- **GIVEN** `app/Options.java` with `class Options { static class Builder {} }`, and `app/Screen.java` with `class Screen extends lib.Framework { static class Custom extends Options.Builder {} }`, where `lib.Framework` is outside the tree
- **WHEN** `Screen.java` is parsed
- **THEN** `Screen.Custom` has no edge to `app/Options.java`'s `Builder`

#### Scenario: A Java member inherited from outside keeps a marker only for an external outer
- **GIVEN** `JdkMap.java` with `abstract class JdkMap extends java.util.AbstractMap<String, String> {}`, and parents written `JdkMap.Entry<String, String>` and `java.util.Map.Entry<String, String>`
- **WHEN** they are parsed
- **THEN** `JdkMap.Entry` gives no edge and no marker, and the external outer keeps its `external:` marker

#### Scenario: A Java bare parent imported as a nested member type
- **GIVEN** `lib/Events.java` with `public class Events { public interface Listener { void changed(); } }`, `app/Listener.java` with `interface Listener {}`, and `app/Subscriber.java` with `import lib.Events.Listener;` and `interface Subscriber extends Listener { default void notifyChange() { changed(); } }`
- **WHEN** `Subscriber.java` is parsed
- **THEN** `Subscriber` extends `Events.Listener`, by the ID built against `lib/Events.java`, and `notifyChange` calls `Listener.changed`

#### Scenario: A Java nested type written by its full name
- **GIVEN** `lib/Bus.java` with `public interface Bus { class Event {} void put(Event event); }`, and `lib/Stream.java` with `public interface Stream extends Bus { @Override void put(lib.Bus.Event event); default void forward(lib.Bus.Event e) { put(e); } }`, and `lib/Sub.java` with `class Sub extends lib.Bus.Event {}`
- **WHEN** they are parsed
- **THEN** `Sub` extends `Bus.Event`, by the ID built against `lib/Bus.java`, and `forward` calls `Stream.put`

#### Scenario: A Java parent named like a java.lang type in its own package

- **GIVEN** `model/Error.java` with `public class Error {}` and `model/Failure.java` with `class Failure extends Error {}`, and `app/Failure2.java` with `class Failure2 extends Error {}`
- **WHEN** they are parsed
- **THEN** `Failure` extends `model/Error.java`'s `Error` with no `builtin:` marker, and `Failure2` keeps `builtin:Error`

### Requirement: TypeScript, JavaScript and Svelte symbols record their string literals

The TS/JS and Svelte script parsers SHALL record on each declaration entity the decoded string and template
literal values of its own source, a class excluding its methods' bodies, and each static part of a template with
substitutions as its own value. Top-level statements other than declarations and imports SHALL be recorded on the
file entity, in Svelte on the component. Values SHALL be bounded as Go's are, outside every text suffix, and no
entity ID SHALL change.

#### Scenario: A constant holds its route

- **GIVEN** `export const TRIPLES_ENDPOINT = "/graph/triples"` in a `.ts` file
- **WHEN** the file is parsed
- **THEN** `TRIPLES_ENDPOINT` records exactly `/graph/triples`

#### Scenario: A template records its static parts

- **GIVEN** a function returning `` `${base}/flowbuilder/flows` `` and another returning `` `plain\n` ``
- **WHEN** the file is parsed
- **THEN** the first records `/flowbuilder/flows` and the second records `plain` followed by a newline

#### Scenario: A method's literals stay on the method

- **GIVEN** class `Api` with field `base = "/api"` and method `load()` using `'/runs'`
- **WHEN** the file is parsed
- **THEN** `Api` records `/api` only and `load` records `/runs` only

#### Scenario: Each destructured binding holds its own default

- **GIVEN** a Svelte script with `let { endpoint = "/runs", title = "Runs" } = $props()`
- **WHEN** the file is parsed
- **THEN** `endpoint` records `/runs` and not `Runs`
- **AND** `title` records `Runs` and not `/runs`

#### Scenario: Top-level script statements go to the component

- **GIVEN** a Svelte component whose script calls `onMount(() => fetch("/x"))` at its top level and imports `"./y"`
- **WHEN** the file is parsed
- **THEN** the component records `/x` and no entity records `./y`

