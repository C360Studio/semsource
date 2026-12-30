# #847: why Tier 0 lost I01 D2 and I08 D1

**The 1,500-byte passage target (#787, PR #839) is the cause.** The same code with only that target put back to 2,000
finds both entries again and scores 61 of 74 on the sem\* inventory at Tier 0, against 59. The mark is 60. No other entry
changes, and there are 0 wrong assertions.

**Decision (owner, 2026-12-29): go back to 2,000 bytes.** At Tier 1 that build scores 60 of 74, the same entries as
beta.20, so the inventory reaches its mark at both tiers. At Tier 1 it does so with no entry to spare.

**Date:** 2026-12-29/30 (UTC). **Machine:** the Intel Mac mini, one stack at a time, each from an empty store, one run per tier.

## The comparison

| Leg | Target | sem\* inventory, Tier 0 | I01 D2 | I08 D1 |
| --- | --- | --- | --- | --- |
| beta.20 ([#922](SUMMARY-gate-beta20.md)) | 1,500 B | 59 | missed | missed |
| this run: `main` at 351104fc, target changed and nothing else | 2,000 B | **61** | found, word rank 37 | found, word rank 36 |

`main` at 351104fc has the same product code as beta.20. The relationship band stays at 4 of 7. Verdicts are in
[`compare.txt`](probe847/compare.txt), and the first 100 word-search results of each doc step in
[`lexical100.jsonl`](probe847/lexical100.jsonl).

**The SemEngine pin is not the cause.** The #796 run lost both entries on alpha.18, the pin beta.19 used, and
`graph/lexical` and `pkg/fusion` differ between alpha.18 and v0.1.0-beta.1 only in test files.

### Tier 1

| Leg | Target | sem\* inventory | Wrong | Relationship band |
| --- | --- | --- | --- | --- |
| beta.20 | 1,500 B | 60 | 0 | 4 of 7 |
| this change (PR #932) | 2,000 B | **60** | 0 | 4 of 7 |

Every entry has the same verdict on both sides. I01 D2 and I08 D1 stay missed at Tier 1, as they were on beta.19. No call
is materially slower ([`compare.txt`](probe847/tier1/compare.txt)).

## What an existing store needs

Read from the code, not run on a kept store.

- **It starts without a reseed.** Every document is published again at boot, and a passage's ID is its path and number, so
  passages with the same number are overwritten.
- **A document that now has fewer passages leaves its last ones behind.** The sweep after the seed marks them stale. That
  lowers their rank but keeps them in the word index, where they can still take some of the 40 places. A filesystem doc
  source with `watch: false` sends no sweep, so there they stay current and repeat text. Object-store Markdown is swept
  whether it watches or not.
- **So reseed from an empty store** a store written at 1,500 bytes (beta.20, or `main` since #839). The scores here are
  from empty stores. beta.19 and earlier already need a clean reseed for beta.20.

## Why a smaller target loses them

`doc_context` ranks at most 40 candidates (`resolveLimit` in SemEngine's `pkg/fusion`), whatever `limit` asks for. At
1,500 bytes a long document becomes more passages, and those that match the question take more of the 40 places. Both
lost passages are under 1,500 bytes and did not change: they were pushed down.

- **I08 D1:** one file, semteams' `053-adoption-plan.md`, holds 21 of the 40 places even at 2,000 bytes.
- **I01 D2:** no file holds more than 4. It is pushed out by a few places among many documents.

**The margin is thin at either target:** 3 and 4 places inside the window at 2,000 bytes.

## What each target costs

Ranks here are from an offline model: this repository's doc handler and SemEngine's word index over the same corpus, with
code declarations and commits added to approximate the rest of the live index. At 1,500 bytes it shares 34 to 37 of about
39 passages with the live answer on four of the six doc steps. It puts I01 D2 at 34 where the live run missed it, so it
shows direction, not the exact place. Tokens are counted with the default Tier 1 model's own vocabulary, over the corpus's
Markdown passages, title included.

| Target | I01 D2 rank | I08 D1 rank | Passages over the model's 512 tokens | Tokens the model never reads |
| ---: | ---: | ---: | --- | --- |
| 1,500 (beta.20) | 34 | 43 | 178 of 9,440 (1.9%) | 1.7% |
| 1,600 | 31 | 40 | 222 of 9,210 (2.4%) | 1.9% |
| 1,700 | 31 | 38 | 308 of 8,992 (3.4%) | 2.1% |
| 1,800 | 30 | 36 | 402 of 8,813 (4.6%) | 2.4% |
| 2,000 (beta.19, and now) | 30 | 36 | 599 of 8,534 (7.0%) | 3.3% |

A cap on passages per document was modelled too, at 1,500 bytes. Ten per document moves I08 D1 from 43 to 29 and leaves
I01 D2 where it is.

## Not covered

- **The dogfood and OSH corpora.** Neither was rerun at 2,000 bytes. #839's own A/B tied at 34 of 36 on dogfood.
- **A kept store.** See above.
- **Run-to-run variance.** One run per side, and Tier 1 is exactly at the mark.
- **1,600 to 1,800 bytes on a live stack.** Only modelled. The model's code is not committed.

## How it ran

[`run-legs.sh`](tier0-vs-tier1-beta19/run-legs.sh), leg `rel-t0`, with the beta.20 overlay. The image was the beta.20 image
with its binary replaced by one built from 351104fc with `defaultBounds.ceiling` at 2000. Ready after 16 min 52 s; free
disk was 11.6 GiB at its lowest. The stack and its volume were removed.

Tier 1 was leg `rel-t1`, with the image built the same way from this change (4d3d7c83). Ready after 63 min 9 s; free disk
was 12.0 GiB at its lowest. Evidence is in [`probe847/tier1/`](probe847/tier1/). Both stacks, their volumes and images
were removed.
