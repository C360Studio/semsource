# #787: a 1,500-byte passage target at Tier 1 (A/B against 2,000)

The default Tier 1 embedding model (`Snowflake/snowflake-arctic-embed-s` through semembed) reads 512 tokens. This A/B
asks whether dividing document prose at 1,500 bytes instead of 2,000, so that more passages fit that window, loses any
graded answer. Decision rule, from the judge's approval on PR #839: no verdict lost on any question in the
`doc-early`, `doc-late`, `discrimination`, `composition` and `loose` bands, a total that does not drop, and no unstable
result counted as a pass.

**Result: identical verdicts on all 36 questions, 34/36 on both sides, no unstable verdict, no question materially
slower. The target is now 1,500 bytes.**

## Setup

- **Machine:** the Intel dev mini (x86_64/Darwin), one isolated compose project (`-p ab787`, loopback ports), the two
  sides run one after the other, `down -v` before and after each.
- **Builds:** local images from `3aa1180` (baseline, main) and `358b118` (candidate: `defaultBounds.ceiling` 1500, the
  only product change). SemEngine alpha.18.
- **Corpus:** dogfood, `git archive 758a805` minus `scripts/scorecard/` (the #678 recipe); `check-discrimination.py` and
  `check-composition.py` pass on it.
- **Config:** [`beta15-tier1/tier1.json`](beta15-tier1/tier1.json). **Provider:** semembed 0.2.1
  (`sha256:22ea57c6…292e`), from the base compose file.
- **Questions:** [`beta16-tier0/questions-v8-d10-86626c0.json`](beta16-tier0/questions-v8-d10-86626c0.json) (v8,
  D10 pinned), repeats 3.
- **Runner:** [`ab787/ab.sh`](ab787/ab.sh) and [`ab787/compose.ab787.yml`](ab787/compose.ab787.yml); their absolute
  paths are this run's scratch directory.

A first baseline attempt with `configs/tiers/tier1-semantic.json` was discarded: that config has no doc source, so
every `doc_context` question errored.

## Scores

| Band | 2,000 (baseline) | 1,500 (candidate) |
| --- | --- | --- |
| code | 6/6 | 6/6 |
| composition | 4/4 | 4/4 |
| discrimination | 1/2 (X02) | 1/2 (X02) |
| doc-early | 3/3 | 3/3 |
| doc-late | 7/7 | 7/7 |
| impact | 2/2 | 2/2 |
| lexical | 3/3 | 3/3 |
| loose | 6/7 (L02) | 6/7 (L02) |
| negative | 2/2 | 2/2 |
| **Total** | **34/36** | **34/36** |
| Entities | 9,478 | 9,604 |

Both misses are the same on both sides and match the beta.19 Tier 1 record (34/36, [#678](SUMMARY-tier0-vs-tier1-beta19.md)):
X02's top node lacks `-p 8083:8083`, and L02 finds none of its expected names. Latency: 36 judged, 0 materially
slower (median 347 ms against 354 ms). Full output in [`ab787/compare.txt`](ab787/compare.txt).

## Passages longer than the model window

Counted with the model's own `tokenizer.json`, truncation off, on each passage's title, a blank line and its body, as
graph-embedding embeds them. Markdown files only; `openspec/changes`, `node_modules` and `scripts/scorecard/results`
excluded; 3,500-byte maximum on both sides.

| Target | This repository at `3aa1180` | SemEngine alpha.18 docs |
| ---: | --- | --- |
| 2,000 | 113 of 2,389 over 512 tokens (4.7%), 1.6% of tokens lost | 216 of 4,147 (5.2%), 2.5% lost |
| 1,500 | 26 of 2,577 (1.0%), 0.6% lost | 55 of 4,531 (1.2%), 1.3% lost |

At 1,500 the remaining passages are mostly Markdown tables (16 of 26 here, 25 of 55 in SemEngine's), whose rows have no
sentence ends, so they are not divided until the 3,500-byte maximum ([#840](https://github.com/C360Studio/semsource/issues/840)),
and identifier-dense prose that runs past 512 tokens under 1,500 bytes (10 here, 28 there). One passage here and ten
there hold a code fence.

## What this does not show

A tie shows no regression on these 36 questions, not better retrieval: no question here targets the end of a passage
over the window. One corpus, one machine, one run per side.
