# Java nested types: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval.

## 1. Tests that fail on main unless marked a guard, in `source/ast/java`

- [x] 1.1 Entities: a record, an annotation and an interface's class, interface, enum, record and annotation, and a
  top-level annotation holding an annotation that holds an enum. Each has its kind, its container and a literal ID;
  each container lists it; a type in an interface is public. Guard: the IDs of a class's nested class, interface and
  enum do not change. Premise: `extractClassBody` and `extractInterface` (`parser.go`).
- [x] 1.2 Links: a field, parameter and return naming a nested record, an interface's enum (from the interface, an
  implementer in the same and another file, and a sub-interface) and a nested annotation. Two cases in
  `type_scope_test.go` that expect no link change. Premise: `memberType.entity` (`type_scope.go`).
- [x] 1.3 Guard: a name inherited from both a class and an interface gives no link, now that both are entities.
- [x] 1.4 Calls: a call to a method of a class declared in an interface resolves to that method's own ID; a static-style
  call on a nested record gives no edge, also when a sibling file declares a class of the record's name.

- [x] 1.5 Review round 1: a member type's bare name in a call binds only in its scope
  (`TestParseFile_MemberTypeNamesStayInScope`). Premise: `resolveClass` (`calls.go:368`).
- [x] 1.6 Review round 2: no call link where a type's own members are not indexed
  (`TestParseFile_UnindexedMembersGiveNoCall`). Premise: `methodCandidates` (`calls.go:489`).

## 2. Implementation

- [x] 2.1 One table from declaration node to kind, read by `extractTopLevelNode`, `extractClassBody`, `extractInterface`,
  `extractLocalKinds`, `collectTypeMembers` and `memberTypes`; `memberType.entity` goes.
- [x] 2.2 `ROADMAP.md`: a line for the next release.
- [x] 2.3 Calls use the nearest-scope lookup; a record or enum receiver has no candidates.
- [x] 2.4 `docs/design/code-edges-by-language.md` states the limit on records and enums.

## 3. Verification

- [x] 3.1 Rerun the osh-core comparison with the built code, with parse time, and post it on the PR.
- [x] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor, the same-depth check included.
- [x] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration` on the touched packages.
- [x] 3.4 File the issue the second decision names, for the judge to place. Filed as #819.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
