# Design: what Java records, enums, interfaces and annotations declare

Drafted by claude (claude-opus-5-5, medium), the implementing run. Lines are in `source/ast/java` at `470fb5d`.

## Context

- `extractEnum` and `extractRecord` (`parser.go:435`, `:458`) create the type and stop. `extractClass` (`:332`) already
  walks a body with `extractClassBody`, which handles methods, constructors, fields and nested types.
- An enum's members sit in `enum_body_declarations`, after its constants; a record's in a `class_body`, which may hold a
  `compact_constructor_declaration` with no parameter list.
- `extractInterface` (`:378`) reads methods and nested types, not `constant_declaration` or
  `annotation_type_element_declaration`. Its receiver table holds only its own fields, and `collectMemberFieldTypes`
  (`calls.go:865`) reads only `field_declaration`, so a constant never types a receiver: `JSON.load()` falls to the
  static-call path and resolves `JSON` as the imported type.
- `collectTypeMembers` (`calls.go:141`) and `memberTypes` (`type_scope.go:24`) skip enum and record bodies to match the
  entities, and `methodCandidates` (`calls.go:443`) returns nothing for a record or enum (the #817 shortcut).
- `methodCandidates` takes #813's comparison: own and superclass declarations, then interface declarations no more
  specific one overrides, deduplicated by `compareSigs`; `selectByArity` gives no link on two candidates.

## Goals / Non-Goals

Goals: every member the issue lists is an entity; calls, member types and entities read one set; no wrong link; no
existing ID changes. Non-goals: see the proposal.

## Decisions

**Shape.** `extractClass` takes the kind and serves class, enum and record; `memberBody` returns the node holding the
members (the `enum_body_declarations` for an enum), used by `extractClass`, `collectTypeMembers` and `memberTypes`, so the
three read one set. `extractInterface` adds constants (public, JLS 9.3) and annotation elements (methods, JLS 9.6.1).

**D1. Members Java supplies.**
- **A (recommended): record them as implicit signatures, which take part in `methodCandidates` as the type's own and give
  no link when chosen.** `addImplicit` lists a record's accessors (`method()` per component) and canonical constructor,
  an enum's `values()`, `valueOf(String)`, `valueOf(Class,String)`, `name()`, `ordinal()`, `compareTo(E)`,
  `getDeclaringClass()`, `describeConstable()`, and both kinds' `equals(Object)`, `hashCode()`, `toString()`. A
  declaration with the same written signature replaces the implicit one; any other same-arity one stays beside it, so
  the call gives no link. Being own, an implicit signature hides an interface declaration `compareSigs` finds the same,
  and when it finds them unknown both stay, so the call gives no link either way. No new reasoning about overrides.
- B: only remove the shortcut. `label.title()` and `plain.name()` would link to `Named`, wrong.
- C: entities for the implicit members. New IDs for members with no declaration node; no issue asks for them.

Object's own final methods (`getClass`, `wait`, `notify`) are not listed: no interface can declare them, so they never
meet a candidate.

**D2. Compact constructor.** **A (recommended):** a constructor entity whose signature is the record's components
(`callableSignature` on the record node, which has the `parameters` field), so its ID equals what an explicit canonical
constructor would get and `new` links to it. B: no entity; its body's calls lose their caller.

**D3. Constants and components as fields.** **A (recommended):** `collectMemberFieldTypes` reads `constant_declaration`
as public and a record's components as private, so `classFieldsWithInherited` hands an interface's constants to every
implementor and to a sub-interface's default methods, which now use that walk too. For array and varargs receivers introduced here, retain the name with no resolvable target. Never use the element type or fall back to a type import. Test an explicit record accessor returning ids.clone() and an array constant. B: a constant name leaves the call without a link. The level-conflict guard in `classFieldsWithInherited`,
unreachable until now, drops a name two interfaces at one depth declare with different types.

**D4. Enum constants.** **A (recommended):** Keep enum constants and their bodies unindexed. Reserve each constant name as an own receiver with no target before inherited fields or type imports. Test JSON.name() with the namesake import and assert no internal or external edge. `extractCalls` already leaves `class_body` inert. B: entities
for them, new identity work.

**Adopter seam.** Nothing to configure. Lookups and caller lists gain entries; no entity or edge `main` has goes away.

## Risks / Trade-offs

- A record constructor of the components' arity but other types gives no link at that arity (D1 keeps the implicit
  canonical beside it). Ordinary records declare either the canonical form or other arities.
- An override written `equals(java.lang.Object)` keeps the implicit `equals(Object)` beside it: no link.
- A call through a constant now names a type, external or in-tree, where it named the wrong one or nothing.
- osh-core has no record; records are covered by tests only.

## Migration Plan

None beyond the next release's reseed. No ID changes.

## Open Questions

None. Each decision carries a recommendation.
