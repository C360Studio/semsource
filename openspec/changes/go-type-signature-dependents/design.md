# Design

## Context

- The code lens's edge specs (`source/fusion/lens/code/code.go:99-117`) are `calls`, `contains` (relations and
  paths only), `extends`, `implements`, `references`, `embeds` and `mentions` (relations only). A nil `Facets`
  means every facet, so an edge walked for impact also feeds `code_context` relations and paths.
- `relationshipTriples` already emits `code.relationship.parameter`, `returns` and `receiver`
  (`source/ast/entities.go:341-349`; predicates `source/ast/predicates.go:54`). No lens reads them.
- Go: `extractFunction` sets `Receiver` from `typeNameToEntityID` (`source/ast/golang/parser.go:373-375`) and
  appends parameter and result refs through `typeRef` (`:377-406`), which resolves a local type to its defining
  file and kind (`:902-904`) and a qualified one only within the module (`:857-865`, `implements.go:89-104`),
  the same resolution `references` uses. `extractTypeName` returns `map`, `chan`, `func` for those types and
  nothing for a generic instantiation or a variadic `...T` (`:529-561`), so those link nothing. A parameter list
  `a, b T` emits two identical triples (`:389-397`). Go methods are contained only by their file (`:202`).
- Java (`source/ast/java/parser.go:496-514`, `:665-675`) and Python (`source/ast/python/parser.go:379-445`) set
  `Receiver` to the enclosing class and fill parameters and returns; TypeScript fills parameters and returns
  (`source/ast/ts/parser.go:1150-1170`). Python classes also contain their methods (`python/parser.go:405`).
- `listDependents` derives roles from the lens (`impactRoles`, `processor/code-context/dependents.go:266-275`) and
  keys entries by distinct (role, source) (`:317`), so duplicate triples list once and new specs need no
  gateway code. `seedNote` (`:224`) holds `goInterfaceNote` (`:178`) and `goTypeUseNote` (`:187`).
- #670 (merged) and #711 (merged as `8cf9331`) moved each Go note into the coverage table
  (`processor/code-context/dependents.go:247-253`), whose rows set `complete: false` for every Go kind; a row's note
  and test name are what this change edits. The #709 design read (archived
  `2026-12-13-relationship-model-design-read`, issue map) keeps #655 lens-only; #712's Go type-checked index
  takes over Go uses, with these roles as its signature roles.
- `TestCodeLens_ImpactWalksTypeDependencies` (`source/fusion/lens/code/code_test.go:135`) is the engine-level
  pattern for asserting closure counts and reverse roles.

## Goals / Non-Goals

Goal: K1 appears as a dependent of `ManifestPayload`, and a Go type's methods and signature users are listed.
Non-goals: see the proposal (#712, absorbing #671, owns body uses, map/channel/function, generic, variadic,
cross-module).

## Decisions

### D1 Walk the three predicates in every language (recommended)

Add three edge specs with nil `Facets`. Cost: three lines plus tests; no reseed. Blast radius: impact closure,
dependents and relations grow in Go, Java, Python and TypeScript; a Java or Python class gains its methods
(`receiver_of`) on top of the existing `contains` relation. Rejected: Go only (an `EdgeSpec` has no language
filter; it needs a SemEngine ask or a Go-only predicate, which means a parser change and reseed); impact only
with relations unchanged (relations and dependents would disagree on the same seed).

### D2 Receiver counts for impact (recommended)

A method depends on its receiver type: changing a field or invariant of the type reaches every method and, in the
closure, their callers. Rejected: receiver in relations and paths only (keeps Go methods out of `code_impact`;
the note would keep "its methods"). Unlike containment (excluded because a container is ancestry, not a
dependent), a receiver edge points from the dependent to the type it uses.

### D3 Role names (recommended)

Incoming `parameter_of`, `returned_by`, `receiver_of`; outgoing `parameter`, `returns`, `receiver` (the predicate
suffixes). Rejected: `taken_by`/`method` (do not say which edge it was).

### D4 Note text

`goTypeUseNote`: "This index links a Go type from type declarations, package-level variable and constant types,
and function signatures and receivers in the same module, so it can omit functions that build or convert it in
their bodies, map, channel, function, generic and variadic types that use it, and references from another
module." `complete` keeps #711's table row (false). `goInterfaceNote` is unchanged: "references in function
signatures and bodies" stays true because `extractTypeName` has no ellipsis case and reduces a map to `map`, so `F(xs
...Graphable)` and `F(m map[string]Graphable)` still give no edge. Rejected: narrowing it to "bodies" (a healthy
interface page says `complete: true`, so the narrower note would hide those misses).

### Adopter seam

An MCP client that matches only known role names sees three new ones in `dependents.entries[].role` and in
`code_context` relations; one that ignores unknown roles loses nothing. Doing nothing: impact counts rise.

## Risks / Trade-offs

- Impact counts and scorecard impact answers change for every language; Java/Python classes with many methods
  grow most. Task 3.3 measures it before review.
- The parser count cannot show what MCP returns, so K1 is checked by the existing inventory run against this
  build (task 3.4), which needs this machine's single stack slot.
- A parameter of an unresolved type (`builtin:`, `external:`, a TS type expression) is dropped by the engine, as
  today for `references`; nothing wrong appears, only nothing.
- Closure walks are bounded by the engine's existing caps; a larger closure can hit `impact.truncated` sooner.

## Migration Plan

Lens-only change; stored triples are walked on the next query, no reseed. The requirement text is rebased on #670
and #711 (both merged). When #712 lands, its checked edges carry these roles for Go; the lens specs stay as the
fallback for every language. Rollback is a revert.

## Open Questions

- D1, D2 and D3, each with its recommended option; one approval rules on all three.
