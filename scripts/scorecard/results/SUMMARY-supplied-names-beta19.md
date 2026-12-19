# beta.19 scores without names supplied by hand (#814)

**Without the steps that were handed a symbol name, SemSource's sem\* inventory falls from 59 to 44 of 74 at Tier 0 and
from 58 to 43 at Tier 1. `grep` plus `gopls` falls from 63 to 55.** On OSH the relationship questions fall from 3 to 2 of
6 at Tier 0 and from 4 to 3 at Tier 1, against a fall from 6 to 5 for the baseline.

The published scores and the answer keys are unchanged. Which scores the v1 gate uses is the owner's decision, and this
page does not make it.

**Date:** 2026-12-19. **Source:** the answers saved for #679 and #680, regraded. No stack ran and nothing was measured again.

## The rule

> A name counts as supplied by hand unless the question gives it, or an earlier answer in the same question returned it.

[`supplied-names.py`](../supplied-names.py) applies it to every step of both ways. It drops a step that uses a supplied
name, and grades the rest with the same grader and key. A dropped step teaches later steps nothing, and each way learns
only from its own answers. Every step's verdict, with the text that gave each name, is in
[`supplied-names-steps-beta19.md`](supplied-names-steps-beta19.md).

## Scores

Each cell is published → without supplied names.

| | Baseline | SemSource Tier 0 | SemSource Tier 1 |
| --- | --- | --- | --- |
| **sem\* inventory**, 74 entries | 63 → **55** (74.3%) | 59 → **44** (59.5%) | 58 → **43** (58.1%) |
| **sem\* relationship band**, 7 questions | never run | 4 → **4** | 4 → **4** |
| **OSH inventory**, 13 entries | 12 → **5** (38.5%) | 10 → **3** (23.1%) | 10 → **3** (23.1%) |
| **OSH relationship**, 6 questions | 6 → **5** | 3 → **2** | 4 → **3** |
| OSH relationship, 24 entries | 24 → **20** | 17 → **8** | 19 → **10** |
| Wrong assertions, every set | 0 → **0** | 0 → **0** | 0 → **0** |
| Context, sem\* inventory | 75,017 → **70,934 B** | 208,914 → **183,609 B** | 201,639 → **176,334 B** |
| Context, OSH inventory | 6,033 → **1,646 B** | 25,165 → **15,790 B** | 32,399 → **23,024 B** |
| Context, OSH relationship | 20,134 → **12,898 B** | 124,959 → **100,742 B** | 128,402 → **103,399 B** |

The baseline is `grep` plus `gopls` on sem\* and `grep` plus a Java language server on OSH. It does not depend on the tier.

**The rule cannot test the sem\* band.** Each of its questions is one call and the set records no other wording, so the
symbol in the call is the question. Its 4 of 7 is unchanged for that reason, not because it passed a check.

## Where the entries went

The same steps are dropped at both tiers. Questions not listed lose nothing.

| Question | Names supplied by hand | Baseline | SemSource, both tiers |
| --- | --- | --- | --- |
| I03 | `Enforce`; for SemSource also `SourceRoots` | 9 → 7 of 10 | 10 → 4 |
| I06 | `source_inventory`; for the baseline also `index_interval` | 4 → 2 of 6 | 4 → 3 |
| I07 | `getTriples`; for SemSource also `handleGraphTriples` and `serveGraphTriples` | 11 → 7 of 13 | 10 → 2 |
| OI01 | `replaySpeed`, `replayStream` in the first search, and the three methods after it | 12 → 5 of 13 | 10 → 3 |
| OR03 | `Cloner` | 5 → 5 of 5 | Tier 0 0 → 0, Tier 1 1 → 1 |
| OR04 | for SemSource only, `org.apache.lucene` and `FullTextIndex` | 6 → 6 of 6 | 5 → 0 |
| OR06 | `ModuleUtils.expand` | 4 → 0 of 4 | 4 → 0 |

- **Two suspicions in #814 were wrong.** I04's `DefaultGraphQueryEntitySubject` and I08's `MarkerApprovalPending` are
  fair: the first answer returned both, for both ways.
- **The baseline often earns the name that SemSource was handed.** Its first `grep` prints the line that holds
  `SourceRoots`, `handleGraphTriples` or `FullTextIndex`. SemSource's first answer there is empty (I03), lists tests and one
  other function (I07), or has no Lucene dependency in it (OR04, #807).

## How far the choices move the numbers

| Choice | Effect |
| --- | --- |
| **Order.** Let a later answer give the name, as if the steps were in the best order (`--any-order`) | OR06 returns to 4 of 4 for SemSource, because its last call returns `expand`. Relationship questions become 3 of 6 at Tier 0 and 4 at Tier 1, the published counts. The baseline stays at 5. No inventory score moves |
| **OI01's first search.** Count `replaySpeed` and `replayStream` as guessable from "replay" and "speed" | The baseline returns to 10 of 13, the figure published in [`SUMMARY-osh-rel-beta19.md`](SUMMARY-osh-rel-beta19.md). SemSource stays at 3, since its search for `replaySpeed` finds nothing (#796) |
| **I07's `serveGraphTriples`.** SemSource's first answer lists tests such as `TestServeGraphTriples_BackendError`. Count the name as given | SemSource gains 2 entries. The rule wants the whole name, so the score above does not count them |

## Read these with care

- **They are not what an agent would score.** The steps are fixed, and a dropped step is not replaced by the search an
  agent would try next. The published scores flatter both ways; these are harsh on both.
- **The baseline's loss is partly one unopened file.** Its steps print matching lines and never open a file.
  `runStatusApi.ts` and `sourceManifest.ts`, which its first `grep` names, hold `getTriples` and `index_interval`. With
  those two names its 55 would be 60.
- **Plain words are not counted.** Some sentence queries use words the question lacks, such as "allowlist" in I03 or
  "published" in I01. The step table lists them; the rule covers names only.
- **A server position is judged by its symbol.** Whether an earlier answer also printed the exact line is not checked.

## How to repeat it

```bash
cd scripts/scorecard
./supplied-names.py --steps results/beta19-rel-t?-set2006-inventory.json \
  results/beta19-osh-t?-history-{relationship,inventory}.json
```

It needs Python 3 and `jq`. It replaces `osh-rel/byhand.py`, which checked four written-down names and kept every other
step. `test-matcher.sh` section 18 tests the rule and holds the totals above.
