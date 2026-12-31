# One more question step on the OSH inventory: 10 to 11 of 13 (#931)

**The product did not change. The score rises because the question set gained a step, and that step was chosen with the
answer key known.** With it, the OSH inventory question (OI01) finds 11 of 13 entries at both tiers with 0 wrong claims,
which is the v1 gate's mark for that set. Without it, the same live replies find 10. No other set lost or gained an entry.

Tier 0 is word search only, the default. Tier 1 adds vector search through semembed.

**Date:** 2026-12-31 (UTC). **Machine:** the Intel Mac mini (x86_64/Darwin), one stack at a time, each from an empty store,
one run per leg, none repeated. **Image:** built from `main` at `076433d8`, which is after beta.20 and is not a release.

## The old set and the new set, on the same live replies

Set 3002 is set 3001 plus one step, `code_context getResults`. The 3001 row grades the same replies with that step's reply
left out. The grader and the answer key are the same for both.

| | Tier 0 | Tier 1 |
| --- | --- | --- |
| **Set 3001**, without the step | 10 of 13, 27,287 B, 6 calls | 10 of 13, 34,848 B, 6 calls |
| **Set 3002**, with the step | **11 of 13**, 36,599 B, 7 calls | **11 of 13**, 44,160 B, 7 calls |
| Entry gained | R6, `StreamReplaySubscription` | the same |
| Still missed | C2, C4 (commits) | the same |
| Wrong claims | 0 → 0 | 0 → 0 |
| `grep` plus a Java language server | 12 of 13, 6,033 B | the same |

**Without names supplied by hand the score is 3 of 13 at both tiers, with or without the step** (the baseline: 5 of 13).
The step does nothing for an agent that has not already found `getReplaySpeed`, a name that an earlier step was handed.

| SemSource, both tiers | Set 3001 | Set 3002 |
| --- | --- | --- |
| As published | 10 | 11 |
| Without supplied names | 3 | 3 |
| Without them, but `getReplaySpeed` given | 5 | 7 |
| Without them, names from any step's reply allowed | 8 | 9 |

In the third row the step brings two entries: R6, and R4, which the published score already has from another step.

Each step and where its names came from: [`issue-931/supplied-names-steps.md`](issue-931/supplied-names-steps.md).

## Why an agent would take this step

- **The replies lead there.** `graph_search` names `getReplaySpeed` at both tiers. `code_impact getReplaySpeed` returns one
  caller, `getResults` in `HistoricalDataProvider.java`, and set 3001 never read it.
- **An agent did take it.** In the Tier 0 session on this question on beta.19
  ([`agent-beta19/osh-t0/OI01-p1`](agent-beta19/osh-t0/OI01-p1.json)), the agent passed the returned `getResults` handle to
  `code_context`. It had already found the class by search, so this shows that the step is natural, not that it was needed.

## The other sets

Verdicts and entries were compared one by one, not only by total. None changed.

| | Before | Tier 0 | Tier 1 |
| --- | --- | --- | --- |
| OSH with its git history, 13 regression questions | #638's branch | 12 → 12 | 13 → 13 |
| OSH relationship, 24 entries | #638's branch | 19 → 19 | 20 → 20 |
| Dogfood, 36 questions | beta.20 | 33 → 33 | 34 → 34 |
| Wrong claims, OSH relationship | #638's branch | 0 → 0 | 0 → 0 |

Dogfood here is question set v8. Set [v9](../README.md#comparability--read-this-before-quoting-a-number)
gives these answers 33 at both tiers, before and after: Tier 1's extra point was an unrelated test (#794).

`compare.sh` finds no question materially slower in these six pairs. It refuses to compare set 3001 with 3002, as it should.

## Cost

- The step's reply is 9,312 B, because the name fits three `getResults` methods and only one of them holds the answer. It
  took 118 ms on its first call at both tiers. SemSource now spends 6.1 times the baseline's bytes on this question at
  Tier 0 and 7.3 times at Tier 1, up from 4.5 and 5.8.
- Free disk never went below 13.7 GiB; the guard was 11.

## Limits

- **The margin is thin.** A reply lists at most 12 callees of a method, in ID order. `StreamReplaySubscription` is 11th of
  the 12 shown, and the method has 15. Two more callees sorting before it would hide it again.
- **C2 and C4 are still missed.** The same agent found both with `graph_search "replaying"`, a word that a returned commit
  message shows. That step was left out.
- **One question.** The whole OSH inventory is OI01, so one entry is worth 7.7 points.
- **Not run:** the sem\* sets, and OSH without its history.

## Reproduce

[`run-legs.sh`](tier0-vs-tier1-beta19/run-legs.sh) with `LEG_OVERLAY` set to [`compose.yml`](issue-931/compose.yml),
`LEG_PREFIX=issue931`, and for the OSH legs `LEG_HOOK` set to [`score.sh`](osh-rel/score.sh). The side-by-side grades come from
[`side-by-side.py`](issue-931/side-by-side.py). Evidence for each leg is in [`issue-931/evidence/`](issue-931/evidence/).
