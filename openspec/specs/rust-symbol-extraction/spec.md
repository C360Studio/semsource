# rust-symbol-extraction Specification

## Purpose
Say which Rust declarations become code entities, how their IDs stay apart and stable, which of them count as test
code, and what an impl block links to. Call links are in `code-call-graph`.
## Requirements
### Requirement: Rust sources contribute code symbols

An `ast` source SHALL accept `rust` in `languages` and parse `.rs` files into entities with the domain `rust`: free
functions and methods, structs and unions, enums, traits, impl blocks, inline modules, constants, statics and type
aliases. Traits, impl blocks and inline modules SHALL have the kinds `trait`, `impl` and `module`. Items declared
inside a function body SHALL NOT become entities. No Rust toolchain SHALL be needed, and no macro is expanded.

#### Scenario: Each construct becomes an entity

- **GIVEN** a file `src/q.rs` declaring `pub struct Queue`, `enum Kind`, `trait Drain { fn drain(&self); }`,
  `impl Queue { pub fn new() -> Self { .. } }`, `impl Drain for Queue { fn drain(&self) {} }`, `mod inner { fn f() {} }`,
  `const N: usize = 1;` and `type Alias = Queue;`
- **WHEN** it is parsed
- **THEN** there is one entity for each, plus methods `new`, the trait's `drain` and the impl's `drain`, and function `f`
- **AND** each method is contained by its trait or impl block, and `f` by `inner`

#### Scenario: A syntax error leaves the other items

- **WHEN** one function body holds syntax the grammar does not know
- **THEN** the file's other items are still entities

### Requirement: Rust entity IDs separate what Rust separates

A Rust item's ID SHALL derive from its file path, the inline modules around it, its self type and, in a trait impl, the
trait. Their type arguments SHALL take part, with the impl's own parameters and lifetimes written `_` and layout
ignored; a self type SHALL drop arguments that are only those. All inherent impl blocks of one type in one file and module,
and `#[cfg]` twins in one file, SHALL fold into one entity.

#### Scenario: Two traits with one method name

- **WHEN** a file holds `impl Display for P { fn fmt(..) }` and `impl Debug for P { fn fmt(..) }`
- **THEN** there are two `fmt` methods with distinct IDs

#### Scenario: One trait with two arguments

- **WHEN** a file holds `impl From<A> for P` and `impl From<B> for P`
- **THEN** the two impl blocks and their two `from` methods have distinct IDs

#### Scenario: A trait argument beside the trait's default

- **WHEN** a file holds `impl<T> Mul<T> for V<T> { fn mul(..) }` and `impl<T> Mul for V<T> { fn mul(..) }`
- **THEN** the two impl blocks and their two `mul` methods have distinct IDs

#### Scenario: An impl is reformatted or its parameter renamed

- **WHEN** `impl<T> From<(Vec<T>, A)> for P` becomes `impl<U> From<(Vec<U>, A,)> for P`
- **THEN** its ID and its methods' IDs do not change

#### Scenario: Split inherent blocks

- **WHEN** a file holds `impl<T> Foo<T> { fn a() {} }` and `impl<T> Foo<T> { fn b() {} }`
- **THEN** there is one impl entity containing both `a` and `b`

### Requirement: Rust test code is marked as test code

An item under `#[cfg(test)]` or `#[test]`, an item in a file reached only through such a module, and an item in a
crate's `tests/` directory SHALL carry the test marker.

#### Scenario: An inline test module

- **GIVEN** `src/main.rs` declares `fn plan()` and `#[cfg(test)] mod tests { #[test] fn plans() {} }`
- **WHEN** it is parsed
- **THEN** `tests` and `plans` carry the marker, and `plan` and the file do not

### Requirement: Cargo build output is not source

A code source SHALL skip a directory named `target` that holds `CACHEDIR.TAG`, when it walks, watches and resolves.

#### Scenario: A built checkout

- **WHEN** a checkout holds `target/CACHEDIR.TAG` and `target/debug/build/x/out/gen.rs`
- **THEN** no entity is produced for `gen.rs`, and no link points at it

#### Scenario: A module named target

- **WHEN** a crate holds `src/target/mod.rs` and no `CACHEDIR.TAG` there
- **THEN** its items are entities

### Requirement: Rust impl blocks link to their type and trait

An impl block SHALL carry a `references` edge to its self type and, in a trait impl, an `implements` edge to its trait,
each only when the name resolves to exactly one definition in the watch path. A derived trait gives no edge.

#### Scenario: A trait and its implementer

- **GIVEN** `src/a.rs` declares `pub trait Drain` and `src/b.rs` holds `use crate::a::Drain; struct Q; impl Drain for Q {}`
- **WHEN** both are indexed and `code_impact` resolves `Drain` and, separately, `Q`
- **THEN** each lists the impl block, under `implemented_by` and `referenced_by`

#### Scenario: A trait from another crate

- **WHEN** a file holds `impl std::fmt::Display for Q`
- **THEN** the block has a `references` edge to `Q` and no `implements` edge

