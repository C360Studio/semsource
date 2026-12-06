# Design

## Context

- `seedNote` (`processor/code-context/dependents.go:176-182`) returns `goInterfaceNote` when the seed handle parses
  (`message.ParseEntityID`) with domain `golang` and type `interface`, else "". `listDependents` sets
  `Note: seedNote(handle)` on the docs lens's no-read branch (`:225`) and at page construction before the neighbors
  read (`:237`); a failed read sets only `Complete = false` (`:241`). `code_impact` passes the page through
  (`processor/mcp-gateway/query_tools.go`; guard `TestCodeImpactDependentsNoteSurvivesProjection`).
- A Go method entity's type segment is `method` (`ast.TypeMethod`; `source/ast/golang/parser.go:300` mints it through
  `NewScopedCodeEntity`), scoped by its receiver type.
- `resolveMethodCall` (`source/ast/golang/methods.go:288-339`) accepts a base ident only when its declaration is the
  enclosing receiver or a parameter field (`:304-306`); a `var` or `:=` local resolves to no edge. That is the
  documented coverage (`openspec/specs/code-call-graph/spec.md`, "Local-variable receiver gives no edge").
- #577's 13 sites at semengine `4c91ebf8` (read, not parsed): 9 after `c, err := NewClient(…)`
  (`natsclient/client.go:306`), 3 after `connectedRequestClient(t)` (`request_handler_root_test.go:19`), 1 after
  `c := tc.c` (`client_close_final_test.go:777`).
- PR #587 (#576, in flight) composes the code path's note as the seed-kind sentence, one space, then
  "This index does not link calls across repositories."; the docs lens branch keeps the kind sentence alone.

## Goals / Non-Goals

Goal: a reader of a Go method's dependents reads, beside `total`, that calls through locals are not recorded.
Non-goals: see the proposal.

## Decisions

### D1 Disclose; keep the receiver rule (ruled: B)

- **A. Type locals by their declaration.** Recovers 9 of 13 by reading; needs a result table and a recursive typer,
  and still leaves 4 absent from a healthy reply. Rejected by the judge.
- **B. A fixed note on Go method seeds (chosen).** No edge changes; one constant and one branch in `seedNote`.

Adopter seam: `note` is already `omitempty` on the wire; Go method pages now carry it. Doing nothing leaves a
healthy, partial list that reads as complete.

### D2 Where the sentence goes (ruled)

`seedNote` returns `goMethodNote` for domain `golang` and type `method`, alongside the interface branch, so both
existing call sites (`:225`, `:237`) carry it and a failed read keeps it, as #575 does. Rejected: `complete: false`
(a permanent limit would read as a failed read; #575 D2); a separate field (a second disclosure field for one
sentence).

### D3 Coexisting with #576's sentence

Whichever of this change and PR #587 merges second joins them as #587 does for interfaces: on the code path a Go
method's note is `goMethodNote + " " + crossRepositoryNote`; the docs lens branch keeps `goMethodNote` alone. Tests
assert the exact note: the Go method sentence alone before #587 lands, the joined value after.

## Risks / Trade-offs

- The note repeats on every Go method page, including methods no local ever calls. The limit holds for all of them.
- Recall is unchanged: an agent still needs `gopls` or a text search for local-receiver callers.

## Migration Plan

Additive, wire-compatible (`note` exists and is `omitempty`). No reindex. Rollback is a revert.

## Open Questions

- None. D1-D2 follow the judge's ruling of 2026-12-06 on PR #586 (comment 7457659481); D3 follows PR #587's design.
