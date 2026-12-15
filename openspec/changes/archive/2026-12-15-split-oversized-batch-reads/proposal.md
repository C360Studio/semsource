# An oversized batch read is split, and a dependents answer says what it could not read

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:05e9a07b7520

Track: quick (modifies four existing `fusion-gateway` Requirements; no new Requirement, no new reply field, no boot
path, durability or gate file; no `design_paths` are configured).

## Why

#732: `code_impact NewBaseMessage` on the mini (beta.18) lists 73 of 123 semteams callers and `total: 134`. The graph
holds all 123. Dependents load in batches of 50 entities; one batch's reply was 1,122,307 bytes against NATS's
1,048,576-byte limit, was refused as `response_too_large`, and `hydrate` (`processor/code-context/dependents.go`)
skipped all 50. `complete` is `false`, but it is `false` on every answer since #711, and `note` names no failed read,
so the reader cannot tell. By stored sizes, about 95 of 25,251 Go symbols with dependents have such a batch, hiding up
to about 6,700 entries (an estimate; batch order may differ).

The same refusal fails a whole `code_search` (literal seeds), a path, exact-name or ordinary seed read, and leaves doc
links unjudged: each sends many IDs through the same graph client.

## What Changes

- **Split and retry, in the shared graph client.** When a batch entity read is refused as `response_too_large` and
  holds more than one ID, code-context reads each half instead, halving again as needed, and joins the results in
  request order. Every code-context and doc-context read goes through it, the fusion engine's own included. Any other
  failure, and one entity too large on its own, fails as it does today. The batch size stays 50.
- **`note` opens with what a read left out.** When a dependents read left something out, the seed's `note` starts with
  one of these, for every language, before any sentence it carries today:
  - "Dependents that could not be read, so they are missing from entries and total: N."
  - "The read of this symbol's dependents failed, so entries and total do not count them."
  - "The index reported N damaged entities on this read, so dependents may be missing from entries and total."
- The `code_impact` tool description says `note` also names what a read left out.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Split on refusal, rather than only lowering the batch size (recommended: split).** Entities reach 110 KB, so a
  batch small enough to be always safe would be about 9, and every healthy answer would pay for it. With the split,
  only an oversized batch costs extra: 2 more requests when both halves fit.
- **Fix all code-context and doc-context reads, not only dependents (recommended: all).** It is one wrapper in one
  place. A search or lookup that fails today on an oversized batch will answer instead.
- **The signal is a sentence in `note`, not a new field (recommended: note).** Agents already read `note`, and the
  reply gains no field. `total` still counts only the entries that can be paged, so paging is unchanged. A Python, Java
  or TypeScript seed, which has no note today, gets one only when a read left something out.

## Non-goals

- `graph.query.relationships` replies over the limit: that read still fails whole, and the answer now says so.
- Changing when `complete` is `true` (#711), `ui/`, ingestion or stored data. No reseed.
- A size-bounded batch verb in SemEngine.

## Consumers

SemTeams and SemDragon agents through `code_impact`, `code_search`, `code_context` and `doc_context` (MCP and HTTP).
