# Go interface dependents disclose what the index omits — tasks

## 0. Approval

- [x] 0.1 Owner (or judge) approves `proposal.md` and `design.md`.

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 `listDependents` on a healthy Go interface seed returns the note verbatim with `complete` true.
  Premise: `dependents.go:150-158` has no note. Test: `TestImpactDependentsGoInterfaceCarriesNote/healthy_read`.
- [x] 1.2 A failed neighbors read on a Go interface seed returns `complete` false and the same note.
  Premise: `dependents.go:218` continues before any other field is set. Test: `.../failed_read_keeps_the_note`.
- [x] 1.3 Guard (passes on main): a Go function, a Go struct and a Python class seed carry no note (the struct case kills a mutant that
  matches the language only; a TypeScript interface one that matches the kind only). Premise: design D2.
  Test: `TestImpactDependentsOtherSeedsCarryNoNote`.
- [x] 1.4 Guard (passes on main): a `code_impact` reply carries the note through the MCP gateway unchanged.
  Premise: `query_tools.go:121-140`. Test: `TestCodeImpactDependentsNoteSurvivesProjection`.

## 2. Implementation

- [x] 2.1 `dependents.note` (`omitempty`) set from the seed handle's domain and type segments (design D2).

## 3. Verification

- [x] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/code-context/...
  ./processor/mcp-gateway/...`, `task spec:check`, `ateam test-spec --base origin/main`.
- [x] 3.2 Overlay mutants of the note's domain and type checks are each caught.

## 4. Review round 1 (REQUEST CHANGES at b914004)

- [x] 4.1 The docs lens's no-read branch keeps a Go interface seed's note, with no read made. Premise:
  `dependents.go:225` built the page without it. Test: `TestImpactDependentsLensWithoutImpactPredicatesKeepsInterfaceNote`.
- [x] 4.2 Task 1.3 labelled a guard. Correction to `proposal.md` § Why, left unedited because the edit would make the
  judged digest stale (`sha256:a1844e5163bf`): `complete: false` means a read left some out; no read did, so it is
  true. The spec delta and the code use that polarity.

## 5. Archive

- [x] 5.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
