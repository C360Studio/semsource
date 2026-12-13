# The default docs corpus indexes OpenSpec capability specs

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:3a756334120f

Track: quick (modifies one `retrieval-ranking` Requirement; no new Requirement, exported surface, boot path or gate
file).

## Why

#640. The default docs walk skips all of `openspec/` (`handler/doc/handler.go:196-205`, since #84 / D3), so
`openspec/specs/*/spec.md`, the current truth of each capability, is never ingested. No answer can name the spec that
governs code: the inventory question's spec entries (D1, D5) were found by `grep` and not by SemSource. The harm D3
measured came from `openspec/changes/` (proposals, deltas, archives) outranking the README, not from the specs. The
owner decided on 2026-12-10 (comment on #640): index `openspec/specs` by default, keep `openspec/changes` excluded.

## What Changes

- The docs walk skips `openspec/changes/` (active and archived) instead of all of `openspec/`. `openspec/specs/`
  and any other file under `openspec/` (such as `config.yaml`, which is not a doc extension anyway) follow the
  ordinary rules.
- A watch-enabled docs source drops change events under `openspec/changes/`, so the live watch keeps the same
  corpus as the initial walk. Today the watcher excludes nothing under `openspec/`, so an edited proposal is
  published on watch-enabled deployments.
- The `retrieval-ranking` Requirement *Canonical docs outrank archived planning artifacts* states the narrower
  exclusion and gains a scenario that a capability spec Requirement is retrievable.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Watch follows the walk (recommended).** Edits under `openspec/changes/` stop reaching the graph on
  watch-enabled sources, matching what a restart would ingest. Alternative: leave the watcher alone, which keeps
  today's mismatch where edited proposals enter the corpus until the next restart drops them.
- **Measure before merge on a local stack (recommended).** Once #667 frees this machine, a Tier 0 stack built from
  this branch runs the inventory (D1 and D5 found) and the dogfood doc band (no regression against the beta.17
  regrade on `main`); results go on the pull request. Alternative: merge on unit tests and measure after the next
  release on the mini, which is cheaper now and finds a regression only after it ships.
- **Existing deployments pick the specs up on their next ingest.** No reseed or identity change: the new
  documents get ordinary doc IDs; nothing already stored changes.

## Non-goals

- Demoting or boosting specs by salience; ranking stays the embedding's order.
- Changing the explicit `docs` source path, which can already name `openspec/specs`.
- Indexing `openspec/changes/` in any form.

## Consumers

Agents asking doc and code questions through MCP, HTTP and GraphQL: `doc_context` and the relation passages can
now cite capability specs.
