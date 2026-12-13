# Design

## Context

- The code lens's edge specs (`source/fusion/lens/code/code.go:99-117`) are `calls`, `contains` (relations and
  paths only), `extends`, `implements`, `references`, `embeds` and `mentions` (relations only). A nil `Facets`
  means every facet, so an edge walked for impact also feeds `code_context` relations and paths. A lens declares
  only these specs (`semengine pkg/fusion/lens.go:125-186`); the engine walks the stored edges, with no per-edge
  hook.
- `relationshipTriples` already emits `code.relationship.parameter`, `returns` and `receiver`
  (`source/ast/entities.go:341-349`; predicates `source/ast/predicates.go:54`). No lens reads them.
- Go: `extractFunction` sets `Receiver` from `typeNameToEntityID` (`source/ast/golang/parser.go:373-375`), which
  resolves a local type to its defining file and kind (`:902-904`). A generic receiver (`Box[T]`) stores no
  receiver triple, so it adds nothing. Go methods are contained only by their file (`:202`).
- Java (`source/ast/java/parser.go:496`, `:665`) and Python (`source/ast/python/parser.go:379-394`) set
  `Receiver` to the enclosing class's own ID; TypeScript sets none. Python classes also contain their methods
  (`python/parser.go:405`).
- Parameter and result types bind a type-parameter name to an unrelated declaration in all four languages (Go
  `parser.go:382-404`, `:902`; Java `imports.go:109`; TS `imports.go:209`; Python `parser.go:775`), and so do Go
  struct fields of a generic type through `references`; filed as #718 (round-1 review on PR #691).
- `listDependents` derives roles from the lens (`impactRoles`, `processor/code-context/dependents.go:266-275`) and
  keys entries by distinct (role, source) (`:317`), so a new spec needs no gateway code.
- #670 and #711 (merged, `8cf9331`) moved each Go note into the coverage table (`dependents.go:247-253`), whose rows
  set `complete: false` for every Go kind; the struct and named-type row's note is what this change edits. The #709
  design read keeps #655 lens-only; #712's Go type-checked index takes over Go uses.

## Goals / Non-Goals

Goal: a type's methods are listed among its dependents in every language that records receivers.
Non-goals: see the proposal (#718 owns parameter and result binding; #712 owns Go uses and K1).

## Decisions

### D1 Walk the receiver predicate in every language (recommended)

Add one edge spec with nil `Facets`. Cost: one line plus tests; no reseed. Blast radius: impact closure,
dependents and relations grow in Go, Java and Python; a Java or Python class gains its methods on top of the
existing `contains` relation. Rejected: Go only (an `EdgeSpec` has no language filter); also walking `parameter` and
`returns` (round 1: they assert wrong dependents until #718); a code-context filter on stored Go signatures
(option B on PR #691: a heuristic #712 replaces, and a batch read per traversal step).

### D2 Receiver counts for impact (recommended)

A method depends on its receiver type: changing a field or invariant of the type reaches every method and, in the
closure, their callers. Rejected: relations and paths only (keeps methods out of `code_impact`). Unlike
containment (ancestry, not a dependent), a receiver edge points from the dependent to the type it uses.

### D3 Role name (recommended)

Incoming `receiver_of`, outgoing `receiver` (the predicate suffix). `parameter_of` and `returned_by` are reserved
for #718. Rejected: `method` (does not say which edge it was).

### D4 Note text

`goTypeUseNote`: "This index links a Go type from type declarations, package-level variable and constant types,
and its methods' receivers in the same module, so it can omit functions and methods that take, return, build or
convert it, map and function types that use it, and references from another module." `complete` keeps #711's row
(false). `goInterfaceNote` is unchanged.

### Adopter seam

An MCP client that matches only known role names sees one new one in `dependents.entries[].role` and in
`code_context` relations; one that ignores unknown roles loses nothing. Doing nothing: impact counts rise.

## Risks / Trade-offs

- Impact counts change for Go, Java and Python; Java and Python classes with many methods grow most. The count
  check on PR #691 (receiver column) measured it: osh-core +18,081, httpx +393, semengine +1,955 entries.
- Closure walks are bounded by the engine's caps; a larger closure can hit `impact.truncated` sooner.
- K1 stays missing until #712.

## Migration Plan

Lens-only change; stored triples are walked on the next query, no reseed. When #718 lands, the `parameter` and
`returns` specs are added in its own change; when #712 lands, its checked edges carry these roles for Go. Rollback
is a revert.

## Open Questions

- D1, D2 and D3, each with its recommended option; one approval rules on all three.
