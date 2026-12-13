# `complete: true` only where a coverage table says the index records every use

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:47a7c9e20ee9

Track: quick (modifies existing `fusion-gateway` Requirements only; no new Requirement, no boot path, durability or
gate file; no `design_paths` are configured). The design decision is #709 D1 A, approved by the owner at
`sha256:cf544c819b09` (PR #710, `openspec/changes/archive/2026-12-13-relationship-model-design-read/design.md`).

## Why

#711: `dependents.complete` says only that the read was healthy (`processor/code-context/dependents.go:313-321`,
`:366`); the per-kind notes never change it (`openspec/specs/fusion-gateway/spec.md:452`, `:556`, `:588`, `:641`)
apart from #670's special case for Go types (`dependents.go:243-246`). The v1 gate and the inventory grader read the
flag as "the list is whole" (`ROADMAP.md:73`; `scripts/scorecard/inventory-grade.jq:47-53`). All six wrong
assertions in the set-2002 run (PR #695) are that mismatch.

## What Changes

- A coverage table keyed by language domain and symbol kind replaces `seedNote` and #670's special case. A row
  carries the note for that kind and whether the index records every use of it; a row may say it does only when a
  named test shows it, and every row's comment names its test.
- `complete` is `true` only when the read was healthy **and** the seed's row says the index records every use. A
  seed with no row, or with a row that does not say so, gets `complete: false`. Notes, entries, `total`,
  `next_offset` and paging are unchanged; a read that leaves a dependent out stays `false` as today.
- The `code_impact` tool description says what `complete: true` now claims.
- A `fusion-gateway` delta reverses "`note` SHALL NOT change `complete`" in the four note Requirements and states the
  rule in "A dependents read that leaves a dependent out says so". No reseed, no ID change.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **No row says the index records every use, so every `code_impact` answer says `complete: false` (recommended).**
  Every Go kind has a note naming uses the index skips (interfaces, types, functions, methods), a Go constant's
  body uses have no edge (#703), and no other language stores body uses (design § Context). An agent therefore
  verifies every list elsewhere until the Go index trial (#709 D2) adds a row with its test. The alternative,
  marking Go interfaces covered because their note describes rare omissions, would keep #702's wrong assertion.
- **The table holds the notes too.** One place says, per language and kind, what the index skips and whether the
  list can be whole, so a future row cannot carry a note that contradicts its flag. The note texts stay as they are.
- **A lens with no impact edges follows the same rule.** A paged impact request on the docs lens lists no
  dependents and now says `complete: false` for a seed without a covering row, as code does; no MCP tool pages it.
- **Verified by a live inventory rerun on this build, on your message.** This machine runs one stack at a time, so
  the set-2002 inventory runs against a build of this change only when you say so; the PR records the build, the
  command, wrong assertions (expected 0) and how many answers say `complete: false`. #674 stays the release regrade.

## Non-goals

- New edges or coverage for any kind (#655, #671, #702-#705, the #709 D2 trial); note text changes.
- Grader changes; `docs/integration/beta13-adoption-note.md` stays as written.

## Consumers

SemTeams and SemDragon agents through `code_impact` (MCP). A client that trusts `complete: true` now sees it never,
which is safe: it treats lists as partial. Nothing under `ui/` or GraphQL reads `dependents`.
