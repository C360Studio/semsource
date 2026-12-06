# code_impact says the index does not link calls across repositories — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and `design.md`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 `listDependents` on the code lens, healthy read, free Go function seed (one boot repository): `note` is the
  cross-repository sentence alone, `complete` true. Premise: `dependents.go:237` sets only `seedNote`, "" here.
  Test: `TestImpactDependentsCrossRepositoryNote/healthy_read`.
- [ ] 1.2 A failed neighbors read keeps that note with `complete` false. Premise: `dependents.go:241` continues
  after construction. Test: `.../failed_read_keeps_the_note`.
- [ ] 1.3 A Go interface seed's note is #575's sentence, one space, the cross-repository sentence, on healthy and
  failed reads. Premise: `seedNote` returns #575's sentence alone. Test: update
  `TestImpactDependentsGoInterfaceCarriesNote`.
- [ ] 1.4 A Go struct and a Python class seed (no seed-specific note) carry the cross-repository sentence alone.
  Test: update `TestImpactDependentsOtherSeedsCarryNoNote` (renamed to match).
- [ ] 1.4a A Go method seed (`(*Client).SubscribeForRequests`), on healthy and failed reads: `note` ends with the
  cross-repository sentence and begins with `seedNote(handle)` (empty at main; #577's sentence if it lands first),
  so the test holds in either landing order. Test: `TestImpactDependentsCrossRepositoryNote/go_method_keeps_its_note`.
- [ ] 1.5 Guard (passes on main): the docs lens's no-read branch carries no cross-repository sentence and keeps a Go
  interface's #575 sentence alone. Test: `TestImpactDependentsLensWithoutImpactPredicatesKeepsInterfaceNote`.
- [ ] 1.6 Guard: the note survives the MCP projection. Test: update `TestCodeImpactDependentsNoteSurvivesProjection`.

## 2. Implementation

- [ ] 2.1 `crossRepositoryNote` constant. On the code path (`dependents.go:237`), preserve the seed-specific note.
  If it is nonempty, append one space and "This index does not link calls across repositories." Otherwise use the
  cross-repository sentence alone (design D2, D3).

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/code-context/...
  ./processor/mcp-gateway/...`, `task spec:check`, `ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (sentence never set on the code path, set only after a successful read, seed-specific
  note dropped from the combined value, separator lost, cross-repository sentence added on the docs branch) are each
  caught.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
