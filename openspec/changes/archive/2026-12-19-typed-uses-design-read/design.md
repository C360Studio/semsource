# Design

Architect read for #717 at `74c7a30`: provider `claude`, model `claude-fable-5-2`, effort `high`. Code was read, not
run: no stack, image or build ran (the host was running #680's benchmark). Go figures are #712's measurements. Sizes
are public registry figures read on 2026-12-19. Every other cost is marked "estimate" and has not been measured.

## Context
**The Go baseline (#712).** The checker runs in process, for Go routes only (`processor/ast-source/typecheck.go:27-49`).
Every checked edge was one gopls reports, at 1.1-2.4 s per repository warm and 7-22 s cold
(`scripts/scorecard/results/SUMMARY-712-go-uses-trial.md:3`, `:24`, `:40`). The image grew from 77.6 to 708 MB,
`phase: ready` moved from 82 to 144 s, the container grew 2.49 GB while seeding and one run stopped at the 8 GiB disk
floor (`:63-70`). Offline, each package falls back to hand edges (`:72-73`; `Dockerfile:35-38`).

**What a checker would cost per language.** Each is a separate program beside the Go binary, not a library call.

| Language | Checker | Adds to the image (compressed base) | Needs at ingest | Seed time and offline |
| --- | --- | --- | --- | --- |
| Go (measured) | `go/packages`, in process | `golang:1.26-alpine` 71.7 MB; 708 MB on disk | the `go` command, module downloads | +62 s to ready, 2.49 GB of caches; falls back per package |
| TypeScript, Svelte | `scip-typescript` 0.6.2 on Node (depends on `typescript` 6, `svelte`, `svelte2tsx`); TypeScript 7 ships a native binary (30.7 MB unpacked), not checked here for reporting uses | `node:22-alpine` 61.5 MB plus packages; estimate 100-150 MB on disk | `tsconfig`; `npm ci` for dependency types (network) | estimate: tens of seconds per project; in-repository names resolve without `node_modules`, dependency-typed values do not |
| Rust | `rust-analyzer scip` (16.1 MB gzipped) | cargo and the standard library sources: `rust:1-alpine` 354.2 MB, five times Go's base | `cargo metadata`, crate sources, build scripts and procedural macros unless disabled | estimate: minutes and gigabytes of memory on a mid-size workspace; no crate graph offline |
| Java | `scip-java` or `javac` | a JDK (the JRE alone is 76.7 MB) plus Gradle or Maven | the project's own build must resolve and compile | estimate: the build's time; nothing offline |
| Python | `scip-python` on Node (`pyright`, 19.5 MB unpacked) | Node | a virtualenv for dependency types | estimate only; Python is not a v1 commitment (`ROADMAP.md:74`) |

**Where the hand resolvers stand.**
- TypeScript, JavaScript, Svelte: bare-name, namespace, default-import and `this.` calls through relative imports and
  path aliases; a call on a value (`obj.method()`), a chain and a barrel past one hop give nothing
  (`source/ast/ts/calls.go:13-21`; `source/ast/ts/imports.go:264-270`). Parameter and return types bind in one file
  only (`imports.go:209-230`). Types are inferred, so a receiver's type is not written where the call is.
- Java: types are declared, so the hand resolver already reads receivers from fields, parameters and locals, walks
  ancestors and picks overloads (`openspec/specs/code-call-graph/spec.md:130`, `:189`, `:392`). Field, parameter and
  return types bind only to a top-level type of the same file (`source/ast/java/imports.go:109-126`).
- Rust: no parser (`ROADMAP.md:74`). The pinned tree-sitter module already carries a Rust grammar (`go.mod:16`).
- No language but Go has a coverage row (`processor/code-context/dependents.go:343-353`), so every other seed answers
  `complete: false` with no note saying what to expect.

**What questions have asked.** semteams holds 353 TypeScript and 101 Svelte files. The two Go-to-TypeScript inventory
questions missed only on string literals (#796, PR #792), and path aliases closed the one earlier TypeScript miss
(`scripts/scorecard/results/SUMMARY-704-ts-path-aliases.md:22-23`): no keyed question has failed for want of types.
OSH has no relationship or inventory question yet (`ROADMAP.md:72`, #680). No Rust repository is keyed; C360's public
Rust code includes `semembed`. semteams' UI imports no other C360 TypeScript package (`ui/package.json` at `6d329c7f9410`).

**The seven binding cases (#717 comment 7677482121).** All are bare type names.
- Java: the binder is given no scope and knows only top-level kinds (`java/imports.go:53`, `:120-125`), so a nested or
  inherited member type never binds. An edge is wrong only when the same file also declares a top-level type of that
  name (cases 2-4), so each case needs two or three top-level types in one file. Field types take the same path
  (`source/ast/java/parser.go:564`) and `references` is walked today, so case 2's field edge is live on `main`.
- Python: the import map is read before the local class, whatever the order (`source/ast/python/parser.go:954-963`):
  cases 1, 5 and 7. Nested classes are not entities: case 6. Annotated attributes take the same path (`:677`).
- Receivers bind no name: Java and Python set the enclosing class's own ID (`java/parser.go:496`;
  `python/parser.go:388`). On OSH core 18,081 of 18,458 new entries are `receiver_of`, 103 `parameter_of` and 274
  `returned_by`; on httpx 393 of 541 (PR #691 comment 7671449094). All three roles are dropped for every language but
  Go (`processor/code-context/signature_filter.go:31-36`, `:46-64`).

## Goals / Non-Goals
Goal: answer #717's three questions and put each choice to the owner. Non-goals: code, runs, the Go index, #715,
SemEngine changes (none needed). TypeScript's parameter and return roles stay dropped: this read did not audit them.

## Decisions
### D1 TypeScript and Svelte: where code-structure edges come from
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | The hand resolver stays the provider. Its gaps close one measured miss at a time, as #704 did, and D6's note says what it never links. A checker trial is filed in Backlog with its trigger: a keyed question missed because a call or use needs an inferred type | Smallest: image and seed unchanged. Callers through a typed value stay unlinked, so a method's `code_impact` list is partial and says so. Who hits it: an agent asking who calls a TypeScript class method. The fix is option B | nothing |
| B | A checked index at ingest now, as for Go: an indexer subprocess per project, its uses folded onto the hand pass's entities, the checker authoritative per checked file, hand edges as the fallback | Node and the indexer in the one image, `npm ci` at ingest or dependency-typed uses lost, Svelte through `svelte2tsx`, a reseed, and a trial of #712's shape first | a default image with no JavaScript runtime, unless a second image ships |
| C | Read an index file (SCIP) that the adopter or an optional sidecar produces; one reader serves every language (#709 D3 B) | Image unchanged. A watch edit outdates the file, so a staleness guard is needed or a stale edge is a wrong edge | fresh answers under watch |
| Adopter seam | A: nothing to do, lists stay partial. B: network or a package cache at ingest. C: an index path per source | | |
### D2 Rust
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | #681 as filed: a tree-sitter parser in the family pattern, with call edges only where the path names the callee (`module::f()`, `Type::f()`, `Self::f()`, `self.m()` on an inherent method). A call on a value and a trait method give nothing, and D6's note says so. #681's resolved and unresolved call counts, taken on `semembed`, are the evidence for or against a later `rust-analyzer` trial | One parser (TypeScript's is 2,691 lines, Java's 2,355); image unchanged | nothing |
| B | `rust-analyzer` at ingest from the start; the parser mints entities only | The Rust toolchain in the image, crate downloads, build scripts, memory on the mini; a trial first | the small image |
| C | Entities only, no call edges | Cheapest; fails #681's Definition of Done | nothing |
| Adopter seam | Under A a Rust source needs nothing but `rust` in `languages` | | |
### D3 Java and Python: do they follow?
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | No checker for either, for a different reason than TypeScript: Java's declared types let the hand resolver reach most calls, and a Java checker needs the project's build to run. Python stays outside v1. #680's baseline misses decide whether Java gets a trial | None now | nothing |
| B | A Java checker trial now, before #680 reports | A JDK and a build tool in the image and a build per seed, with no keyed miss to justify it | the small image |
| C | Both languages follow D1 B | Largest; Python has no proving corpus | the small image |
### D4 Java and Python signature and field binding (the seven cases)
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended): the nearest scope, else nothing** | Java: for a bare field, parameter or return type, walk from the declaring type outward; at each level take that type's own member type, else one its ancestors declare, found by the existing walk over cached file members (`source/ast/java/calls.go:226`, `:422`; `parser.go:52`). The first match binds to its scoped ID; an ancestor that cannot be read gives no edge; with every level read and no match, the same-file top-level type binds as today. Python: an annotation's bare name binds only when the module binds it once; a name bound again, or bound in an enclosing class body, gives no edge, for eager and postponed annotations alike (Python 3.14 postpones all of them). A base list keeps source order. Then Java and Python leave the Go-only rule and all three roles are walked | Two parsers, a `code-reference-resolution` delta, a reseed. Cases 2-4 bind right and nested Java types bind for the first time. Cases 5 and 6 rightly get no edge. Cases 1 and 7 get none where a right one exists. Who hits it: a Python module that subclasses an import under the same name | nothing |
| B: receivers only | Walk `receiver_of` for Java and Python now, since it binds no name; leave the rest dropped | Smallest; gains 98% of Java's and 73% of Python's new entries. The wrong field edges stay live | nothing |
| C: bind every case right | As A, and emulate Python's module bindings in source order and by annotation mode | Judge rulings 2 and 3 on PR #719 each found a further case; open-ended | nothing |
| D | Leave all three roles dropped | None; the wrong field edges stay live | nothing |
| Adopter seam (A) | Three roles appear on Java and Python seeds and counts rise; a store not reseeded keeps the old wrong edges and now walks them | | |
### D5 Cross-repository calls for Java and TypeScript (#682)
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | Java ports Go's peer view by hand: each path publishes its admitted types and methods by fully qualified name (`source/ast/golang/peers.go:15-23`; `processor/ast-source/peers.go:15-20`), and an import that leaves the tree (`java/imports.go:145`) consults it. Unresolved stays unlinked. TypeScript's half moves to Backlog until a corpus holds a TypeScript package another repository imports | One language's view and lookup. Who hits the TypeScript gap: nobody in the corpus today | nothing |
| B | Both as filed | TypeScript needs a view by package name, entry points (often built output a checkout lacks) and barrel following, with no case to prove it on | nothing |
| C | Wait for checkers | A checker resolves a dependency to its published artifact, not the other repository's source, so the name-keyed view is needed either way | nothing |
### D6 What a non-Go answer says
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | A coverage row per language and kind whose note names what is never linked and names the Backlog trial issue. No row says the list is whole | Rows, tests and a `fusion-gateway` delta; no reseed | nothing |
| B | Leave `complete: false` bare | None. An agent cannot tell a short list from a missing mechanism | nothing |
### The issue map (question 3)
| Issue | Under the recommended options |
| --- | --- |
| #681 | left as filed (D2 A), with `semembed` named as its real repository and a D6 row; reshapes under D2 B |
| #682 | reshapes (D5 A): Java by qualified name; the TypeScript half becomes a Backlog issue with its trigger |
| #704 | already merged (PR #726); nothing absorbed. Its promised coverage row lands with D6 |
| #796 | left as filed. Literals are syntactic and the store is language-neutral (`source/ast/literals.go:59-61`); only the Go parser fills it (`source/ast/golang/parser.go:292-333`). Its two open points stay with its own change |
| new | D4 (binding, one issue), D6 (notes, one issue), and one Backlog trial issue per language naming its trigger |

## Risks / Trade-offs
- Criterion 6 then rests on hand resolvers for four languages. A keyed question may expose a gap; that is the trigger.
- D4 A drops same-file Java edges from any class with an out-of-tree ancestor, such as a JDK interface. The whole
  same-file signature surface on OSH core is 377 entries (103 and 274 above); fields were not counted.
- Still to measure: Rust resolved against unresolved calls on `semembed` (#681); the share of TypeScript call sites
  that are calls on a value, on semteams (a parse count, no stack); #680's Java misses; and, only if a trial is
  triggered, image, seed, memory and offline in #712's report shape on the mini.

## Migration Plan
D4 and D6 are independent of #681, #682 and #796. D4 needs a reseed and rewrites no ID. Nothing changes the image.

## Open Questions
Each of D1-D6 needs the owner's ruling. Recommended: D1 A, D2 A, D3 A, D4 A, D5 A, D6 A. D1 A, D4 A and D5 A each
leave a case unlinked and say so, where another option would link it: that choice is the owner's.
