# Go interface dependents disclose what the index omits — tasks

## 0. Approval

- [x] 0.1 Owner (or judge) approves `proposal.md` and `design.md`.

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 `listDependents` on a healthy Go interface seed returns the note verbatim with `complete` true.
  Premise: `dependents.go:150-158` has no note. Test: `TestImpactDependentsGoInterfaceCarriesNote/healthy_read`.
- [x] 1.2 A failed neighbors read on a Go interface seed returns `complete` false and the same note.
  Premise: `dependents.go:218` continues before any other field is set. Test: `.../failed_read_keeps_the_note`.
- [x] 1.3 A Go function, a Go struct and a Python class seed carry no note (the struct case kills a mutant that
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

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
