# graph_search shows a dependency hidden behind commits (#809)

**At Tier 0 on osh-core with its history, `graph_search` now shows the dependency OR03 asks for.** The substrate ranks
`io.github.kostaskougios:cloning` 1.10.3 33rd for `"cloning library gradle dependency version"`. Before the change
the gateway asked for 25 matches, and all 25 were commits. Now it asks for 100 and shows 17 commits plus 8 matches of
other types, the dependency among them. OR03's entry B1 is found. OR03 stays 1 of 5 because its other four entries
come from a `code_search` step this change does not touch. The ruling on #809 covers only the hidden result.

**Date:** 2026-12-24 (UTC). **Machine:** the mini (EvilLabMini, Macmini8,1). **Image:** built locally from PR #846 at
`480c6445`, which includes #807. **Corpus:** osh-core at `235c0eab`, a full clone with its 4,235 commits, built by
`corpus-osh-rel.sh`. **Config:** `osh-rel/osh-rel-tier0.json`. One run, Tier 0 only, since Tier 1 already ranks the
dependency 10th (#809).

## The dependency's place

For `"cloning library gradle dependency version"`, asked of `graph.query.searchGraph` directly at limit 100, the
substrate matched 1,564 entities. Places 1 to 32 are commits. Places 33 to 100 hold the dependency (33), a guide
passage (35), a `var` (41) and five methods (39, 56, 78, 82, 98); the rest are commits. Under the new selection the
first pass takes commits 1–12 and all eight other matches. The remaining five rows go to commits 13–17. All 25 rows
are shown in rank order.

## The substrate reply at limit 25 and at 100

Three requests each, sent from the host to the stack's NATS. The bytes are the substrate's reply to the gateway. The
agent still receives at most 25 rows.

| Query (questions-osh.json) | Matched | Bytes at 25 | Bytes at 100 | ms at 25 | ms at 100 |
| --- | --- | --- | --- | --- | --- |
| OR03 `cloning library gradle dependency version` | 1,564 | 89,040 | 551,306 | 6 | 22–27 |
| G01 `guava google core libraries gradle dependency` | 495 | 105,854 | 539,631 | 6 | 19–24 |
| G02 `guava dependency version used by osh-core` | 2,467 | 101,982 | 467,049 | 7–8 | 18–21 |
| G03 `apache felix osgi framework dependency version` | 1,810 | 132,862 | 737,936 | 8–9 | 26–29 |

- **The reply is 4–6 times larger and takes about 20 ms longer.** The largest, 738 KB, is under the stack's NATS
  `max_payload` of 1 MiB. That limit can be exceeded, though. Before fitting its reply, the substrate reads every
  fetched match's entity in one batch, and that batch can be refused as `response_too_large`. One example is 100
  commits that each touch 40 build files (review round 1 on PR #846). The gateway then asks once more at 25, the limit
  before this change, and returns that answer. These four queries never needed the retry.

## Answers

| | beta.19, Tier 0 with history | This PR, Tier 0 with history |
| --- | --- | --- |
| questions-osh.json | 12/13 (C03 miss) | 12/13 (C03 miss) |
| Its graph_search questions G01–G03 | 3/3 | 3/3 |
| Relationship entries found | 17/24 | 17/24 |
| OR03 | 0/5 | 1/5 (B1 found) |
| OR04 | 5/6 (B1 missed) | 6/6 |
| OR01 | 5/5 | 3/5 (E1, E2 missed) |
| Wrong assertions | 0 | 0 |

- **OR01 dropped, but not because of this change.** OR01 calls `code_impact` and `doc_context`, never `graph_search`.
  `code_impact "AbstractSensorModule"` now reports 37 dependents, against 2 on beta.19. Most of the new ones are the
  class's own methods with the role `receiver_of`. SWEVirtualSensor and SensorSystem now fall past the first page of
  25. The Java code-graph changes merged since beta.19 (#819–#836, #682) are where to look. This needs its own issue.
- **The relationship total stays 17/24.** OR03 and OR04 gain two entries and OR01 loses two.
- **C03 is the known miss** with history (`SUMMARY-osh-rel-beta19.md`, "The older OSH questions, with history").

## Cost

Seed from start to ready: 8 min 49 s (beta.19: 8 min 19 s), 32,946 entities (beta.19: 32,670, before #807).
NATS storage: 1,106,296 KiB. No ERROR lines in SemSource's log. The stack, its volume, the image and the corpus were
removed after the run.

## Files

`pr846-osh-t0-history-B.json`, `pr846-osh-t0-history-relationship.json`.

## Not covered

- Run-to-run variance: one run.
- Tier 1. The selection rule is unit-tested for the merged and embedding-only lists, but was not run live at Tier 1.
- The inventory set `inventory-osh.json` (one question, with one graph_search step) was not run: the owner's go named
  `relationship-osh.json`.
