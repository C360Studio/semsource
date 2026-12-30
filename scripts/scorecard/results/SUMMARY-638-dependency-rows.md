# Dependency rows in `graph_search`: before and after (#638)

**The sem\* relationship band goes from 4 to 5 of 7 at both tiers, which is the v1 gate's mark.** R05, "which version of the
sem framework module does each repository's go.mod require", is now answered. No other verdict in the band or in the OSH
sets changed, and no answer is confidently wrong. A question that starts the listing took 4 to 30 ms longer, at the median,
than a similarly worded one that does not.

Tier 0 is word search only, the default. Tier 1 adds vector search through semembed.

**Date:** 2026-12-30 (UTC). **Machine:** the Intel Mac mini (x86_64/Darwin), one stack at a time, each from an empty store,
one run per leg. **Image:** built from this branch at `8f349059`. **Before:** the released beta.20 image
([`SUMMARY-gate-beta20.md`](SUMMARY-gate-beta20.md)), same machine, corpora, questions and keys. The branch also holds
#847 (#932), a change to how documents are split that merged after beta.20, so not every difference below is this change's.

## Scores

Each cell is beta.20 → this branch.

| | Tier 0 | Tier 1 |
| --- | --- | --- |
| sem\* relationship band, 7 questions | 4 → **5** | 4 → **5** |
| sem\* inventory, 74 entries | 59 → 61 | 60 → 60 |
| OSH with its git history, 13 regression questions | 12 → 12 | 13 → 13 |
| OSH inventory, 13 entries | 10 → 10 | 10 → 10 |
| OSH relationship, 24 entries | 19 → 19 | 20 → 20 |
| Wrong assertions, every inventory and relationship set | 0 → 0 | 0 → 0 |

- **The two inventory entries gained at Tier 0 (I01 D2, I08 D1) are not this change's.** They are document passages, the two
  that #847 is about.
- **R03 and R06 still miss** at both tiers, as on beta.20.
- **Not run:** the dogfood set, and OSH without its history.

## Cost

| Question | Bytes, Tier 0 | Bytes, Tier 1 | First call, Tier 0 | First call, Tier 1 |
| --- | --- | --- | --- | --- |
| R05 | 7,178 → 9,291 | 8,237 → 10,194 | 103 → 156 ms | 151 → 242 ms |
| OSH G01 | 8,815 → 10,991 | 9,579 → 12,285 | 47 → 54 ms | 112 → 138 ms |
| OSH G02 | 8,184 → 10,358 | 9,067 → 10,726 | 46 → 49 ms | 108 → 113 ms |
| OSH G03 | 9,318 → 9,397 | 9,915 → 10,556 | 59 → 52 ms | 110 → 113 ms |
| OSH OR03 | 8,650 → 8,718 | 9,740 → 9,805 | 76 → 83 ms | 139 → 144 ms |
| OSH OR04 | 23,198 → 23,260 | 23,901 → 23,965 | 270 → 273 ms | 333 → 350 ms |

Two wordings of one question were asked in turn on one stack, ten times each: "which version … require", which starts the
listing, and "which release … need", which does not. **This is not the listing's time alone**, because the changed words
change the ranked search too; the listing was not timed by itself.

| Median | Starts the listing | Does not | Difference |
| --- | --- | --- | --- |
| sem\*, Tier 0 | 99 ms | 69 ms | **30 ms** |
| sem\*, Tier 1 | 166.5 ms | 139.5 ms | **27 ms** |
| OSH, Tier 0 | 54 ms | 46 ms | **8 ms** |
| OSH, Tier 1 | 109 ms | 105 ms | **4 ms** |

- The limit was 500 ms. R05's first call, the same words before and after, took 53 ms longer at Tier 0 and 91 ms at
  Tier 1. `compare.sh` finds no question materially slower in any of the ten result files.
- The band as a whole grew by 6,812 B at Tier 0 and 7,788 B at Tier 1. Most of that is R04 (4,757 and 5,986 B), a
  `doc_context` call, which this change does not touch.
- The tool list grew from 11,027 to 11,206 B, of a budget of 11,264.
- Free disk never went below 11.4 GiB; the guard was 11.

## Ordinary questions

Not scored. "Matched" counts every dependency the question's words fit, "added" the rows put after the ranked matches; a
dependency already among the ranked matches is not repeated. The figures are the same at both tiers except where shown.

| Question | Matched | Added | What was added |
| --- | --- | --- | --- |
| which version of semengine does each repository use | 1 | 1 | semengine |
| which repos still depend on semstreams | 1 | 1 (Tier 1: 0) | semstreams; at Tier 1 it was already ranked |
| what version of nats.go does semteams depend on | 11 | 11 | nats.go in three repositories first, then its siblings |
| what version of svelte does the ui use | 19 | 12 | svelte or its namesakes, spelled-out names first |
| which repositories depend on testify and at what version | 3 | 0 | all three already ranked |
| is every repo on the same otel version | 16 | 4 | the rest already ranked |
| what version of golang.org/x/sync does each repository require | 31 | 12 | other `golang` modules; no `x/sync` row, see below |
| how does readiness gating work | none | 0 | the listing did not start |
| OSH: lucene, gson, cloning library (four questions) | 1 each | 0 | already ranked |
| OSH: which version of jetty does osh-core require | 8 | 5 | one Jetty row and four libraries named `core` |
| OSH: what version of h2 do we depend on | none | 0 | the listing did not start: `h2` is too short to count as a name |

## Limits

- **Broad names bring neighbours.** `golang.org/x/sync` fits every `golang` module. Rows spelled out in the question are put
  first, so the absence of an `x/sync` row means that it was already ranked; that follows from the code and its unit test,
  because the probe kept only the added rows.
- **A repository's name counts as a name.** "osh-core" brought in four unrelated `core` libraries.
- **Wording matters.** "Which release … need" starts nothing where "which version … require" does.
- **The 12 rows are counted per manifest, not per repository.** One repository with many modules could fill them ahead of a
  second one. The reply does not say outright that rows were left out: `matched` also counts dependencies already among the
  ranked matches, so `matched` above `shown` does not show it (testify: 3 matched, 0 added, all 3 already ranked).
- **One run per leg**, so small time differences are noise.

## Reproduce

[`run-legs.sh`](tier0-vs-tier1-beta19/run-legs.sh) with `LEG_OVERLAY` set to [`compose.yml`](issue-638/compose.yml) and
`LEG_HOOK` to [`probe.sh`](issue-638/probe.sh). Evidence for each leg is in [`issue-638/evidence/`](issue-638/evidence/).
