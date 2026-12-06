# Go method dependents disclose calls through local-variable receivers — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and `design.md`. Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 `code_impact` on a healthy Go method seed returns the sentence in `note` with `complete` true and its
  indexed callers. Premise: `seedNote` (`dependents.go:176-182`) returns "" for type `method`.
  Test: `TestImpactDependentsGoMethodCarriesNote/healthy_read`.
- [ ] 1.2 A failed neighbors read on a Go method seed returns `complete` false and the same note. Premise:
  `dependents.go:241` continues after construction. Test: `.../failed_read_keeps_the_note`.
- [ ] 1.3 The docs lens's no-read branch keeps a Go method's sentence. Premise: `dependents.go:225`.
  Test: `.../docs_lens_keeps_the_note`.
- [ ] 1.4 Guard (passes on main): a Go function, a Go struct, a Python method and a TypeScript method carry no
  local-receiver sentence (the Python and TypeScript methods kill a check of the type segment alone; the Go function
  one of the domain alone), and a Go interface keeps its own sentence without it.
  Test: extend `TestImpactDependentsOtherSeedsCarryNoNote`.
- [ ] 1.5 Guard: the Go method note reaches the agent through the MCP projection byte for byte.
  Test: extend `TestCodeImpactDependentsNoteSurvivesProjection`.

## 2. Implementation

- [ ] 2.1 `goMethodNote` constant; `seedNote` returns it for domain `golang` and type `method` (design D2). When
  PR #587 has merged first, merge `main` and compose its cross-repository sentence after it on the code path
  (design D3); update 1.1-1.5's expected values to the joined text.

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/code-context/...
  ./processor/mcp-gateway/...`, `task spec:check`, `ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (method branch removed, domain check dropped, type check dropped, note set only after a
  successful read) are each caught.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
