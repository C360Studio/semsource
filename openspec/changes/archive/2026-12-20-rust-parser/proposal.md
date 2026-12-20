# Rust sources become code entities, with call links where the path names the function

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:65cb43027a0a

Track: design (a new capability, and Requirements in `code-call-graph` and `fusion-gateway`). Implements #681. The
shape is settled: the owner approved D2 A of #717 ("#717: approve sha256:405b09886b21"): a parser in the family
pattern, a link only where the path names the function, no Rust toolchain in the image. This change asks only for the
choices that shape left open.

## Why

Rust is one of the v1 languages and the only one SemSource cannot read. A source that declares it is refused today.

## What Changes

- A code source accepts `rust`. Functions, methods, structs, enums, unions, traits, impl blocks, modules, constants,
  statics and type aliases become entities.
- A call links when its path names the function: `f()`, `module::f()`, `Type::f()`, `Self::f()`, and `self.m()` on a
  method of the type itself. Anything uncertain gets no link. On a type with type parameters that leaves out some calls
  a reader could settle, such as `Buffer::<u8>::new()` beside a `new` on `Buffer<u16>` (#822).
- Every Rust answer about dependents says it is partial, what is never linked, and that #800 tracks the gap.
- Nothing changes for other languages, except that one kind of build folder is skipped (below). No reseed.

Measured on `semembed` at `ac52a62` with the pinned grammar: no syntax errors. 40 calls reach its own functions: 25
would link, 4 sit inside assertion macros and link under the macro choice below, and 11 are calls on a value, which the
approved shape leaves out. Those 11 are the first evidence for #800.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Names for Rust things.** When an agent finds a trait, an impl block or a module, the answer calls it that. We recommend three new kinds; reusing "interface" and "type" adds none but mislabels them, and changing later means a reseed.
- **Calls between packages of one repository.** When a program calls its own library, or one workspace package calls another, the call links. We recommend this, because it is how most larger Rust repositories are laid out. Leaving it out is smaller, and the note would say so.
- **Calls written inside common macros.** When a test asserts on a function's result, or a message prints one, the call links. We recommend reading the arguments of the standard assertion and printing macros, without expanding anything. Otherwise most test callers are missing and the note says so.
- **Types and their impl blocks.** When an agent asks what depends on a struct or trait, it sees the impl blocks for it. We recommend this; without it every Rust type answers with no dependents at all.
- **Where a type or function is merely mentioned.** A field, parameter or return type, and a function handed over as a value (how web routes name their handlers), get no link, and the note says so. We recommend this limit for now. Who hits it: anyone asking what uses a struct or a route handler. Linking them here is a larger change.
- **Tests inside a source file.** Rust keeps unit tests beside the code they test. We recommend marking them as tests, so they rank below the code and show as tests. Otherwise they look like production callers.
- **Build output.** After a local build, Cargo's output folder holds generated and copied source. We recommend skipping a folder carrying Cargo's own marker, for every code source. Otherwise each user must exclude it by hand.
- **A second repository for the count.** `semembed` is one source file, so it cannot show that links between files and packages are right. We recommend also counting on a public copy of `ripgrep`, read-only and pinned. Otherwise only our own test files cover that.
- **Two operators on one type (new since the first approval, D9).** A generic vector often has two multiplications, by a number and by another vector. The rule approved first gives both one name, and one is silently lost. We recommend keeping them apart, with a name that also survives reformatting. Otherwise the loss stays, and fixing it after a release means a reseed.
- **Methods of generic types (new since the last approval, D10).** When a type takes type parameters, a call to its method links only if no other block of the type has a method of that name and no trait may give it one. Otherwise there is no link, and the note says so. The owner chose this on 2026-12-20: "#681: A, no link when uncertain". Who hits it: anyone asking who calls `new` or `reset` on such a type. It gives up 13 of 4,123 links on `ripgrep` and none on `semembed`; #822 holds them.

## Non-goals

- Calls on a value and trait methods (#800, settled by #717); comparing type arguments to pick a method (#822); a Rust toolchain; macro expansion.
- Links into another repository (#682); struct fields, enum variants and macro definitions as entities.

## Consumers

SemTeams and SemDragon agents, through `code_search`, `code_context` and `code_impact`.
