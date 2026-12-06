# Design

## Context

- `listDependents` (`processor/code-context/dependents.go:193`) builds one `dependents` per seed handle
  (`:202`, `:214`) and sets `Complete` false only on a failed neighbors read, a damaged entity or a source that
  did not hydrate (`:218`, `:222`, `:265`); `dependents` (`:150-158`) has no other signal. `code_impact` passes
  the reply through unchanged (`processor/mcp-gateway/query_tools.go:121-140`).
- Go code entity IDs are `<org>.<platform>.<system>.golang.<type>.<instance>`; an interface's type segment is
  `interface` (`implements.go:145`, `ast.TypeInterface`).
- Why the classes are omitted: `scanPackage` skips `_test.go` (`source/ast/golang/imports.go:115`), so
  `implementsOf` refuses test types (`implements.go:120`); candidates are the type's own and imported packages
  and never interfaces (`implements.go:110-112`, `:153-172`, #533 D2); Go references come only from fields, `var`
  types and alias targets (`parser.go:379-389`, `:427-438`, `:452-463`).
- The `code_impact` description already says Go `implemented_by` is partial (`processor/mcp-gateway/component.go:101`).

## Goals / Non-Goals

Goal: a caller reading a Go interface's `total` reads beside it which dependent classes the index omits.
Non-goals: see the proposal.

## Decisions

### D1 Test-file implementers (B, ruled)

Keep the existing Go implementer rule; the note discloses test-file implementers. A (a test-inclusive scan) was
refused: no accepted requirement asks for new edges here.

### D2 Disclosure on Go interface seeds (A narrowed, ruled)

`dependents` gains `note` (`json:"note,omitempty"`). `listDependents` sets the fixed sentence on every seed
whose handle parses as a 6-part ID with domain `golang` and type `interface`, before the neighbors read, so a
failed read keeps it. Every other seed (Go functions, other languages, docs) carries none. Rejected:
`complete: false` on every Go interface (a permanent limit would read as a failed read); description text only
(already present; the dogfood reading shows it is not enough).

Adopter seam: a consumer that ignores unknown fields sees no change; one that wants the caveat reads `note`.

### D3 Recall beyond the ruled candidates (A, ruled)

No repository-wide search, interface-to-interface match or body references.

## Risks / Trade-offs

- The note is static: it says what the index can omit, not whether anything is missing for this seed.
- A handle that does not parse as a 6-part ID gets no note (it was never a Go interface entity).

## Migration Plan

Additive reply field; no identity change, no reseed. Rollback is a revert.

## Open Questions

- None. D1-D3 follow the judge's ruling of 2026-12-06 on PR #584.
