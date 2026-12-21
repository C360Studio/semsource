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

## ADDED Requirements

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
