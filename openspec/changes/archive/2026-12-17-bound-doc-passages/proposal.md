# No document passage is longer than the text Tier 1 embeds

Approved-by: Coby Leuschke (2026-12-17) sha256:c4f677166365

Track: quick (modifies two existing `doc-passage-chunking` Requirements; no new Requirement, exported name, boot path,
durability or gate file; no `design_paths` are configured).

## Why

#779: at Tier 1, graph-embedding embeds the first 4,000 characters of an entity: its title, a blank line, then its
body. A passage past that loses its end from semantic search. The splitter's limit is 6,000 bytes, and some passages
escape even that. Reproduced on main `47acea1`:

- A section holding a code fence or a `KEY=VALUE` block returns the text around it unsplit, at any size.
- One 9,000-byte line inside a fence stays whole: the line cutter never cuts inside a line.
- In a divided `KEY=VALUE` block, comment and blank lines between two key groups land in no passage. They are missing
  from both tiers, word search included. The issue does not name this one; it is in the function being fixed.

Passages whose title and body exceed 4,000 characters: 15 of 6,391 in this repository, 99 of 20,354 in SemEngine's.

## What Changes

- Every split path applies the size rules: prose splits at the 2,000-byte target, a fence stays whole up to the hard
  maximum, and a line longer than the maximum is cut between characters.
- The hard maximum drops from 6,000 to 3,500 bytes, leaving 498 characters for the title (longest seen on a passage
  over 2,000 bytes: 230).
- Comment and blank lines between key groups join the group that follows them.
- Comments and docs that say "8,000, not configurable" state the real cut.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Lower our maximum, or raise graph-embedding's `max_text_len` (recommended: lower ours).** Code fences between
  3,500 and 6,000 bytes are now cut in two or more. Raising the cap instead would re-embed the code entities it cuts
  too, and gain nothing with the default model, which stops reading earlier (next point).
- **Leave the embedding model's own limit to a follow-up issue (recommended: follow-up).** The default model reads 512
  tokens, about 2,000 characters of prose. With its tokenizer, 120 of 2,308 Markdown passages here (5.2%) and 237 of
  4,092 in SemEngine's docs (5.8%) run past that, losing 3% to 4% of the text from semantic search. This change barely
  moves that. Fixing it means a smaller target size, which moves most passage boundaries and needs a scorecard
  comparison: at 1,500 bytes about 2% of passages still run over. On approval I file the issue with these numbers; you
  or the judge place it, and the spec names it as a known limit.
- **Fix the dropped `KEY=VALUE` comments here (recommended: here).** The alternative is a separate issue.

## Existing stores

No reseed and no configuration change. Documents are re-read at the next start; only passages whose text changed are
embedded again. A document that gains passages gets new entities at the end of its numbering, and no ID is removed.
Because a passage ID is a position, an ID after a new cut then holds the text that follows that cut.

## Non-goals

- The 2,000-byte target and 400-byte floor; `max_text_len`; code, config and commit entities.
- A title over 498 characters on a passage near the maximum. None was seen; the limit is marked in the code.

## Consumers

SemTeams and SemDragon agents through `doc_context` and `graph_search`, at Tier 1; both tiers for the comment fix.
