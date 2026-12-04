# Go interfaces carry implemented_by; Go type references cross packages

Approved-by:

Track: design (adds two `code-reference-resolution` Requirements; changes the `code_impact` description).

## Why

#533, found in the SemEngine dogfood trial on beta.12 (2026-12-02): `code_impact` and `code_context` on
`graph.Graphable` return the interface with no `implemented_by` and no `referenced_by`; `gopls implementation` lists
14 implementers (6 outside tests). The Go parser never fills `Implements` (`source/ast/golang/parser.go:392-411`
records only embedded interfaces), so no Go interface has an implementer. And a package-qualified type reference
(`graph.Graphable` in a field, `var` or embed) always becomes `external:<path>.Graphable`
(`parser.go:644`), even when the import is in-repo, so `referenced_by` and `embedded_by` never cross a package.

A go/types oracle over `C360Studio/semengine@779f1c1a` (the issue's revision) counts 158 in-repo
(concrete type, interface) pairs, outside tests. Graphable's three concrete implementers (`ContainerEntity`,
`HarnessEntity`, `StoredMessage`) are among the 60 the design below reaches; gopls' other three are interfaces.

## What Changes

- A Go named type gets an `implements` edge to an in-repo interface when the methods declared directly on the type
  match every method of the interface, by name and by signature, compared type for type. Candidates are interfaces
  of the type's own package and of the in-repo packages its package imports.
- Anything the parser cannot read exactly gives no edge: a promoted method, an embedded external interface, a
  signature naming a type behind an unaliased external import, a generic type or interface, a build variant.
  Results can only add edges that the declarations prove; base emits none.
- A package-qualified type reference bound to an admitted in-repo package that declares the name resolves to the
  definition's entity ID; every other reference keeps base's `external:` marker byte for byte.
- The periodic sweep's fingerprint covers these edges, so a stale one is republished within `index_interval`.
- The `code_impact` description and `docs/design/code-edges-by-language.md` say Go `implemented_by` is partial.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Implementers come from matching declared methods, not from a compiler and not from `var _ I = T{}` lines.**
  semengine has no such line for Graphable, so assertions alone would still answer zero.
- **A type is checked only against interfaces in its own package and the in-repo packages its package imports.**
  An interface a type satisfies by coincidence elsewhere (45 of the 158 pairs, mostly `Validate() error`) gets no
  edge.
- **A signature that names a type through an unaliased standard-library import (`context.Context`) does not
  match.** That leaves 34 pairs without an edge, `component.LifecycleComponent`'s implementers among them. The
  alternative binds a standard-library qualifier to its path's last segment, a new naming rule; recommended as a
  follow-up gated on this change's measured precision.
- **The `code_impact` description says Go implementers are partial;** the reply shape does not change.

## Non-goals

- Promoted methods; interfaces satisfied by interfaces; generic types and interfaces; `go/types`.
- New reference positions: `referenced_by` stays struct fields, `var` types and aliases. Parameter and result
  types resolve across packages through the same lookup but feed no `referenced_by`; function bodies give nothing.
- Other languages; the fusion lens and MCP wire shapes; #562's fold holes and #563's raw cgo import.

## Consumers

SemTeams and SemDragon agents through `code_context` / `code_impact`; the scorecard's Go questions.
