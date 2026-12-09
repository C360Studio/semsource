# Design

## Context

- `seedNote` (`processor/code-context/dependents.go:179`) returns `goInterfaceNote` for a 6-part handle with domain
  `golang` and type `interface`, otherwise `""`. `listDependents` sets it before the neighbors read on both the
  no-impact-predicates branch (`:228`) and the read branch (`:240`), so a failed read keeps it. `code_impact`
  passes `dependents` through unchanged (`processor/mcp-gateway`, `TestCodeImpactDependentsNoteSurvivesProjection`).
- Go function and method entity IDs carry type segment `function` or `method` (`ast.TypeFunction`,
  `ast.TypeMethod`).
- Why the uses are missing: `extractFunctionCalls` runs only on a `FuncDecl` body (`source/ast/golang/parser.go:384`)
  and keeps only `*goast.CallExpr` callees (`:546`). An identifier naming a function or method that is not the
  callee of a call (a composite-literal field, an argument, an assignment, a return), and any call in a package-level
  `var` initializer (`extractValueSpec`, `:479`, records only the declared type), produce no edge.
- The current requirement says no seed other than a Go interface carries a note, and its scenario names a Go
  function; it must be modified.
- PR #587 landed first (`c71842a`): `seedNote` returns `goCrossRepoNote` for the same two types, its requirement
  "Go function and method dependents disclose cross-repository callers that may be missing" names that sentence as
  the whole note, and the interface requirement already ends "Only Go interfaces, functions and methods carry a
  note.", so this change no longer modifies the interface requirement.

## Goals / Non-Goals

Goal: a caller reading a Go function's or method's dependents reads beside them that uses as a value and
package-level initializer calls are not indexed. Non-goals: see the proposal.

## Decisions

### D1 Disclosure in `dependents.note` (recommended)

`seedNote` returns `goValueUseNote` for domain `golang` and type `function` or `method`. Rejected: `complete: false`
on every Go function (a permanent limit read as a failed read, so agents retry); the tool description only (the
interface case showed description text alone is not read).

### D2 Functions and methods (recommended)

Method values are the common handler shape. Rejected: functions only (leaves `s.handleX` handlers confidently empty).

### D3 The sentence names package-level initializers (recommended)

Same mechanism, one clause. Rejected: value uses only (keeps `var x = NewX()` confidently empty).

### D4 Composition with PR #587 (recommended)

One `note` string. On a Go function or method: this sentence, then one space and #587's sentence
(`goValueUseNote + " " + goCrossRepoNote`). The added requirement says the note *begins with* this sentence; as
the second lander this change modifies #587's requirement so its sentence *ends* the note, and is re-approved at
the new digest. #587's tests check the ending; exact-JSON oracles check the whole joined note. Rejected: a second
field (`note` is the one place agents already read).

## Risks / Trade-offs

- The note is static: it says what can be omitted, not whether this seed has such a use.
- It appears on every Go function and method page, including ones with complete caller lists.

## Migration Plan

Additive text in an existing `omitempty` field; no identity change, no reseed. Rollback is a revert.

## Open Questions

- None beyond D1-D4, each with a recommended option.
