# Shorter MCP replies, live: 26% fewer bytes on sem\*, nothing lost (#935)

**MCP replies now leave out what they repeat and use short IDs. Over six live legs no answer was lost, no wrong claim
appeared, and every short ID passed back reached its own entity.** SemSource still costs more than searching the files:
2.0 to 2.1 times the bytes on sem\*, down from 2.8 to 2.9.

Tier 0 is word search only, the default. Tier 1 adds vector search through semembed.

**Date:** 2026-12-31 (UTC). **Machine:** the Intel Mac mini (x86_64/Darwin), one stack at a time, each from an empty store,
one run per leg, none repeated. **Image:** built from this change at `739c279d`, not a release.

## Bytes

"Before" is the latest live run of the same questions without this change: #638's for sem\*, #931's for OSH and dogfood.

| Reply bytes | Tier 0 | Tier 1 | `grep` plus a language server |
| --- | --- | --- | --- |
| sem\* inventory, 8 questions | 214,164 → **158,283** (−26%) | 206,889 → **153,067** (−26%) | 75,017 |
| OSH inventory, set 3002 | 36,599 → **28,706** (−22%) | 44,160 → **34,250** (−22%) | 6,033 |
| OSH relationship, 6 questions | 158,192 → **94,244** (−40%) | 161,518 → **97,596** (−40%) | 20,134 |
| sem\* relationship band, 7 questions | 97,833 → 90,375 (−8%) | 98,894 → 91,527 (−7%) | not run |
| OSH with its git history, 13 questions | 205,876 → 195,087 (−5%) | 240,853 → 230,654 (−4%) | not run |
| Dogfood, 36 questions | 629,971 → 578,646 (−8%) | 646,165 → 591,295 (−8%) | not run |

The last three sets save less because most of their bytes are bodies and `graph_search` replies, which did not change.
The approved proposal modelled the first three rows. The sem\* figures came out 5 bytes above it, and the OSH ones exactly
on it (the inventory model was for set 3001, which these replies grade at 19,739 and 25,283 B).

## Answers

Verdicts and entries were compared one by one, not only by total. **None changed.**

| | Tier 0 | Tier 1 |
| --- | --- | --- |
| sem\* inventory, 74 entries | 61 → 61 | 60 → 60 |
| sem\* relationship band, 7 questions | 5 → 5 | 5 → 5 |
| OSH inventory, 13 entries | 11 → 11 | 11 → 11 |
| OSH relationship, 24 entries | 19 → 19 | 20 → 20 |
| OSH with its git history, 13 questions | 12 → 12 | 13 → 13 |
| Dogfood, 36 questions | 33 → 33 | 34 → 34 |
| Wrong claims, inventory and OSH relationship | 0 → 0 | 0 → 0 |

Dogfood here is question set v8. Set [v9](../README.md#comparability--read-this-before-quoting-a-number)
gives these answers 33 at both tiers, before and after: Tier 1's extra point was an unrelated test (#794).

## Passing the short IDs back

[`follow.py`](issue-935/follow.py) passed every ID that `code_context`, `code_impact`, `code_search` and `doc_context`
returned back to the tool that takes it, on the leg's own stack. Each had to answer the entity of its own row, with the
same reply as its full ID.

| Leg | IDs | Answered at once | Refused, then right with `repository` | Wrong | Short ID, median | Full ID, median | Most added |
| --- | --- | --- | --- | --- | --- | --- | --- |
| sem\* Tier 1 | 555 | 526 | 29 | 0 | 39.8 ms | 37.2 ms | 16.1 ms |
| OSH Tier 0 | 202 | 202 | 0 | 0 | 20.8 ms | 18.0 ms | 10.1 ms |
| OSH Tier 1 | 202 | 202 | 0 | 0 | 18.2 ms | 14.9 ms | 3.9 ms |
| Dogfood Tier 0 | 463 | 463 | 0 | 0 | 26.8 ms | 23.9 ms | 10.1 ms |
| Dogfood Tier 1 | 480 | 480 | 0 | 0 | 23.6 ms | 21.8 ms | 4.9 ms |

- **All 29 refusals named the repositories that share the ID.** 28 are passages, such as `README.md#3`; one is a Go struct.
- **The lookup adds about 3 ms.** 40 to 43 IDs per leg were timed against their full IDs, one request at a time. The
  machine's load average was 2.5 to 3.5, with a reviewer working beside the runs. The owner's limit was 500 ms.

## Limits

- **sem\* at Tier 0 was scored, but its IDs were followed on the Tier 1 store.** The first version of `follow.py` sent
  parallel requests with one JSON-RPC id in one MCP session. The server then loses a reply, and the script stopped after
  the leg had been scored. A seventh stack was not approved, so the Tier 1 leg followed both tiers' IDs. The same fault was
  reproduced on the gateway's handler without this change's lookup being involved, and unique ids cured it.
- **No agent was run.** That an agent passes a short ID back as it did full ones is expected, not measured.
- **Every ID returned in these legs had a short form.** Those that keep the full one are covered by tests only.
- **One rule changed after these runs.** Review found that a file name such as `python.component.ts` was taken for a short ID.
  A code ID now needs a dash in its last part. All 756 code IDs returned here have one, so no reply above would change.
- **One run per leg**, so small time differences are noise.
- Free disk fell to 11.05 GiB on sem\* Tier 0, close to the 11 GiB guard, and stayed above 11.9 on the others.

## Reproduce

[`run-legs.sh`](tier0-vs-tier1-beta19/run-legs.sh) with `LEG_OVERLAY` set to [`compose.yml`](issue-935/compose.yml),
`LEG_PREFIX=issue935` and `LEG_HOOK` set to [`follow.sh`](issue-935/follow.sh), which also scores the OSH sets. The OSH legs
take `LEG_CONFIG` as in [`SUMMARY-gate-beta20.md`](SUMMARY-gate-beta20.md). The sem\* Tier 1 leg had `FOLLOW_ALSO` set to
the two Tier 0 result files. Evidence for each leg is in [`issue-935/evidence/`](issue-935/evidence/).
