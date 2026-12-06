# Design

## Context

- `listDependents` (`processor/code-context/dependents.go:216`) builds one `dependents` per seed handle with
  `Note: seedNote(handle)`, which is #575's Go interface sentence or "" (`:170-182`). A lens with no impact
  predicates (the docs lens) returns early at `:219-228` without a read; otherwise each seed is built at `:237`,
  before its neighbors read. `Complete` falls only on a failed neighbors read, a damaged entity or a source that did
  not hydrate (`:241`, `:245`, `:288`). `code_impact` passes the reply through (`processor/mcp-gateway/query_tools.go`;
  guard `TestCodeImpactDependentsNoteSurvivesProjection`).
- The code lens's impact predicates are calls, extends, implements, references and embeds
  (`source/fusion/lens/code/code.go:100-108`). Every target of those edges is minted with the parsing source's own
  project: 39 `ast.NewCodeEntity` call sites across 13 parser files, each passing the parser's project. A Go call
  into another module becomes `external:<import path>.<name>` (`source/ast/golang/parser.go:597`), which matches no
  entity and is dropped. So no dependent ever comes from a repository other than the seed's.

## Goals / Non-Goals

Goal: a caller reading a code seed's dependents reads beside them that the index does not link calls across
repositories. Non-goals: see the proposal.

## Decisions

### D1 A note, not `complete: false` (ruled)

`complete` stays the result of reading the graph. `complete: false` on every seed would make a permanent limit read
as a failed read, and retrying a healthy read cannot recover a cross-repository call (#575 D2 rejected the same).

### D2 Every paged code impact seed carries the sentence (ruled)

Every paged code impact seed carries "This index does not link calls across repositories." The sentence remains
present if the dependents read fails. It is set at the existing page construction (`:237`), before the neighbors
read. The docs lens keeps its early return (`:219-228`) and its notes unchanged. No repository count, no flag from
`fuse`: the limit holds at every count, and a count of boot sources would hide a true statement (and miss sources
added after boot).

### D3 One note string that preserves the seed-specific note (ruled)

On the code path, preserve the seed-specific note. If it is nonempty, append one space and "This index does not link
calls across repositories." Otherwise use the cross-repository sentence alone. The seed-specific note stays
`seedNote`'s single decision; this needs only that string and an empty check, so at today's main it yields #575's
sentence plus the suffix on a Go interface and the suffix alone elsewhere, and a Go method sentence from #577 (PR
#586) survives in either landing order. Rejected: two fixed values keyed on the interface check (would drop a method
sentence and duplicate `seedNote`); `notes []string` (breaks the field #575 shipped a day earlier); a separate field.
#575's Requirement changes from "the note is this sentence" to "the note begins with this sentence"; its "other seeds
carry no note" scenario becomes "seeds without a seed-specific note carry the cross-repository sentence alone".

## Risks / Trade-offs

- The note is static: it states the linking limit, not whether any other repository calls the seed.
- Every `code_impact` answer grows by one sentence per seed, including on a one-repository instance.

## Migration Plan

Additive text in an existing optional field; no identity change, no reseed. Rollback is a revert.

## Open Questions

- None. D1-D3 follow the judge's rulings of 2026-12-06 on PR #587; a fresh ruling is due at the revised digest.
