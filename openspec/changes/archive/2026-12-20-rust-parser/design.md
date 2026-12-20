# Design

Read at `66ee53d`: provider `claude`, model `claude-opus-5-5`, effort `medium`. No stack, image or build ran. Counts
come from a throwaway program over the pinned grammar and a hand read of `semembed` at `ac52a62`.

## Context
**What exists.**
- The pinned tree-sitter module carries a Rust grammar (`go.mod:16`). It parses `semembed` with no error node. Of
  eleven newer forms tried, three gave an error node (async closures, `&raw const`, `unsafe extern` with `safe fn`);
  in each the next item still parsed.
- A language is data in a few tables: `handler/ast/languages.go:27`, `:41`; `source/fusion/lens/code/code.go:59`;
  `source/vocabulary/entity_domains.go:6`; `cli/wizard_ast.go:28`; blank imports in `processor/ast-source/config.go`
  and `handler/ast/handler.go`. The wizard already detects `Cargo.toml` as `rust` (`cli/detect.go:50`) and then has no
  such option.
- `ResolveTypeRefs`, the hook C++ uses, runs only in the first seed (`processor/ast-source/component.go:659`), not on a
  watch edit or a sweep. Java and C resolve while parsing, from a cached index checked by file size and time
  (`source/ast/c/calls.go:155`).
- A parser can ask which directories and files the source publishes (`processor/ast-source/resolution.go:19`, `:93`).
- A sweep republishes a file whose `calls`, `implements` or `references` targets moved (`resolution.go:58`).
- The removed-symbol pass reads `contains` edges and paths and names no language (`processor/supersession`).
- Test marking looks at the path only (`source/ast/entities.go:285`, `source/ast/testpath.go:20`).
- The walk and the watcher skip configured names, hidden directories and nested repositories
  (`component.go:1191`, `source/ast/watcher.go:347`). `target` is not among them.
- Only Go has coverage rows (`processor/code-context/dependents.go:343`).

**The 40 calls on `semembed`.**

| Form | Reaching its own functions | Linked |
| --- | --- | --- |
| `f()` | 19 | 19 |
| `Type::f()` | 4 | 4 |
| `self.m()` | 2 | 2 |
| `f()` inside `assert!` | 4 | under D3 A |
| call on a value (`queue.next_wave()`) | 11 | never (#800) |

The grammar reports 456 calls outside macros, 36 of them in the table. The other 420 reach the standard library, other crates or tuple constructors (`Some`, `Ok`, `Json`).
Four functions are only handed to a router as values (D5). It has one file, one trait impl and no `Cargo` workspace.

**Approach, with no owner choice in it.**
- One parser, `source/ast/rust`. Names resolve while parsing, so a watch edit and a sweep behave as they do for Java.
- A cached model of each crate: its roots, the files its `mod` declarations reach (`x.rs`, `x/mod.rs`, `#[path]`), and
  per module its items, `use` bindings and inherent methods. It reads only directories and files the source publishes.
- A name is looked up as the compiler does: block locals, block items and `use`, the module's items and `use`, then
  glob imports, honouring visibility. A local that shadows a function stops the link.
- A link needs exactly one definition. Two (`#[cfg]` twins in different files, a file reached from two crate roots
  that disagree) give none. Twins in one file share one ID and fold (`source/ast/fold.go:17`).
- Methods of a type with type parameters follow D10. A type alias is followed. A trait method gives no link however it is written (`T::m()`, `<A as T>::m()`).
- **IDs.** Scope is the inline module chain, then the self type, then the trait for a trait impl. So `fmt` under
  `Display` and under `Debug` differ, and `from` under `From<A>` and `From<B>` differ. Type arguments count as
  D9 says. Two `impl Foo` blocks in one file are one entity holding both sets of methods.

## Goals / Non-Goals
Goal: the Definition of Done of #681, with zero wrong links. Non-goals are in `proposal.md`.

## Decisions
### D1 Kinds
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | `trait`, `impl` and `module` join the kinds; each gets an ontology class. `impl` is left out of semantic ranking, so a block never outranks its type | Three constants and three ontology rows. The kind is part of the ID | nothing |
| B | Trait as `interface`, impl and module as `type` | No new kind. An agent reads "type" for an impl block; a later fix is a reseed | honest kinds without a reseed |
### D2 Crates of one repository
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | Read `Cargo.toml` for the package and library name, target paths, and dependencies that carry a `path`, directly or through the workspace. A crate name then resolves inside the watch path | A TOML reader becomes a direct dependency (`BurntSushi/toml`). A registry dependency never links, even when a workspace crate has its name | nothing |
| B | `crate::`, `self::` and `super::` only | Smaller. Who hits it: any binary calling its own library, every `tests/` file, every workspace | nothing |
### D3 Calls in macro arguments
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | The arguments of `assert*`, `debug_assert*`, `print*`, `eprint*`, `format`, `write*`, `panic`, `todo`, `unreachable`, `dbg` and `vec` are parsed as expressions in the same scope. Any other macro, and arguments that do not parse, give nothing | One more parse per such macro. These macros evaluate their arguments as written, so nothing is expanded. A crate that defines its own macro of that name gets none | nothing |
| B | No call in any macro | None. Who hits it: anyone asking which tests cover a function; 4 of `semembed`'s 4 macro calls are test assertions | nothing |
### D4 Types and their impl blocks
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | An impl block `references` its type and `implements` its trait when each resolves in the repository | The lookup already exists for `Type::f()`. The role reads `referenced_by` for a type | nothing |
| B | `contains` only | None. Every struct, enum and trait lists no dependents | nothing |
### D5 Type mentions and functions as values
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | Neither is linked; the note says so and names #800 | None. Who hits it: anyone asking what uses a struct, or who serves a route; `semembed`'s four handlers list no dependents | nothing |
| B | Link both here | Field, parameter, return and body types, and bare function paths, each with its own role and shadowing cases; the signature roles also cross PR #806's filter | nothing |
### D6 Tests in a source file
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | An item under `#[cfg(test)]` or `#[test]`, a file reached only through such a module, and a crate's `tests/` directory carry the test marker | One field on the code entity, set by the Rust parser only | nothing |
| B | Path rule only | None. Five of `semembed`'s functions are tests and would show `test: false` | nothing |
### D7 Build output
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | The code walk, the lookup rule and the watcher skip a `target` directory holding `CACHEDIR.TAG`, which Cargo writes | One check in three places, for every language's code source. A real module directory named `target` has no such file and is kept | nothing |
| B | Document `"excludes": ["target"]` | None. A locally built checkout indexes generated and copied source and watches it. By name it also hides a real `target` module | nothing |
### D8 Evidence
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | Also count on `BurntSushi/ripgrep` (several crates) at a pinned commit, cloned to a scratch directory, with 30 links checked by hand | One read-only clone; nothing built or run | nothing |
| B | `semembed` and our fixtures only | None. No real code tests a link between files or crates | nothing |
### D9 Type arguments in an impl's ID (added after the 624f2bc1f155 approval; D1-D8 are unchanged)
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | A trait keeps its arguments, with the impl's own parameters and lifetimes written `_`: `Mul<_>` and `Mul` differ. Layout does not count. A self type still drops arguments that are only its own parameters | One function. Prototyped, not committed. Titles show `_` | nothing |
| B | Keep the approved sentence | None. Who hits it: generic maths types with `impl<T> Mul<T>` beside `impl<T> Mul`; the second impl and its calls are lost with no note | a fix without a reseed |
### D10 Methods of a type with type parameters (added after the 1916d5f692e6 approval; D1-D9 are unchanged)
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended; the owner's choice)** | `Type::f()`, `Self::f()` and `self.m()` link only to the one inherent method of that name, and only when no trait may give the type that name. Type arguments and bounds are never compared. A type without type parameters is certain: its own method always wins | Gives up 13 of 4,123 links on `ripgrep`, ten of them `self.m()` from a block with the method's own bounds, and 0 of 29 on `semembed`. #822 tracks them | nothing |
| B | Compare type arguments and bounds to pick the block | Each version tried linked a wrong method: bounds, defaulted parameters, `?Sized`. A correct one repeats part of the compiler's type checking | nothing |

**Adopter seam.** A Rust source needs `rust` in `languages`. Doing nothing changes nothing: Rust is never added to a source by itself.

## Risks / Trade-offs
- On a type with its own method `m` and a trait method `m` taking a different kind of `self`, the compiler can pick the trait's. The link goes to the type's own. Contrived, so accepted.
- Items a macro generates are not seen. A call to one gives no link.
- An edit to a called file reaches its callers at the next sweep, as for every language (`resolution.go:52`).
- `new` names many methods. A search for it is ambiguous, as a common method name is in any language today.
- D10 does not see a trait impl that a macro writes or that stands in a function body, nor a blanket impl of an outside crate other than the standard library.

## Migration Plan
Additive. No existing ID or edge changes. A checkout holding build output loses those files under D7 A.

## Open Questions
D10 needs the owner's approval in this text; D1-D9 were approved as A. Recommended: A for every one. D5 A and D10 A document a case users will reach instead of fixing it.
