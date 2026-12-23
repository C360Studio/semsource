# TypeScript, JavaScript and Svelte string literals are findable by exact match

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:99a9893b1e77

Track: design (adds a Requirement to `code-reference-resolution` and one to `fusion-gateway`). It reuses #706's
mechanism (PR #723, archived `go-literal-search`) unchanged: the same partition predicates, bounds and search seed.

## Why

#796: `code_search` matches a whole string literal only in Go. `"/graph/triples"` returns 13 Go symbols and nothing
from semteams' UI (`ui/src/lib/services/runStatusApi.ts:21`); `"agent.run.approval-pending"` misses
`deriveRunStatuses` and `createRunStatusStore` (`runStatus.svelte.ts:105`, `:216`); `"/flowbuilder/flows"`, held
only by TypeScript, returns `misses`. A route or wire subject finds the Go half of a contract and silently not the
TypeScript half, so I08's two UI entries are missed.

## What Changes

- The TS/JS parser and the Svelte script parser record, on each entity they mint, the distinct string literals of
  that declaration through `CodeEntity.SetLiterals`, as Go does: function, arrow-function const, method, class (its
  methods' bodies excluded), interface, type alias, enum, const and var. Quoted strings and template literals are
  read with their escapes decoded.
- Statements outside every declaration hold literals too: a `.ts`/`.js` module's top-level statements on its file
  entity, a Svelte script's on its component entity (D3).
- The `code_search` tool text says Go, TypeScript, JavaScript and Svelte instead of "Go only". The lookup, the
  bounds (1-200 bytes, 64 per symbol) and the 256 partitions are unchanged; no entity ID changes; facts appear on
  each file's next publish, everywhere after a reseed.
- On the mini, after the owner allows the stack: the busiest partition's lookup time with the UI corpus added, and
  inventory I07/I08 regraded.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A template literal with `${}` records each static part (recommended).** `` `${base}/flowbuilder/flows` `` then
  finds `"/flowbuilder/flows"`. A part that still carries a query string (`` `${base}/graph/triples?${q}` `` records
  `/graph/triples?`) is not found by `/graph/triples`; that stays a disclosed limit of exact matching. Alternative:
  record only templates without `${}`, which misses the common `${base}/route` shape.
- **Top-level statements belong to the file entity, or in Svelte to the component (recommended).** A Svelte
  component's `onMount(() => fetch("/x"))` and an Express `app.get("/x", …)` then find a holder; Go has no such
  statements, so this adds no rule Go lacks. Alternative: record only declarations, and a Svelte component that
  fetches at the top of its script stays unfindable.
- **The holder is the declaration that spells the literal (recommended, as in Go).** In `runStatusApi.ts` that is
  the constant `TRIPLES_ENDPOINT`, not the function using it; following the constant is `code_impact`'s job.

## Non-goals

- Literals in Svelte markup (`<a href="/x">`, template expressions) and a second `<script context="module">` block:
  the script parser reads one script only. Disclosed in the PR body.
- Java, Python and C/C++ literals (Java's own gap is noted on #796 against #680); substring or case-folded matching
  (osh's `"replayspeed"` vs `"replaySpeed"`); an answer note naming languages not searched.
