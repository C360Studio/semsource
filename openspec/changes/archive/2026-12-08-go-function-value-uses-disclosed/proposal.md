# Go function and method dependents disclose uses as a value

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:0be9fe1eb864

Track: design (adds a `fusion-gateway` Requirement and modifies #587's Go function and method note Requirement).

## Why

#605, found in the beta.15 dogfood trial on the mini (2026-12-08): `code_impact` on semengine's
`CreateGraphIndexSpatial` returns four callers, all in tests, with `complete: true` and no `note`. Its one production
use is `Factory: CreateGraphIndexSpatial` inside `Register` (`processor/graph-index-spatial/component.go:122`), which
`gopls references` lists. Every semengine component factory is used this way, and so are handlers, callbacks and
table entries. For that whole class the reply says nothing in production depends on the function, and nothing in the
reply admits the gap: a confidently wrong answer under the parity triage rule.

The Go parser links a function or method only from a call expression inside a function or method body
(`source/ast/golang/parser.go:384-388`, `:541`). A use as a value (not called) and a call in a package-level
variable initializer produce no edge.

## What Changes

- Each paged Go function or method seed's dependents carry a `note`, on healthy and incomplete reads alike, that
  begins: "This index links only calls made inside function and method bodies, so it can omit uses as a value (a
  struct field, an argument, a map or slice entry) and calls in package-level variable initializers."
- PR #587 landed first (`c71842a`) with a cross-repository sentence for the same seeds, so per the decision below
  the note is this sentence, one space, then #587's, and #587's requirement now says its sentence ends the note.
- `complete` keeps its meaning. Which edges the index produces does not change: the edge itself is #611 (Backlog).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The admission is the existing `dependents.note`, not `complete: false`.** An agent reading a function's callers
  sees the sentence beside them; `complete: false` keeps meaning "a read lost entries, retry".
- **Methods get it too, not only functions.** A method value (`mux.HandleFunc("/x", s.handleX)`) is the same shape
  as `Factory: CreateX` and is equally unlinked.
- **The sentence also names package-level variable initializers.** `var defaultClient = NewClient()` is unlinked
  for the same reason (no function body), so one clause more keeps the note true for that case too.
- **One note string when PR #587 lands too.** #587 gives the same seeds a cross-repository sentence. Whichever PR
  lands second merges `main`, puts this sentence first and #587's after one space, rewrites its delta to modify the
  other's requirement, and comes back for approval at the new digest.

## Non-goals

- The dependent edge for a use as a value (#611), and calls in package-level initializers as edges.
- Notes for other languages' functions and methods; the `code_impact` description text.
- Any change to `complete`, `linked_by` or the interface note's sentence.

## Consumers

SemTeams and SemDragon agents through `code_impact` (MCP); nothing under `ui/` or GraphQL reads `dependents`.
