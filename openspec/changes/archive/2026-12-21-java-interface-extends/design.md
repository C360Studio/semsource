# Design: Java interface parents, in links and in calls

Drafted by claude (claude-opus-5-5, medium), the implementing run. Lines are in `source/ast/java` at `1e5b99d`.

## Context

- `extractInterface` (`parser.go:402`) and `superNames` ask an interface for a field `extends`. The grammar has none, only
  a child `extends_interfaces`. `superInterfaceNames` (`type_scope.go:50`) reads that child, for the member-type walk only.
- `nextAncestors` (`calls.go`) takes a flag so that walk follows interface parents and the call walk does not.
- `methodCandidates` (`calls.go`) walks breadth-first. Classes and interfaces at one distance are equal there, and an
  interface that is nearer hides a superclass's method. Java does neither (JLS 8.4.8).
- It matches an override by written, erased parameter types (`callableSig.key`, `overloads.go`), so `save(User)` does not
  match `Repo<T>.save(T)`. Both then accept one argument, and the call gets no link. This change keeps that (D2).
- `hierarchyRefID` (`imports.go`) looks in the imports, the package and the file's top-level types. It never looks at
  nested types, and takes any name with a dot for an external one. `resolveClass` (`calls.go`) does, from the enclosing type outward, since #817, and it finds full names.

## Goals / Non-Goals

Goals: every in-tree interface parent has a link; a call reaches a parent interface's method; no wrong link is added, and
no right one is lost except those D2 gives up. Non-goals: see the proposal.

## Decisions

Counts are osh-core calls against `main` (22,100).

**D1. Order of the ancestors in a call.**
- **A (recommended, in the judge's wording of 2026-12-20):** For each signature, take the nearest inherited superclass
  method first. Skip package-private methods where inheritance crosses a package boundary. Among eligible interface
  declarations, discard those overridden by a more specific interface. If unrelated declarations remain, emit no link
  regardless of distance. A superclass's private method and an interface's private or static one are not inherited,
  so they are skipped.
- B: only let the existing walk follow interface parents. 979 gained, 31 right links lost, the nine wrong ones stay.
- C: try interface parents only when the existing walk finds nothing. Loses nothing, but keeps the nine wrong links and
  links a call to one of two overloads without knowing that the other exists.

**D2. Overriding a generic parent's method.**
- **A (chosen by the owner on 2026-12-20: "#813: A, leave generic overrides unlinked"): no link, until #824.** Four
  right links `main` has are lost, all through a narrowing interface such as `IDataStreamStore.add`; 13 are not gained.
- B: carry the type arguments along the walk and fill them in before comparing. About 70 lines; trialled, kept all four
  and gained the 13. Left to #824.
- C: treat any parameter of type `T` as a match. Short, but `interface Store extends Repo<User> { void save(Batch b); }`
  would link `store.save(user)` to `save(Batch)`.

**D3. How an `extends` or `implements` name is found.**
- **A (recommended): `resolveClass`, for all three clauses.** One lookup, so a link and the call walk agree on a type's
  parent. An unreadable ancestor does not stop it, as for calls.
- B: the strict lookup field types use, which stops at an unreadable ancestor. It loses 28 right links `main` has.
- C: A for interfaces only. 339 class links stay missing.

**D4. `Outer.Inner`.**
- **A (recommended): no link, as today; #825.** Full names such as `a.b.Node` do link. Six clauses on osh-core name an in-tree type this way.
- B: here. `resolveClass` is shared, so receivers declared `Outer.Inner` would start to resolve as well.

**Adopter seam.** Nothing to configure. `extended_by` and caller lists get longer. An unresolved parent leaves no marker
the reader can see, as today.

## Risks / Trade-offs

- A name that resolves to no type gave an ID that matched no entity; now it gives nothing. No answer changes.
- An external superclass may declare the method itself; the call then links to the in-tree interface's declaration, which
  that method implements. `code-call-graph` already accepts this.
- The walk visits more types per call. Parse time rises about 7% on osh-core.

## Migration Plan

None beyond the next release's reseed. No ID changes.

## Open Questions

None. D2 was ruled by the owner; D1, D3 and D4 carry recommendations.
