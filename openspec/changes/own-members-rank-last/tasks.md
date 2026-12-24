# code_impact lists a type's outside dependents before its own methods — tasks

## 0. Approval


## 1. Repro (fails on main)

- [x] 1.1 `processor/code-context/own_members_test.go`: a Java `Base` with three methods (one taking and returning
  `Base`) and `Sub extends Base` in another file; a page of 2 starts with `extended_by:Sub`, and every `receiver_of`
  entry is still listed and counted. A Go struct case for the same rule.

## 2. Implementation

- [x] 2.1 `processor/code-context/dependents.go` `page`/`compareDependents`: mark entries whose source has a
  `receiver_of` edge to the seed and sort them after the others inside each test group. Clear of PR #854's lines
  (the coverage note constants).
- [x] 2.2 `openspec validate --all --strict`, `task verify`, `scripts/ateam test-spec --base origin/main`.

## 3. Archive

- [ ] 3.1 Archive the change after the approving review record.
