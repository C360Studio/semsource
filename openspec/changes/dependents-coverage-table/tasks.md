# `complete: true` only where a coverage table says the index records every use — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 A healthy read of a Go interface, function, method and constant seed, and of a Python class seed, each
  return `complete` false; notes are unchanged (the interface note, the three callable sentences, none for the
  constant and the class).
- [ ] 1.2 A table row marked as recording every use gives `complete` true on a healthy read and false on a failed
  read, a damaged read and a read whose dependent does not hydrate (test-only table override).
- [ ] 1.3 Guard: a Go struct and named type keep `complete` false and the type note; paging, `total` and
  `next_offset` are unchanged.
- [ ] 1.4 Guard: every row that says it records every use names a test that exists (none today).
- [ ] 1.5 The flag survives the MCP projection for a Go function seed.

## 2. Implementation

- [ ] 2.1 The coverage table in `processor/code-context/dependents.go` replaces `seedNote` and `newDependents`'s
  special case; each row's comment names its test.
- [ ] 2.2 The `code_impact` description sentence in `processor/mcp-gateway/component.go`.

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/code-context/...
  ./processor/mcp-gateway/...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`) of the new branch are each caught.
- [ ] 3.3 On the owner's message, rerun the set-2002 inventory against a build containing this change and grade the
  replies with the unchanged grader; record the build, command, wrong assertions (expected 0) and how many
  `code_impact` answers say `complete: false` in the PR.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
