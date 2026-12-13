## MODIFIED Requirements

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

## ADDED Requirements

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
