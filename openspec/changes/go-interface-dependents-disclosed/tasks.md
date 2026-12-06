# Go interface dependents: test implementers listed, the rest disclosed — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and `design.md`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 A struct in `x_test.go` of package `x` (whose production file imports in-repo `b`) declaring `b.I`'s
  methods carries `implements` → `b.I`; a same-package test struct satisfying a production interface of `x` does
  too. Premise: `implements.go:120` refuses non-scan types; `imports.go:115` skips test files.
- [ ] 1.2 Guard: production `references`/`calls`/`implements` of a fixture with test files are byte-identical
  with and without the test files; a `p.T` declared only in `p_test.go` stays base's string. Premise:
  `imports.go:84-86`.
- [ ] 1.3 No edge: an external `x_test` package type; a build-tagged test file's type; a test type whose name
  duplicates a production type; a test type whose signature names a test-declared type. Premise: design D1 A.
- [ ] 1.4 `listDependents` on a Go interface seed returns `note` with `complete` true on a healthy read and
  false on a failed one; a Go function seed and a docs seed carry none. Premise: `dependents.go:150-158`.

## 2. Implementation

- [ ] 2.1 Test-inclusive scan (own cache key) read only by `implementsOf` for a `_test.go` type (design D1 A).
- [ ] 2.2 `dependents.note` from the seed's entity ID (design D2 A); MCP pass-through checked in a
  `code_impact` reply test.
- [ ] 2.3 `docs/design/code-edges-by-language.md` Go Implements cell names test-file types.

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./source/... ./processor/ast-source/...
  ./processor/code-context/... ./processor/mcp-gateway/...`, `task spec:check`, `ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants of the test-file admission and of the note's kind check are each caught.
- [ ] 3.3 Parse semengine `b4def727` (or the mini's head) and report the `implemented_by` set on `Graphable`
  against the issue's 14, test flag per entry.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
