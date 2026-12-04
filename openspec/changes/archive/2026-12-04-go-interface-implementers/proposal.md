# Go interfaces carry implemented_by; Go type references cross packages

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:326f17be24f0

Track: design (adds two `code-reference-resolution` Requirements; changes the `code_impact` description). Revised
to the judge's ruling of 2026-12-04 on PR #564 (comment 7419841018).

## Why

#533, found in the SemEngine dogfood trial on beta.12 (2026-12-02): `code_impact` and `code_context` on
`graph.Graphable` return the interface with no `implemented_by` and no `referenced_by`; `gopls implementation` lists
14 implementers (6 outside tests). The Go parser never fills `Implements` (`source/ast/golang/parser.go:392-411`
records only embedded interfaces), so no Go interface has an implementer. And a package-qualified type reference
(`graph.Graphable` in a field, `var` or embed) always becomes `external:<path>.Graphable` (`parser.go:644`), even
when the import is in-repo, so `referenced_by` and `embedded_by` never cross a package.

## What Changes

- A non-generic concrete named Go type gets an `implements` edge to a nonempty, non-generic in-repo interface made
  only of explicitly declared methods, when the type declares each of those methods directly with a matching
  signature. Candidates are interfaces of the type's own package and of the in-repo packages its package imports.
- Signatures compare only unambiguous named types, predeclared types and slices of those, with qualifiers bound
  strictly. An interface with any embedding or type-set element, and any other signature form, gives no edge.
- A package-qualified type reference upgrades to its in-repo definition's ID only when the target package has one
  unique, unconstrained own-package declaration of the name in an admitted file; otherwise base's lookup runs
  verbatim.
- The periodic sweep's fingerprint covers these edges, the collision fold filters them, and the `code_impact`
  description and `docs/design/code-edges-by-language.md` say Go `implemented_by` is partial.
- Acceptance compares every emitted `implements` edge on `C360Studio/semengine@779f1c1a` with a go/types pair list.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Implementers come from matching declared methods, not from a compiler and not from `var _ I = T{}` lines.**
  semengine has no such line for Graphable, so assertions alone would still answer zero.
- **A type is checked only against interfaces in its own package and the in-repo packages its package imports.**
  An interface a type satisfies by coincidence elsewhere gets no edge.
- **Only plain interfaces and plain signatures count.** An interface that embeds another, and a signature using a
  map, pointer, function, channel or a type behind an unaliased external import (`context.Context`), give no edge;
  `component.LifecycleComponent`'s implementers stay without one. Wider forms wait for a named case.
- **The `code_impact` description says Go implementers are partial;** the reply shape does not change.

## Non-goals

- Promoted methods; embedded interfaces; interfaces satisfied by interfaces; generics; `go/types` in the parser.
- New reference positions: `referenced_by` stays struct fields, `var` types and aliases. Parameter and result
  types share the upgraded lookup but feed no `referenced_by`; function bodies give nothing.
- Binding an unaliased external import by its path's last segment.
- Other languages; the fusion lens and MCP wire shapes; #562's fold holes and #563's raw cgo import, which bound
  the precision claimed here (see design Risks).

## Consumers

SemTeams and SemDragon agents through `code_context` / `code_impact`; the scorecard's Go questions.
