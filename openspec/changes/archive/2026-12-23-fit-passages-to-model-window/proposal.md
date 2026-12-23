# Most document passages fit what the default Tier 1 model reads

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:811d808fd0a4

Track: quick (modifies one existing `doc-passage-chunking` Requirement; no new Requirement, exported name, boot path,
durability or gate file; no `design_paths` are configured).

## Why

#787: the default Tier 1 embedding model (`snowflake-arctic-embed-s` through semembed) reads 512 tokens, about 2,000
characters of prose. A passage past that is embedded from its opening only, so a semantic search for its end can miss.
Tier 0 word search is unaffected. Measured with the model's tokenizer after #779 (3,500-byte hard maximum): 5.2% of
Markdown passages here and 5.9% in SemEngine's docs run over at today's 2,000-byte target; at 1,500 bytes, 1.9% and
2.1%. No real missed query has been measured, and the spec promises position never excludes text from the index.

## What Changes

- A Tier 1 scorecard A/B on this machine: today's splitter against the 1,500-byte target, one fixed corpus, fresh
  graph each side, the same `questions.json`.
- If the 1,500-byte side loses no verdict in the doc bands (`doc-early`, `doc-late`, `discrimination`,
  `composition`, `loose`) and its total is not lower, the target becomes 1,500 bytes (one constant). Otherwise it
  stays 2,000.
- Either way, the Tier 1 docs (`configs/tiers/README.md`, Tier 1 status) state the model's 512-token window and the
  measured share of passages longer than it, and the spec's Purpose carries the same number. The rest are mostly code
  fences kept whole by design; they are disclosed, not chased.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Candidate: 1,500-byte target with the 3,500-byte maximum kept (recommended), or also a 1,500-byte maximum.**
  A 1,500 maximum also cuts code fences between 1,500 and 3,500 bytes into pieces, for 0.3 points more; not worth
  splitting ordinary code samples.
- **Model: keep `snowflake-arctic-embed-s` (recommended), or try a longer-window default.** A longer window costs
  memory and time per text on every Tier 1 host; the issue's own options rank it last.
- **Decision rule above (recommended), or bring the numbers back to you first.** The rule lets the PR ship on the
  measurement without a second approval round.
- **A live stack on the mini (needed for the DoD).** Two sequential cold seeds of the dogfood corpus in an isolated
  compose project on high ports, `down -v` after each; the issue's Done-when requires a Tier 1 scorecard run.

## Existing stores

No reseed and no configuration change. At the next start, documents whose passages move are re-split; passage IDs are
positions, so an ID after a moved cut holds new text and is re-embedded; a document with more passages gets new IDs at
the end. About 7% more passages (2,308 to about 2,464 here).

## Non-goals

- The 400-byte floor, the 3,500-byte maximum, graph-embedding's `max_text_len`, code and config entities.
- Making every passage fit 512 tokens; a per-model or configurable target.

## Consumers

SemTeams and SemDragon agents through `doc_context` and `graph_search` at Tier 1.
