# code_changes compares a method with the same type's method: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests that fail on main

- [ ] 1.1 `processor/supersession/versiondiff_test.go`, literal IDs: both rows of #761's table, in both list orders
  (premise: `versiondiff.go:114` keeps one candidate per key); two same-named struct fields; a Java overload deleted.
- [ ] 1.2 The same file: a type declared in another file, moved to another file between versions, and a method with no
  link to its type (build variants).
- [ ] 1.3 `entityid`: the helper gives one result for one instance under two system lengths, cut in neither, one or both,
  and different results for two instances. Literal cases: `A.__init__` and `B.__init__`, and `_get` on two Go types.
- [ ] 1.3a `versiondiff_test.go`: the same two pairs with one changed body: one `changed`, one `unchanged`. Premise: both
  IDs end in the hash of the name (`entityid.go:331`). And a symbol cut in one version only is compared with itself.
- [ ] 1.4 `versiondiff_confirm_test.go`: a miss confirms a method and a TypeScript function; a shortened ID, and a
  whole one whose other ID does not fit, stay unconfirmed. Premise: `versiondiff_confirm.go:187`.
- [ ] 1.5 Same-named entries come out in one order for every input order (premise: `versiondiff.go:182`).
- [ ] 1.6 The link pass: two types' same-named methods give one link each, to the same type's method.

## 2. Implementation

- [ ] 2.1 `entityid`: the helper (D2).
- [ ] 2.2 `correspondence.go`: the key (D1). `versiondiff.go`: the order (D5). `versiondiff_confirm.go`: D4.
- [ ] 2.3 Test fixtures whose IDs put the version in the wrong segment get real IDs; their assertions stay.

## 3. Documents

- [ ] 3.1 `version-change-detection` and `versioned-source-supersession` deltas match what was built.
- [ ] 3.2 `docs/integration/mcp-quickstart.md`, the `code_changes` row: same-named entries and the parameter-type case.
- [ ] 3.3 Once PR #754 has merged: merge `main` and remove its #761 sentences from `README.md` and `ROADMAP.md`.

## 4. Verification

- [ ] 4.1 `task verify` to the end; `-race -tags=integration` on `processor/supersession` and the version-diff and
  supersession tests in `internal/governance`; `scripts/ateam mutate` on the changed code.
- [ ] 4.2 Recount both of the design's tables with the built code.

## 5. Archive

- [ ] 5.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
