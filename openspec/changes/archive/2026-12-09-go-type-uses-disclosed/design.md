# Design

## Context

- `seedNote` (`processor/code-context/dependents.go:203`) returns `goInterfaceNote` for a Go `interface` handle,
  `goValueUseNote + " " + goCrossRepoNote` for a Go `function` or `method`, otherwise `""`. `listDependents` sets it
  before the neighbors read on both branches, so empty pages, failed reads and the docs lens keep it; `code_impact`
  passes it through (`TestCodeImpactDependentsNoteSurvivesProjection`).
- The code lens walks `calls`, `extends`, `implements`, `references` and `embeds` for impact
  (`source/fusion/lens/code/code.go:99-117`). Into a Go type, only `references` and `embeds` arrive:
  `extractTypeSpec` links struct fields, embedded types and a named type's underlying type
  (`source/ast/golang/parser.go:420-501`), and `extractValueSpec` a package-level `var`/`const` declared type
  (`:504-525`). `extractTypeName` reduces a map, channel or function type to `map`, `chan`, `func` (`:543-552`), so
  those link nothing. A qualified type resolves only within the caller's module (`methodImportDir`,
  `source/ast/golang/gomod.go:119-135`).
- `extractFunction` records parameter, result and receiver types (`parser.go:372-406`) and `relationshipTriples`
  emits them as `code.relationship.parameter`, `returns` and `receiver` (`source/ast/entities.go:341-349`), but the
  lens has no edge spec for them. Bodies record calls only.
- Go struct and named type IDs carry type segment `struct` or `type` (`ast.TypeStruct`, `ast.TypeType`).
- The interface requirement ends "Only Go interfaces, functions and methods carry a note." and its "Other seeds
  carry no note" scenario names a Go struct; both change.

## Goals / Non-Goals

Goal: a caller reading a Go type's dependents reads beside them that function-level uses are not indexed.
Non-goals: see the proposal.

## Decisions

### D1 Disclosure in `dependents.note` (recommended)

`seedNote` returns `goTypeUseNote` for domain `golang` and type `struct` or `type`. Rejected: walking the existing
`parameter`/`returns`/`receiver` triples now (changes the impact facet and engine closure for every language whose
parser fills them, and composite literals and conversions in bodies stay unlinked, so the note is needed anyway;
filed as #655); `complete: false` on every Go type (a permanent limit read as a failed read, so agents retry).

### D2 Structs and named types (recommended)

Both are linked by the same two edges only. Rejected: structs only (leaves `type Phase string` confidently empty).
Generic types and aliases are `struct` or `type` entities too and are covered.

### D3 The interface clause (recommended)

`goInterfaceNote`'s "and references inside function bodies." becomes "and references in function signatures and
bodies." Nothing else in that sentence changes. Rejected: leaving it (it implies a parameter of the interface type
is a linked dependent).

### D4 The sentence

"This index links a Go type only from type declarations and package-level variable and constant types in the same
module, so it can omit its methods, functions and methods that take, return, build or convert it, map and function
types that use it, and references from another module." A type seed has no other note, so nothing composes with it.

## Risks / Trade-offs

- The note is static: it says what can be omitted, not whether this seed has such a use.
- It appears on every Go struct and named type page, including types no function uses.

## Migration Plan

Additive text in an existing `omitempty` field plus one clause in an existing note; no identity change, no reseed.
Rollback is a revert.

## Open Questions

- None beyond D1-D3, each with a recommended option.
