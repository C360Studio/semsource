# code_impact says callers in other indexed repositories are not linked — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and `design.md`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 `listDependents` with the cross-repository flag on a healthy Go function seed returns the sentence as
  `note` with `complete` true. Premise: `dependents.go:225,237` set only `seedNote`. Test:
  `TestImpactDependentsCrossRepositoryNote/healthy_read`.
- [ ] 1.2 With the flag, a failed neighbors read keeps the note with `complete` false. Premise: `dependents.go:241`
  continues after construction. Test: `.../failed_read_keeps_the_note`.
- [ ] 1.3 With the flag, a Go interface seed's note is the interface sentence, one space, the cross-repository
  sentence. Test: `.../go_interface_carries_both`.
- [ ] 1.4 `fuse` sets the flag only for the code lens with more than one source system: two systems on the code
  lens yield the note; one system, or two on the docs lens, yield none (the one-system and docs cases are guards).
  Premise: design D2. Test: `TestFuseCrossRepositoryNoteFollowsSourceSystems`.
- [ ] 1.5 Guard (passes on main): existing no-note and Go-interface-note tests keep passing with the flag off.

## 2. Implementation

- [ ] 2.1 `listDependents` takes the cross-repository flag and appends the sentence to every seed's note at
  construction; `fuse` computes the flag (design D2, D3).

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/code-context/...
  ./processor/mcp-gateway/...`, `task spec:check`, `ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (flag ignored, flag forced on, `> 1` as `> 0`, lens check dropped, sentence dropped on
  the Go interface path) are each caught.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
