# Design: nested Java types, and calls on types whose members are not indexed

Drafted by claude (claude-opus-5-5, medium), the implementing run. Lines are in `source/ast/java` at `76bd74f`.

## Context

- `typeDeclKind` (`parser.go:294`) lists the type declarations. The entity walk (`extractType`, `:310`), the call index
  (`collectTypeMembers`, `calls.go:146`) and the type lookup (`memberTypes`, `type_scope.go:24`) read it.
- `extractEnum` (`parser.go:457`) and `extractRecord` (`:482`) create the type and none of its members, so the call index
  has no methods for them.
- On `main` (`6de5822`), calls found a type by its simple name anywhere in the file (`calls.go:305`, `:357` there). With
  more nested types indexed, one could take its name from a sibling or imported type. Review round 1 showed it.
- `resolveClass` (`calls.go:368`) now looks from the enclosing type outward through `memberTypeOwner`
  (`type_scope.go:100`), the lookup #804 added for field and signature types.
- `methodCandidates` (`calls.go:489`) walks to the ancestors when a type declares no matching method. For a record or enum
  "declares none" is not known, so the walk linked calls to the interface default they override. Review round 2 showed
  it; `main` does the same for top-level ones.

## Goals / Non-Goals

Goals: nested types are entities, and no call links to a wrong method. Non-goals: entities for what a record or enum
declares, and the calls that need them (#819); `extends` naming a nested type (#813).

## Decisions

**D1. Annotation types.**
- **A (recommended): index them as interfaces, top-level ones too.** Java defines them so. Ten more interfaces on
  osh-core, nine of them annotations.
- B: only those nested in a class or interface. One on osh-core; the other seven sit in a top-level annotation.

**D2. What a record or enum declares.**
- **A (recommended): its own issue, #819.** It adds entities and changes call links.
- B: here. A larger change, with new call targets to compare.

**D3. A call on a record or enum, until #819.**
- **A (recommended, chosen by the owner on 2026-12-20): no link** (`calls.go:490`). Never wrong. It gives up the right
  link `main` has when a top-level one truly inherits the method. No link on osh-core changes.
- B: read the names such a type declares, its accessors and the methods Java adds (`Enum.name`), and link only when none
  can answer the call. Keeps the right links. More code, which #819 would replace. Not built or measured.
- C: link to the ancestor, as `main` does. Wrong whenever the type overrides the method.

**Adopter seam.** A caller of `code_impact` sees no marker for the missing calls. The release note and
`docs/design/code-edges-by-language.md` state the limit. Doing nothing is safe: no answer is wrong, some are short.

## Risks / Trade-offs

- An interface method called only through records or enums looks unused until #819.
- For a call, an ancestor outside the source tree contributes nothing and does not stop the lookup, as on `main`.
  Stopping there, as field types do, would lose 3,268 call links on osh-core.

## Migration Plan

None beyond the next release's reseed. No existing ID changes.

## Open Questions

None. D3 was ruled in the owner's words: "#812: A, leave to #819, #681: A, no link when uncertain".
