# Java type members: tasks

## 0. Approval


## 1. Tests that fail on main unless marked a guard, in `source/ast/java`

- [x] 1.1 Entities: the reference-resolution scenario's file, IDs as literals: enum fields, constructors, methods and
  nested types; a record's compact and explicit constructors, static fields, methods and nested types; interface
  constants (public) and annotation elements; none for an enum constant, its body, an accessor or `values()`.
  Premise: `extractEnum`, `extractRecord`, `extractInterface` (`parser.go`).
- [x] 1.2 Calls on records and enums: `TestParseFile_UnindexedMembersGiveNoCall` turned to the inherited-method scenario
  (own override, inherited default, accessor, `Enum.name()`), in all four layouts it has; `ordinal()`, `values()`,
  `valueOf("X")`, `compareTo`, and `toString()` beside an interface declaring it give no link; an explicit `toString()`
  and `equals(Object)` link; `equals(Point)` beside the implicit one gives none. `TestEnumMembersAreNotCallTargets` and
  `TestCallOnNestedRecordIsInert` change to expect the link. Premise: `methodCandidates` (`calls.go`).
- [x] 1.3 Constructors: the constructor scenario; an explicit canonical constructor links; a varargs component.
  Premise: `constructorTargetID` (`calls.go`).
- [x] 1.4 Receivers: the `JSON` scenario; an own constant in a default method; a constant inherited through a
  sub-interface; a record component in a record method. Guard: a plain class field still wins over an inherited
  constant. An explicit record accessor returning `ids.clone()` (`record Batch(UUID[] ids)`, `import java.util.UUID;`)
  and an array constant give no internal or external edge (D3). `JSON.name()` in `enum Format { JSON, XML; … }` with
  `import com.alibaba.fastjson.JSON;` gives no internal or external edge (D4). Premise: `collectMemberFieldTypes`
  (`calls.go`).
- [x] 1.5 Parity: a type nested in an enum or record binds as a field type inside it (`memberTypes`).

## 2. Implementation

- [x] 2.1 `extractClass` for all three kinds through `memberBody`; `extractEnum` and `extractRecord` go; compact
  constructors; constants and annotation elements in `extractInterface`.
- [x] 2.2 `collectTypeMembers` and `memberTypes` through `memberBody`; `addImplicit` and the `implicit` flag; the
  record/enum early return in `methodCandidates` goes.
- [x] 2.3 Constants and components in `collectMemberFieldTypes`; an interface's receiver table through
  `classFieldsWithInherited`. Array and varargs receivers introduced here, and each enum constant name, enter the own
  receiver table with an empty type, so lookup stops there before inherited fields or type imports (`calls.go:339`).
- [x] 2.4 `ROADMAP.md`: a line for the next release, replacing the #819 limit under #812. `docs/design/code-edges-by-language.md`:
  the record/enum paragraph rewritten for D1 to D4.

## 3. Verification

- [x] 3.1 Rerun the osh-core comparison with the built code; explain any lost link or changed target; post it.
- [x] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [x] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`, one heavy suite
  at a time.

## Review round 1 (REQUEST CHANGES at `36d4ee9`)

- [x] R1.1 An array receiver keeps its name with no target on every path: fields of any type body, constants,
  components, parameters (C-style and varargs), locals and for-each variables (`TestArrayReceiversGiveNoEdge`).
- [x] R1.2 A lambda parameter, inferred or typed, and an instanceof, switch or record pattern variable make the name
  inert in its method (`TestScopedBindingsShadowComponents`).
- [x] R1.3 A nested class, enum, record or interface keeps the enclosing type's receiver names with no target; its own
  fields, parameters and locals win (`TestNestedTypeKeepsEnclosingNames`).
- [x] R1.4 An annotation element is public; an element and a compact constructor render a signature
  (`TestParseFile_TypeMembersAreEntities`).
- [x] R1.5 osh-core rerun, mutation on the new lines, `task lint`, `task verify`, race run of the package.

## Review round 2 (REQUEST CHANGES at `0962b07`)

- [x] R2.1 One rule replaces the per-kind shadowing: a method parameter binds for the whole body; any other name the
  body binds (local, for and for-each variable, resource, catch parameter including multi-catch, lambda parameter,
  pattern variable) that a field, component or enclosing name also has makes the name inert for the whole method,
  unless every such binding is a local whose type resolves to the field's own type. Untyped bindings are inert. A
  nested type's body is its own scope (`TestBlockBindingsMakeAShadowedNameInert`).
- [x] R2.2 The two-parameter lambda control uses `Map.forEach` (`TestScopedBindingsShadowComponents`).
- [x] R2.3 osh-core rerun, mutation on the new lines, `task lint`, `task verify`, race run of the package.

## Review round 3 (REQUEST CHANGES at `5075217`; judge's ruling, owner's choice)

- [x] R3.1 The judge's rule: a parameter takes precedence throughout; each body declaration of a bare name counts once,
  typed or not; a collision with another binding or declaration suppresses the name, import fallback included; a sole
  declaration supplies its own type, none when untyped; a local type's header and body and an anonymous body are their
  own scope (`TestDisjointDeclarationsCollide`, `TestLocalTypeDeclarationsAreTheirOwnScope`).
- [x] R3.2 The owner's choice ("#819: keep same-type links"): colliding declarations that all resolve to one known type
  link through it (`sameTypeCollisionsLink`, one line); an unknown or differing type suppresses.
- [x] R3.3 osh-core against `470fb5d`, every changed link accounted for; mutation, `task lint`, `task verify`, race run.

## 4. Archive

- [x] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
