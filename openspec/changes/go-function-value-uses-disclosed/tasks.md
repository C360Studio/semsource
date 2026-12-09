# Go function and method dependents disclose uses as a value — tasks

## 0. Approval

- [x] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the spec delta.
- [ ] 0.2 Owner (or judge) re-approves after the D4 join (PR #587 landed first, `c71842a`).
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 A healthy read of a Go function seed returns `complete` true and a note beginning with the sentence.
  Premise: `seedNote` returns `""` for type `function`. Test: `TestImpactDependentsGoCallablesCarryValueUseNote`.
- [x] 1.2 The same for a Go method seed, and a failed read keeps the note with `complete` false.
- [x] 1.3 Guard: a Go struct, a TypeScript function and a Python class seed carry no note (kills a mutant matching
  the type only, and one matching the language only); the Go interface note is unchanged.
  Test: `TestImpactDependentsOtherSeedsCarryNoNote` (Go function case moves to 1.1).
- [x] 1.4 Guard: the note survives the MCP projection for a Go function seed.

## 2. Implementation

- [x] 2.1 `goValueUseNote` constant and the `seedNote` case for `function` and `method` (design D1-D3).

## 3. Verification

- [x] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/code-context/...
  ./processor/mcp-gateway/...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [x] 3.2 Overlay mutants (`scripts/ateam mutate`) of the new type case are each caught.
- [x] 3.3 If PR #587 has landed: merge `main`, join the sentences (design D4), add the MODIFIED delta, re-approve.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
