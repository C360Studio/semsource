# Design

Architect read for #709 at `c61b5f7`: provider `claude`, model `claude-fable-5-2`, effort `high`. Code was read, not
run: the step table's rows 3-7 are predictions, and what is said of `go/packages` and SCIP indexers comes from their
public documentation, a premise for the trial in task 2.1.

## Context
**Stored relationships (question 1).** Every parser is syntactic (`go/ast` for Go, tree-sitter for the rest),
resolves names by hand and drops an edge on any doubt (`openspec/specs/code-call-graph/spec.md:54`, `:380`). The lens
walks column two (`source/fusion/lens/code/code.go:99-117`); column three is emitted (`source/ast/entities.go:341-349`)
and read only to name a method's parent in doc links (`source/doclink/doclink.go:202`).

| Language | Walked for impact | Stored, never walked | Not stored |
| --- | --- | --- | --- |
| Go | `calls`, `implements`, `embeds`; `references` from struct fields, named types and declared `var`/`const` types (`source/ast/golang/parser.go:414`, `:451`, `:443`, `:447`, `:496`, `:521`) | `receiver`, `parameter`, `returns` (`:375`, `:392`, `:404`) | a use in a body other than a call's callee (`:571-575`); fields; string literals |
| Java | `calls`, `extends`, `implements`, field-type `references` (`source/ast/java/parser.go:521`, `:333`, `:339`, `:560`) | the same three (`:496`, `:507`, `:514`) | body uses |
| TS/JS, Svelte | `calls`, `extends`, `implements` (`source/ast/ts/parser.go:812`, `:710`, `:719`); Svelte template `references` (`source/ast/svelte/parser.go:163`) | `parameter`, `returns` (`ts/parser.go:1157`, `:1169`) | type references; body uses |
| Python | `calls`, `extends`, annotated `references` (`source/ast/python/parser.go:453`, `:354`, `:533`) | the same three (`:379`, `:439`, `:445`) | body uses |
| Rust | no parser (`ROADMAP.md:76`) | | |

**How `complete` is decided (question 1).** `dependents.complete` starts true and turns false only when the neighbors
read fails or reports damage, or a dependent does not hydrate (`processor/code-context/dependents.go:305-313`,
`:357-358`). It reports a healthy read, never that the index covers the seed: the note "never changes Complete"
(`:156-160`), the spec requires that (`openspec/specs/fusion-gateway/spec.md:452`), and the tool text says "complete
false means a read left some out" (`processor/mcp-gateway/component.go:101`). Only five Go kinds carry a note
(`dependents.go:224-238`); a Go constant and every other language carry none. The v1 gate and the grader read the
flag as "the list is whole" (`ROADMAP.md:73`; `scripts/scorecard/inventory-grade.jq:47-53`): all six wrong assertions
are this mismatch. No other code tool claims completeness (`processor/mcp-gateway/query_tools.go:119-120`, `:32-34`).

**Why the paused misses happen.** Each is a case the hand resolver lacks, not a fault in a case it has:
- #655: K1 is a `returns` edge the lens does not walk. #671, #703: a type or constant used in a body has no edge; a
  constant points only at its own type (`golang/parser.go:516-522`).
- #702: an implementer links only when every method type is "supported". An unaliased external type never binds
  (`source/ast/golang/implements.go:382-384`; `implements_test.go:288`) and a channel falls through (`:401`).
  `SourceHandler` uses both (`handler/handler.go:70`, `:76`), so nothing can implement it here, and its note does not
  say so (`dependents.go:178-180`). #704: an import resolves only when it starts with `.`
  (`source/ast/ts/imports.go:263-266`), so `$lib/…` and `tsconfig` path aliases never link a caller.
- Go's hand resolver is 4,155 lines (`source/ast/golang/`). A type checker answers all four with one relation.

**The gap (question 3).** Settled beta.17: SemSource 10/52 with 6 wrong, grep+gopls 43/52 with 0 (PR #695,
`SUMMARY-beta17-inventory-set2002.md`). Nine entries are found by neither way (I03 D3; I04 E2-E6, E9; I06 U3, U4).
Tier 1 leaves the code tools byte-identical (`scripts/scorecard/results/SUMMARY-beta17-tier1-rel.md:40`), so the code
gap is the same at both tiers. The pass mark is 80% of key entries (`ROADMAP.md:124-126`): 42 of 52.

| Step | Entries it adds | Total | Wrong |
| --- | --- | --- | --- |
| Today | | 10 | 6 |
| D1: `complete` means the list is whole | none | 10 | 0 |
| Specs ingested (#640); doc size (#672, D6); merged headings (#707) | I01 D1 D5, I03 D1; I01 D2 D3 D6; I02 D2 D3 | 18 | 0 |
| Go uses resolved (D2; #655 alone adds only K1) | I01 K1 K2 K3 K5; I02 H1-H7; I04 E8 E11 | 31 | 0 |
| TypeScript path aliases (#704) | I06 U1 | 32 | 0 |
| Field nodes with their uses (#705) | I03 C1 C2 C3 | 35 | 0 |
| String literals searchable (#706, D5), and one more inventory step for `Enforce`'s callers | I04 E1 E12; I03 C4 C5 C6; I06 U2 U5 U6 | 43 | 0 |

## Goals / Non-Goals
Goal: answer #709's four questions and put each choice to the owner. Non-goals: code and runs; re-scoping Rust and
cross-repository Java/TS (#681, #682), which the trial's report reopens; SemEngine changes (none is needed).

## Decisions
### D1 What `complete: true` claims
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | True only when the read was healthy and a coverage table says the index records every use for that language and kind; a missing row is false. The table replaces the per-kind notes and #670's special case | Small, in code-context, plus a `fusion-gateway` delta reversing `spec.md:452`; no reseed. Nearly every `code_impact` answer says false until coverage is real, Go functions included (value uses, `dependents.go:196-198`), so agents verify elsewhere and criterion 2 suffers until D2 lands | nothing |
| B | Keep the flag as read health; add a second coverage field | Smallest. A consumer reading only `complete` stays misled, against the owner's 2026-12-10 ruling recorded in #670 | the gate's reading of the flag |
| C | Flip one kind per finding, as #670 does | One change per kind; every unlisted kind keeps asserting until a question exposes it | nothing |
| Adopter seam | A client that trusts `complete: true` sees it rarely. Doing nothing is safe: it treats lists as partial | | |
### D2 Where code-structure edges come from
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| A | Hand resolvers, one patch per issue (#655, #671, #702-#704 as filed) | A design-track change and a reseed each, per language, Rust from zero. Covers named cases only, so D1 keeps most answers at `complete: false` | nothing |
| **B (recommended)** | A type-checked index built at ingest and stored as SemSource edges: one "uses" relation (identifier to declaration) from the language's own checker, on the entities SemSource already mints. A use of another indexed repository maps through today's import-path-and-symbol link (`source/ast/golang/peers.go:630-635`). Hand resolvers stay as the fallback, and D1's table says which answered. Go first, behind a trial; other languages stay on the fallback until a question needs them | Largest: a toolchain and dependency sources at ingest, longer seeds, a reseed. Touches ast-source's parse path (`processor/ast-source/component.go:1208-1245`), the image and impact counts | a full-coverage answer from the toolchain-free image |
| C | Ask a language server at question time | Always fresh, no reseed; a warm server per checkout and first-load latency (21.5 s in the baseline, `scripts/scorecard/results/SUMMARY-beta17-regrade.md:105`) | the stored closure: the engine walks stored edges (`code.go:76-82`), so cross-repository impact and doc-to-dependent joins cannot pass through these answers |
| D | Cede structure inside one repository: never `complete` there, and name the language server | Least | 14 key entries; cross-repository closures keep resting on hand edges |
| Adopter seam (B) | Supplying no toolchain or dependencies gives today's edges with `complete: false`; nothing breaks | | |
### D3 How the Go index is built (only under D2 B)
| Option | What changes | Cost and blast radius | Forecloses |
| --- | --- | --- | --- |
| **A (recommended)** | In process, with Go's own package loader, which runs the `go` command | The Go toolchain in the runtime image, today `alpine` plus `git` (`Dockerfile:27-29`); module downloads or a mounted cache; credentials for private modules | the small static image, unless a second image is published |
| B | Read an index file the adopter produces (SCIP; indexers exist for Go, TypeScript, Java and Rust) | Image unchanged, one reader for every language. The adopter runs an indexer per source and commit; a watch edit outdates the file until it reruns | fresh answers under watch |
| C | A gopls sidecar asked once per symbol at ingest | Reuses the product; the slowest build | nothing |
| Adopter seam | A adds a network or cache requirement to deployment docs; B adds an optional index path to a source | | |
### D4 What the pass mark counts
- **A.** Every key entry, as written: 42 of 52, which needs every row above, three `Backlog: ideas` issues included.
- **B (recommended).** Leave out, and report apart, the nine entries neither way finds: 35 of 43, reached at the
  field-nodes row. One-repository structure still counts: the gate promises right answers "inside one repository"
  (`ROADMAP.md:64-67`), and cross-repository closures run through those edges.
- **C.** Also leave out one-repository structure (the 2026-12-08 non-goal read strictly): the paused issues close
  after D1, and the gate measures docs, config and cross-repository links. Forecloses D2 B's reason.
### D5 String literals and wire contracts (#706, #708)
- **A (recommended).** Make a symbol's string literals and struct tags findable by exact match; search text today is
  name, signature and doc comment (`cmd/semsource/run.go:810-818`). Cost: more index text, kept out of ranking text.
- **B.** Leave literals to grep and say so in the tool text. Forecloses subject and route questions across repositories.
### D6 The inventory's doc step (#672)
- **A (recommended).** Keep the default of 20 and have the inventory ask for 40 headings; PR #699 measures D2, D3
  and D6 at word ranks 24, 26 and 37, of 40 seeded. Cost: bytes on that step; D6 is near the edge, so a run confirms.
- **B.** Raise the default: every doc answer grows. **C.** Change nothing: D3 needs Tier 1; D2, D6 a second question.
### The issue map (question 4)
| Issue | Under D2 B (recommended) | Under D2 A | Under D2 D |
| --- | --- | --- | --- |
| #670 (PR #690) | lands, then becomes D1's first table row | same | same |
| #655 (PR #691) | survives: lens-only, no reseed, serves every language's fallback; its three roles become the signature roles of "uses" | survives | closes |
| #671, #703 | close into the Go index | survive; #703 is #671 for values | close after D1 |
| #702 | closes into the Go index | reshapes: widen the supported method types | closes after D1 |
| #704 | reshapes: path aliases in the TypeScript fallback, and a D1 row | same | closes after D1 |
| #705 | reshapes: field entities (new IDs only) whose uses the index supplies | needs type inference by hand | closes |
| #706, #707, #708 | #706 and #707 survive, independent of D2; #708 reshapes into an idea that consumes #706 | same | same |
| #672's cutoff | closes as PR #699 records it; D6 sets the inventory step | same | same |

## Risks / Trade-offs
- The trial may fail on offline dependencies, seed time or image size. D2 A then resumes with D1 in place.
- A watch edit must re-check the packages it touches; until then those seeds answer `complete: false`. Where the two
  providers disagree the checked edge wins; which hand edges are dropped is the trial's to specify.

## Migration Plan
D1 lands first, after #670, with no reseed; the docs rows (#640, D6, #707) do not wait for D2. The Go trial reports
edges, seed time, image size and offline behaviour; on a fail #671, #702 and #703 resume as filed. No ID is rewritten.

## Open Questions
Each of D1-D6 needs the owner's ruling. Recommended: D1 A, D2 B, D3 A, D4 B, D5 A, D6 A.
