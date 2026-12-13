# Go type dependents say complete: false beside the type-use note

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:eb089133df71

Track: quick (modifies one existing `fusion-gateway` Requirement; no new Requirement, no boot path, durability or
gate file; no `design_paths` are configured).

## Why

#670, from the beta.17 inventory (`scripts/scorecard/results/SUMMARY-beta17-regrade.md`): `code_impact` on a Go
struct or named type returns `dependents.total: 0, complete: true` while functions in the same repository return,
build or register the type. Since #637 the reply carries a note saying exactly those uses are not indexed, so the
flag and the note disagree, and a consumer that reads only `complete` takes the empty list as the whole answer. The
grader counts it as 2 wrong assertions (`ManifestPayload`: semsource misses K1 and K3, semteams' copy misses K5).
Owner decision 2026-12-10 (on #670): fix the product flag, not only the grader.

## What Changes

- Every paged Go struct or named type (`type`) seed's `dependents.complete` is `false`, on healthy and failed
  reads alike, because the type-use note always applies to it. Entries, `total`, `next_offset` and the note are
  unchanged.
- Go functions, methods and interfaces, and every other seed, keep today's `complete` (true unless a read left a
  dependent out), paging included.
- The `code_impact` tool description's "complete false means a read left some out" becomes "complete false means
  some may be missing: a read left some out, or `note` names uses the index does not link".

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The flag follows the note for Go structs and named types only.** An agent asking what depends on such a type
  gets `complete: false`, so it keeps looking (grep, a language server) instead of stopping at a short list.
  Interfaces, functions and methods keep `complete: true` on a healthy read: their notes describe rarer omissions,
  and #670 asks for nothing else. The flag stays false even after #655/#671 add function edges, until a later
  change shows the type note no longer applies.
- **The tool description changes in the same PR.** Otherwise an agent reads `complete: false` on a healthy read as
  a failed read and may retry it. Cost: one sentence in the MCP description every client loads.
- **This PR reruns the inventory against its own build.** Before #670 closes, the existing ManifestPayload
  inventory runs against a build containing this change, and its actual replies are graded unchanged by the
  existing inventory grader; the build, command and scored result (zero wrong assertions) go in the PR. #674 stays
  the full release regrade.

## Non-goals

- New edges for types (#655, #671); notes or flags for other languages or Go `const`/`var` seeds.
- Any grader change; `docs/integration/beta13-adoption-note.md` (a dated release note) stays as written.

## Consumers

SemTeams and SemDragon agents through `code_impact` (MCP); nothing under `ui/` or GraphQL reads `dependents`.
