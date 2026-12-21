# Java type members: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests that fail on main unless marked a guard, in `source/ast/java`

- [ ] 1.1 Entities: the reference-resolution scenario's file, IDs as literals: enum fields, constructors, methods and
  nested types; a record's compact and explicit constructors, static fields, methods and nested types; interface
  constants (public) and annotation elements; none for an enum constant, its body, an accessor or `values()`.
  Premise: `extractEnum`, `extractRecord`, `extractInterface` (`parser.go`).
- [ ] 1.2 Calls on records and enums: `TestParseFile_UnindexedMembersGiveNoCall` turned to the inherited-method scenario
  (own override, inherited default, accessor, `Enum.name()`), in all four layouts it has; `ordinal()`, `values()`,
  `valueOf("X")`, `compareTo`, and `toString()` beside an interface declaring it give no link; an explicit `toString()`
  and `equals(Object)` link; `equals(Point)` beside the implicit one gives none. `TestEnumMembersAreNotCallTargets` and
  `TestCallOnNestedRecordIsInert` change to expect the link. Premise: `methodCandidates` (`calls.go`).
- [ ] 1.3 Constructors: the constructor scenario; an explicit canonical constructor links; a varargs component.
  Premise: `constructorTargetID` (`calls.go`).
- [ ] 1.4 Receivers: the `JSON` scenario; an own constant in a default method; a constant inherited through a
  sub-interface; a record component in a record method. Guard: a plain class field still wins over an inherited
  constant. An explicit record accessor returning `ids.clone()` (`record Batch(UUID[] ids)`, `import java.util.UUID;`)
  and an array constant give no internal or external edge (D3). `JSON.name()` in `enum Format { JSON, XML; … }` with
  `import com.alibaba.fastjson.JSON;` gives no internal or external edge (D4). Premise: `collectMemberFieldTypes`
  (`calls.go`).
- [ ] 1.5 Parity: a type nested in an enum or record binds as a field type inside it (`memberTypes`).

## 2. Implementation

- [ ] 2.1 `extractClass` for all three kinds through `memberBody`; `extractEnum` and `extractRecord` go; compact
  constructors; constants and annotation elements in `extractInterface`.
- [ ] 2.2 `collectTypeMembers` and `memberTypes` through `memberBody`; `addImplicit` and the `implicit` flag; the
  record/enum early return in `methodCandidates` goes.
- [ ] 2.3 Constants and components in `collectMemberFieldTypes`; an interface's receiver table through
  `classFieldsWithInherited`. Array and varargs receivers introduced here, and each enum constant name, enter the own
  receiver table with an empty type, so lookup stops there before inherited fields or type imports (`calls.go:339`).
- [ ] 2.4 `ROADMAP.md`: a line for the next release, replacing the #819 limit under #812. `docs/design/code-edges-by-language.md`:
  the record/enum paragraph rewritten for D1 to D4.

## 3. Verification

- [ ] 3.1 Rerun the osh-core comparison with the built code; explain any lost link or changed target; post it.
- [ ] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [ ] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`, one heavy suite
  at a time.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
