# Go type dependents say complete: false beside the type-use note — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and the spec delta.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 A healthy read of a Go struct seed with no dependent (the #637 shape) and of a Go named type seed with one
  dependent each return `complete` false together with the type note; a failed read of a struct keeps both.
- [ ] 1.2 Guard: Go interface, function and method seeds on a healthy read keep `complete` true with their notes,
  and a function's paged reply (`next_offset` set) keeps `complete` true; a Go constant keeps true with no note.
- [ ] 1.3 Guard: the flag and the note survive the MCP projection for a Go struct seed.

## 2. Implementation

- [ ] 2.1 `listDependents` sets `Complete` false for a Go struct or named type seed; the `dependents` doc comment
  says which notes change it.
- [ ] 2.2 The `code_impact` description sentence in `processor/mcp-gateway/component.go`.

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/code-context/...
  ./processor/mcp-gateway/...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`) of the new branch are each caught.
- [ ] 3.3 Rerun the existing ManifestPayload inventory against a build containing this change and grade the
  actual replies unchanged with the existing inventory grader; record the build, command and scored result (zero
  wrong assertions) in the PR. #674 covers the full release regrade.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
