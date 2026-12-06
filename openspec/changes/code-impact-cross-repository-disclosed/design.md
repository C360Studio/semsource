# Design

## Context

- `listDependents` (`processor/code-context/dependents.go:216`) builds one `dependents` per seed handle (`:225`,
  `:237`) with `Note: seedNote(handle)`, which is #575's Go interface sentence or "" (`:170-182`). `Complete`
  falls only on a failed neighbors read, a damaged entity or a source that did not hydrate (`:241`, `:245`,
  `:288`). `fuse` calls it once per paged impact request (`component.go:365`); `code_impact` passes the reply
  through (`processor/mcp-gateway/query_tools.go`; guard `TestCodeImpactDependentsNoteSurvivesProjection`).
- The code lens's impact predicates are calls, extends, implements, references and embeds
  (`source/fusion/lens/code/code.go:100-108`). Every target of those edges is minted with the parsing source's own
  project: 39 `ast.NewCodeEntity` call sites across 13 parser files, each passing the parser's project. A Go call
  into another module becomes `external:<import path>.<name>` (`source/ast/golang/parser.go:597`), which matches no
  entity and is dropped. So no dependent ever comes from a repository other than the seed's.
- `Component.sourceSystems` (`component.go:67`) is the lens's complete boot source set (`config.go:10`), the same
  list `repository` is checked against (`repository.go:77-82`) and NL retrieval is scoped to (`component.go:445`).
  A dependent's `repository` is its entity's system segment (`repository.go` `systemOf`).

## Goals / Non-Goals

Goal: a caller reading a seed's dependents on a multi-repository instance reads beside them that other
repositories' callers are not linked. Non-goals: see the proposal.

## Decisions

### D1 A note, not `complete: false` (recommended: note)

`complete: false` on every seed of a multi-repository instance would make a permanent limit read as a failed read
and erase the retry signal (#575 D2 rejected the same). The note leaves `complete` untouched.

### D2 Only when the code lens has more than one boot source system (recommended)

`fuse` passes `crossRepository := c.lensKind == "code" && len(c.sourceSystems) > 1` to `listDependents`, which
appends the sentence to every seed's note, set at construction so a failed read keeps it. Alternatives: every code
seed always (rejected: on a one-repository instance there is no other indexed repository, so the sentence is noise);
only seeds some other repository could import (rejected: needs the cross-repository resolution #581 builds).

### D3 One note string (recommended)

`note` stays one string: the Go interface sentence, a space, then this sentence, via a small join that drops empty
parts. Alternatives: `notes []string` (rejected: breaks the field #575 shipped a day earlier); a separate
`cross_repository` field (rejected: a second disclosure field for consumers to learn, for one fixed sentence).
#575's Requirement changes from "the note is this sentence" to "the note begins with this sentence", and its
"no other seed carries a note" scenario is restricted to single-repository instances.

## Risks / Trade-offs

- The note is static: it says other repositories' callers are not linked, not whether any exist.
- Sources added at runtime outside the boot set do not count toward D2; they are equally outside `repository`
  and the default NL scope today.
- A repository indexed as several AST `watch_paths` projects counts as several repositories, matching the
  `repository` value every dependent already carries.

## Migration Plan

Additive text in an existing optional field; no identity change, no reseed. Rollback is a revert.

## Open Questions

- D1-D3 above, each with its recommended option. Approving accepts all three.
