# Trial a type-checked Go uses index built at ingest, beside the hand resolver

Approved-by: Coby Leuschke (2026-12-13) sha256:36fdef29356a

Track: design (adds `code-call-graph`, `fusion-gateway` and `compose-deployment` Requirements; changes the runtime
image and ast-source's parse path). The direction is #709 D2 B and D3 A, approved by the owner at
`sha256:cf544c819b09` (PR #710, archived `relationship-model-design-read/design.md`); `design.md` holds the trial's.

## Why

#712: the Go hand resolver drops every use it cannot prove, so a constant used in a body, a type built or returned
in a body, and an implementer whose methods take an unaliased external type or a channel have no edge (#671, #703,
#702, #655's K1). Those are 13 key entries of the set-2002 inventory (#669). #709 chose to let Go's own type checker
answer them at ingest, as a trial whose report decides whether #671, #702 and #703 close into the index or resume.

## What Changes

- ast-source loads each Go module under a watch path with Go's package loader after the hand pass and, for every
  package that type-checks, adds checked edges to the entities the hand pass already minted: `calls` at call
  sites, `implements` from the checker's method sets, and a new `uses` edge for every other use of a declaration.
- In a package that type-checks, a hand `calls`, `references`, `embeds` or `implements` edge the checker does not
  confirm is dropped. A package that does not load or check keeps today's edges unchanged.
- A watch edit re-checks its package and republishes every file there whose edges changed; a failed re-check
  restores hand edges across the package. No entity ID changes; a reseed applies the new edges.
- `code_impact` lists `uses` dependents as `used_by`, and each Go seed's note says whether the checker or the hand
  resolver answered for it. `complete` stays `false` for every seed.
- The runtime image carries the Go toolchain. A package that cannot load offline keeps today's edges; nothing fails.
- A PR report gives the 13 entries, hand versus checked edges, seed time, image size and offline behaviour, and says
  pass or fail; a pass needs zero emitted edges `gopls` does not report.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The checker runs inside the existing Go ingest pass, not as a separate writer.** Its edges are published with
  the entities they belong to, so a republish never erases them.
- **Checked uses get their own relationship, and call sites stay calls.** An agent asking what a symbol affects
  sees each checked dependent once, labelled as a caller, an implementer or a user of it.
- **Where the checker and the hand resolver disagree inside a checked package, the checker wins.** Hand edges it
  does not confirm disappear there; packages that fail to check keep every hand edge.
- **The trial never makes an answer say its list is whole, but says who answered.** Every list, constants included,
  stays marked as possibly partial; its note says whether the symbol's package was type-checked, that the old
  resolver's limits apply only to code it still answers for, and that stale importers can point at the wrong target.
- **The one published image gains the Go toolchain; there is no second image.** It grows by the size the report
  measures; offline, a module that needs an uncached dependency gets today's answers and a self-contained one checks.
- **There is no switch to turn the checker off.** It runs wherever the `go` command is on the path.
- **A watch edit re-checks the edited package as a whole.** Every file in it whose answers changed is refreshed; code
  in other packages that uses it can point at the wrong target until it is next edited or reindexed, and says so.
- **Measuring needs the stack slot.** Seed time, image size and the inventory rerun run only on your message, one
  stack at a time; the gopls comparison and the 13-entry check run without a stack.

## Non-goals
- Other languages (#704's TypeScript aliases, Java, Python, Rust); field entities (#705); string literals (#706);
  value tracing (#715); changing any coverage-table row to say the list is whole.
- A gopls sidecar or SCIP reader (#709 D3 B, C); private-module credentials beyond the documented Go variables.

## Consumers

SemTeams and SemDragon agents through `code_impact` (MCP) gain `used_by` dependents; `complete` is unchanged. A
deployment without network or a module cache still checks self-contained modules and serves today's edges elsewhere.
