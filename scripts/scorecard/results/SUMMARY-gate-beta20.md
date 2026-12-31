# The v1 gate on the released beta.20 image (#922)

**The gate is not passed.** The sem\* inventory reaches its mark at Tier 1 (60 of 74) and misses it by one entry at Tier 0
(59). The relationship band stays at 4 of 7 against 5, and the OSH inventory at 10 of 13 against 11, at both tiers.
SemSource still costs 2.8 to 2.9 times the baseline's bytes on the sem\* inventory. No answer is confidently wrong, and
neither regression set moved.

Tier 0 is word search only, the default. Tier 1 adds vector search through semembed.

**Date:** 2026-12-29 (UTC). **Machine:** the Intel Mac mini (i7-8700B, x86_64/Darwin), one stack at a time, each from an
empty store, one run per leg. **Image:** v1.0.0-beta.20,
`ghcr.io/c360studio/semsource@sha256:f7bd0db7228d4b32e9a727e5359a4e05d730e29bfb5c5d55fc436b9421b420a9`, pulled by digest.
**Before:** the beta.19 figures of [#678](SUMMARY-tier0-vs-tier1-beta19.md), [#679](SUMMARY-rel-set2006-beta19.md) and
[#680](SUMMARY-osh-rel-beta19.md), on the same machine, corpora, questions and keys.

## Scores against the marks

Each cell is beta.19 → beta.20. The baseline is `grep` plus `gopls` on sem\* and `grep` plus a Java language server on OSH.

| | Mark | Baseline | Tier 0 | Tier 1 |
| --- | --- | --- | --- | --- |
| sem\* inventory, 74 entries | 60 | 63 | 59 → **59** (79.7%), short by 1 | 58 → **60** (81.1%), **met** |
| sem\* relationship band, 7 questions | 5 | not run | 4 → **4**, short by 1 | 4 → **4**, short by 1 |
| OSH inventory, 13 entries | 11 | 12 | 10 → **10** (76.9%), short by 1 | 10 → **10**, short by 1 |
| OSH relationship, 6 questions | none set | 6 | 3 → **4** | 4 → **5** |
| the same, 24 entries | | 24 | 17 → **19** | 19 → **20** |
| Wrong assertions, every set | 0 | 0 | 0 → **0** | 0 → **0** |
| Context, sem\* inventory | under 75,017 B | 75,017 B | 208,914 → **215,162 B** | 201,639 → **207,339 B** |
| Context, OSH inventory | under 6,033 B | 6,033 B | 25,165 → **27,683 B** | 32,399 → **34,811 B** |
| Context, OSH relationship | under 20,134 B | 20,134 B | 124,959 → **158,096 B** | 128,402 → **161,295 B** |
| Dogfood regression, 36 questions | no loss | | 33 → **33** | 34 → **34** |
| OSH regression, 13 questions | no loss | | 13 → **13** | 13 → **13** |
| the same, OSH with its git history | no loss | | 12 → **12** | 13 → **13** |

- **Dogfood's extra point at Tier 1 is still a grader coincidence.** L07 passes on the word "excluded" in an unrelated test
  at rank 8; the file that answers it, `handler/excludes.go`, is returned at neither tier. These scores are question set v8.
  Set [v9](../README.md#comparability--read-this-before-quoting-a-number) closes that hole, and gives
  these same answers 33 at both tiers, and beta.19's too (#794).
- **Zero wrong assertions proves less on OSH.** Only a list returned as complete can count as wrong.
- **The byte marks are row 2 of the gate** (#923). The baseline's bytes are a floor: files an agent would then open are not
  charged.
- **`code_impact` on Java is what grew on OSH.** Its four calls in the relationship set carry 30,373 of the 33,137 B added at
  Tier 0.

## Without names supplied by hand

The same answers regraded by [`supplied-names.py`](../supplied-names.py), which drops each step that uses a symbol name
neither the question nor an earlier answer gave (#814). Every step's verdict is in
[`supplied-names-steps-beta20.md`](supplied-names-steps-beta20.md). Each cell is as graded → without supplied names.

| | Baseline | Tier 0 | Tier 1 |
| --- | --- | --- | --- |
| sem\* inventory, 74 entries | 63 → **55** | 59 → **44** | 60 → **45** |
| sem\* relationship band, 7 questions | not run | 4 → **4** | 4 → **4** |
| OSH inventory, 13 entries | 12 → **5** | 10 → **3** | 10 → **3** |
| OSH relationship, 6 questions | 6 → **5** | 4 → **2** | 5 → **3** |
| the same, 24 entries | 24 → **20** | 19 → **10** | 20 → **11** |

The band's figure is unchanged because each of its questions is one call, which the rule cannot test.

## What moved since beta.19

| Set | Tier 0 | Tier 1 |
| --- | --- | --- |
| sem\* inventory | gained I08 U1 U2; lost I01 D2, I08 D1 | gained I08 U1 U2 |
| OSH relationship | gained OR03 B1, OR04 B1 | gained OR04 B1 |
| All other sets | nothing | nothing |

- **I08 U1 and U2** are the UI's holders of `agent.run.approval-pending`, found since `code_search` matches TypeScript and
  Svelte literals (#796).
- **OR04 B1** is Lucene's `embeddedApi` dependency, ingested since #807. It makes OR04 whole. **OR03 B1** is the cloning
  library's dependency, no longer crowded out by commits (#809).
- **I01 D2 and I08 D1 are a Tier 0 loss only.** Tier 1 already missed both on beta.19, before the doc splitter changed.

The full list, between releases and between tiers, is in [`verdicts.txt`](gate-beta20/verdicts.txt).

## Every miss, and what would close it

"Tracked" names the issue that holds the work. A changed step or question needs a new set version, so none was changed here.

### Relationship band: R03, R05, R06 (one more is needed)

| Question | What came back, at both tiers | What would close it | Tracked |
| --- | --- | --- | --- |
| R03 what depends on `ManifestPayload`, and which ADR and spec govern it, in one `code_context` call | Both code dependents. Neither document: ADR-0003's "What is out of scope for v1" nor the spec requirement "Published envelopes decode through the bootstrap registry" | `code_context` naming the docs and specs that govern a symbol. Today that takes a second call, to `doc_context` | #683 only; no issue of its own |
| R05 which version of the framework each `go.mod` requires | 25 matches, none of them a dependency, so neither version. At Tier 0 the first six are Go code, most of it for reading `go.mod` | Ranking dependencies up when a question asks for versions, or a read that lists dependencies. #809 did not close it: this question names no module | #638 |
| R06 which commit introduced `NewBodyResolver` | The function first, then mostly other code; not commit `7901bfd` | A read from a symbol to the commits that touched its file. The commit's message does not name the symbol, so no ranking of words finds it | #639 |

**#638 is the shortest way to 5 of 7.** #639 would give 6, and R03 is the seventh.

### sem\* inventory: 15 entries at Tier 0, 14 at Tier 1

| Entry | What it is | Why it is missed | What would close it | Tracked |
| --- | --- | --- | --- | --- |
| I01 D2 | ADR-0001, consequences | The passage is stored and its heading would be credited. Neither of I01's two `doc_context` calls returns it (40 and 40 passages at Tier 0, 35 and 40 at Tier 1). Asked for as "ADR-0001 Consequences" it is at rank 1 at Tier 0 and 29 at Tier 1 | Ranking, or more than 40 candidates: `limit` 50 returned at most 40 | #847 |
| I08 D1 | ADR-029's addendum, decision section | The same. The answer holds the addendum's opening passage (rank 11 at Tier 0, 20 at Tier 1), not the decision section. Asked for by its own words, that is at rank 2 and 23 | As above, or returning a passage's sibling sections | #847 |
| I02 D2 (Tier 0 only) | the specification's "5.2 Handler Interface" | Its neighbours come back at ranks 1, 5 and 37, and it does not. Tier 1 has it at rank 5 | As above | none |
| I04 E2 E3 E4 E5 E6 | semengine's subscribers and resolvers for `graph.query.entity` | They reach the subject through the `QueryVerbs` table. The answer names the table (E1); no step follows it. The baseline misses them too | A step asking for `QueryVerbs`' dependents could reach E2 and E5. E3, E4 and E6 need a link through a table row | #715, closed as a non-goal |
| I04 E9 E12 | semteams' two functions that send the request | They send on a struct field set from the constant. The baseline finds E12 by its text | A link through a struct field | #715, closed as a non-goal |
| I06 U3 U4 | `handleSources`, `marshalManifest` | They serve stored bytes that no step's name reaches. The baseline misses them too | A link through stored bytes, or a step on `ManifestPayload`, whose answer in I01 names `marshalManifest` | #715, closed as a non-goal |
| I07 T6 | the UI server's own fetch of `/graph/triples` | The route sits inside a template literal, which an exact match cannot equal | Matching part of a literal | none (known limit of #796) |
| I07 G5 G6 | helpers one and two calls below the handler | No step asks for the handler's callees. The baseline misses them too | A step that follows calls down | none |

**At Tier 0 any one of I01 D2, I08 D1 or I02 D2 reaches 60.** #847 alone would give 61 at Tier 0 and 62 at Tier 1.
Its suspected cause, the new passage boundaries of #839, fits what is seen here but was not isolated: the SemEngine pin
changed between the two releases as well.

### OSH inventory, OI01: 3 entries at both tiers

| Entry | What it is | Why it is missed | What would close it | Tracked |
| --- | --- | --- | --- | --- |
| R6 | `StreamReplaySubscription`, the class that paces SOS records | No code step reaches it. At Tier 0 `graph_search` does return it, last of 25, but the grader reads only commits and dependencies from `graph_search`, so it is not credited | A step on `getResults`, which uses it, or `code_search` matching Java literals, which might lead there. Crediting code from `graph_search` would give **11 of 13 at Tier 0**, the mark; that is a grader change for the owner to decide | none |
| C2 | commit `370e89911`, "replaying historical data through websocket" | Not among the 25 matches: it says "replaying" where the query says "replay" | Matching word forms at Tier 0. Tier 1 misses it as well | C360Studio/semengine#665 |
| C4 | commit `c70910b32`, "replaying at speed > 10x" | The same | The same | the same |

**No open issue covers these three entries**, so closing the issues in the v1 gate milestone (#638, #847, #923) would leave
OSH one entry short.

`code_search "replaySpeed"` still finds nothing, because Java literals are not matched: #796 covered TypeScript, JavaScript
and Svelte. That text is what joins the two services. The SOS side spells it in lower case, so an exact match would reach
only one of them.

### OSH relationship: OR03, and OR05 at Tier 0 (no mark set)

| Question | Missed | What would close it | Tracked |
| --- | --- | --- | --- |
| OR03 the cloning library | U1–U4, the four classes that use it | A read of which classes import an external library | #810 |
| OR05 the commit that added `ConfigValidator` (Tier 0) | C1. Its message does not name the class; Tier 1 finds it | As R06 | #639 |

### Regression sets

Dogfood misses X02 and L02 at both tiers and L07 at Tier 0. OSH with history misses C03 at Tier 0. All are the beta.19
misses, and none is a gate mark.

## Cost

Each cell is beta.19 → beta.20. The beta.19 sem\* column is #678's leg, on the same corpus.

| Tier 0 | dogfood | OSH | OSH with history | sem\* |
| --- | --- | --- | --- | --- |
| Entities | 9,478 → 9,610 | 28,467 → 28,760 | 32,670 → 32,963 | 50,833 → 51,772 |
| Seed time | 2:27 → 2:16 | 7:18 → 7:38 | 8:19 → 9:29 | 17:23 → 17:22 |
| Seed CPU seconds | 536 → 516 | 1,784 → 1,747 | 2,297 → 2,444 | 5,425 → 5,375 |
| Peak memory, SemSource / NATS, GB | 2.6 / 0.9 → 2.6 / 1.0 | 2.0 / 2.2 → 1.5 / 2.3 | 2.5 / 2.5 → 1.8 / 2.5 | 7.9 / 4.2 → 7.1 / 4.7 |
| NATS storage, MiB | 253 → 259 | 931 → 933 | 1,099 → 1,091 | 1,581 → 1,622 |

| Tier 1 | dogfood | OSH | OSH with history | sem\* |
| --- | --- | --- | --- | --- |
| Seed time | 11:00 → 11:00 | 21:43 → 22:24 | 23:04 → 23:25 | 62:38 → 62:49 |
| Seed CPU seconds | 1,892 → 1,882 | 4,583 → 4,618 | 5,473 → 5,407 | 13,857 → 13,929 |
| Peak memory, SemSource / NATS / semembed, GB | 2.6 / 0.9 / 0.9 → 2.6 / 1.0 / 0.8 | 2.2 / 2.4 / 0.6 → 1.8 / 2.5 / 0.8 | 2.7 / 2.6 / 0.7 → 2.1 / 2.7 / 0.6 | 8.2 / 5.1 / 0.8 → 7.2 / 5.2 / 0.8 |
| NATS storage, MiB | 349 → 363 | 1,209 → 1,223 | 1,407 → 1,422 | 2,107 → 2,127 |

- **Tier 1 costs what it did:** 2.2 to 3.6 times the seed CPU and 2.5 to 4.9 times the wait.
- **No question is materially slower** than on beta.19 by the harness's rule (1.5 times and 500 ms), in any set.
- **`code_impact` is much faster** (#730). R01 and R02 take 640 and 735 ms at Tier 0, against 4.2 and 6.4 s. The slowest band
  question is now R04, a `doc_context` call: 0.9 s at Tier 0 and 1.5 s at Tier 1.
- **OSH with history seeded 70 s slower at Tier 0** (14%) but only 21 s slower at Tier 1. One run each, so this is not shown
  to be a regression.
- **The tool list grew** from 10,615 to 11,027 B, a fixed cost per session that no figure above includes.

## How it ran

[`run-legs.sh`](tier0-vs-tier1-beta19/run-legs.sh) ran the eight legs with this release's overlay
([`compose.yml`](gate-beta20/compose.yml)). `W` holds `dogfood`, `osh` and `rel`, `WH` holds osh-core with history as `osh`:

```bash
R=scripts/scorecard/results; L=$R/tier0-vs-tier1-beta19/run-legs.sh; K=$R/osh-rel
export LEG_OUT=$R/gate-beta20 LEG_OVERLAY=$R/gate-beta20/compose.yml LEG_PROJECT=gate20 LEG_PREFIX=beta20
$L $W dogfood-t0 osh-t0 dogfood-t1 osh-t1
for t in 0 1; do
  LEG_HOOK=$R/gate-beta20/probe.sh $L $W rel-t$t
  LEG_CONFIG=$K/osh-rel-tier$t.json LEG_HOOK=$K/score.sh $L $WH osh-t$t-history
done
```

- **Corpora** are the beta.19 ones: dogfood tree hash `b4c2cfd9026b20b5`, OSH `9b1e77bc0bf0291f`, osh-core `235c0eab` with
  4,235 commits, and `corpus-rel.sh`'s three pins. `gopls` is v0.20.0, built with Go 1.27.5.
- **The ranks above** come from [`probe.sh`](gate-beta20/probe.sh), which ran on the sem\* stacks after they were scored. It
  changes no score.
- **One false start.** The first dogfood leg was stopped by the disk guard before it answered anything, and was run again
  from an empty store once more disk was free. After that the lowest reading was 13.1 GiB.
- **Two things changed beside SemSource's own code:** the SemEngine pin, and the bundled NATS server, 2.14.10 → 2.15.4.
- **Files.** Answers are `beta20-<leg>-{B,inventory,relationship}.json`; cost samples `gate-beta20/evidence/`; comparisons
  `gate-beta20/compare-*.txt`. The stacks and their volumes were removed.

## Not covered

- **Run-to-run variance.** Each leg ran once, and the sem\* marks turn on one entry.
- **Rust.** No corpus here has Rust questions, so row 6 is shown by the parser's own tests, not by a score.
- **An agent asking by itself.** #818's pass is beta.19's and was not repeated.
- **Dropped messages.** SemSource logged `nats: slow consumer` at Tier 1 only: 16 on OSH, 16 with history, 62 on sem\*, as on
  beta.19 (#795). Every leg ended `ready`.
