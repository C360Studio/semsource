## ADDED Requirements

### Requirement: Rust dependents disclose what the index omits

Each paged Rust seed's `dependents` SHALL carry `"complete": false` and a `note` ending with its kind's text, on healthy
and incomplete reads. The function text SHALL serve functions and methods, the type text structs, enums, traits and type
aliases, and the last text every other kind.

#### Scenario: The function text

- **THEN** it reads "This index links a Rust function only to calls whose path names it: f(), module::f(), Type::f(),
  Self::f(), and self.m() on a method of the type itself. It never links a call on any other value, a trait method, a
  function used as a value, a call inside a macro other than the standard assertion and printing macros, or a call from
  another repository (#800). On a type with type parameters it also omits a method whose name another impl block or a
  trait may give (#822)."

#### Scenario: The type text

- **THEN** it reads "This index links a Rust type or trait only to its impl blocks. It never links a derive, a field,
  parameter or return type, a supertrait, a use inside a body, or a use from another repository (#800)."

#### Scenario: The text for every other kind

- **THEN** it reads "This index links no use of this kind of Rust symbol (#800)."

#### Scenario: A method called only on values

- **GIVEN** `semembed` indexed, where `next_wave` is called only as `queue.next_wave()`
- **WHEN** `code_impact` resolves `next_wave`
- **THEN** its dependents list no caller, carry `"complete": false`, and the note holds the function text

#### Scenario: A struct

- **GIVEN** `semembed` indexed, where `InferenceQueue` has one impl block and is the type of two fields
- **WHEN** `code_impact` resolves `InferenceQueue`
- **THEN** its dependents list the impl block, carry `"complete": false`, and the note holds the type text

#### Scenario: A failed read keeps the note

- **WHEN** the neighbors read of a Rust seed fails
- **THEN** its dependents carry `"complete": false` and a note ending with its kind's text
