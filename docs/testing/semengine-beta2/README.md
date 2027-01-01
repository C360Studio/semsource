# SemEngine v0.1.0-beta.2 candidate on SemSource (#938)

The two checks [semengine#1228](https://github.com/C360Studio/semengine/issues/1228) asked for before the beta.2 tag:
the tier 1 search-quality test, and the [beta.1 trial](../semengine-beta1/README.md) repeated on the candidate with a
closer look at what changed. Run on 2026-12-30 on the mini (EvilLabMini, Intel Macmini8,1, Docker Desktop 29.9.3 with
10 CPUs), one stack at a time, with the dogfood stack down.

**The tag is the tested commit.** `v0.1.0-beta.2` was tagged on 2026-12-31 at `643b2c52e81f82203ec04a2549ef1fb575f239ac`,
and SemSource now pins the tag. Every candidate run below used that commit before it was tagged, and none was repeated.
The module downloaded by the tag and by the earlier pseudo-version holds the same 4,606 files, byte for byte, and both
have the same `go.mod` hash. The module hash in `go.sum` differs only because Go hashes each path with the version in it.

| Input | Value |
| --- | --- |
| SemEngine | `643b2c52e81f82203ec04a2549ef1fb575f239ac` (run as `v0.1.0-beta.1.0.20261230175819-643b2c52e81f`, now `v0.1.0-beta.2`) |
| SemSource | `main` at `da05b045` with only the pin moved. Native binary SHA-256 `1f5ff962…747c3c`; compose image from the same source |
| Beta.1 side (upgrade and control) | `main` at `da05b045`, which pins `v0.1.0-beta.1`. Native binary SHA-256 `dd3003e6…48e942` |
| Go, NATS | 1.27.5; `nats:2.15.4-alpine@sha256:fa092d22…a523` |
| Embedding provider | `ghcr.io/c360studio/semembed:0.2.1@sha256:22ea57c6…292e`, `Snowflake/snowflake-arctic-embed-s`, 384 dimensions |

No SemSource code or configuration change was needed. Moving the pin also renewed two digests in
`.agents/upstream.manifest`: upstream reworded one paging-cost line in `query-pattern`, which our fork does not carry, and
the milestone rules in `semengine-status`, which we exclude.

## 1. Search quality

`task -x scorecard:tier1` in a clean checkout, run once: **exit status 0**. `searchGraph`'s merged row has R@10 61.6% and
MRR 0.410, against a floor of 60% and 0.40; words alone 56.0%, vectors alone 52.0%. Full output:
[scorecard-tier1-output.txt](scorecard-tier1-output.txt) (home directory shortened to `~`).

## 2. The five points

Every check passed. The harness, the corpus and the workload commit (`ff6fcb44`) are those of beta.1, and the corpus
runs made the same checks, name for name.

| Run | Checks |
| --- | --- |
| Known-answer corpus: foundation, statistical (tier 0) | 64/64, 67/67 |
| Desired source lifecycle: original, runtime-added | 33/33, 37/37 |
| Known-answer corpus, neural (tier 1); provider outage, stall and recovery | 72/72; 15/15 |
| SemEngine repository through `docker-compose.yml`: tier 0, tier 1 | 24/24, 27/27 |
| In-place upgrade: beta.1 store, then the candidate started twice | 11/11 |

Timings on the SemEngine repository, in seconds. The control is today's `main` on beta.1, run the same evening.

| Wait | Tier 0: beta.1 record | Tier 0: control | Tier 0: candidate | Tier 1: beta.1 record | Tier 1: candidate |
| --- | --- | --- | --- | --- | --- |
| Ingestion ready | 311 | 308 | 322 | 2,191 | 2,051 |
| Edit reaches the answers | 131, 113 | 119, 114 | 110, 113 | 110, 116 | 115, 107 |
| Deletion seen | 40 | 39 | 16 | 40 | 12 |
| Ready after an application restart | 86 | 85 | 73 | 119 | 94 |
| Ready after a broker restart | 2 | 1 | 2 | 1 | 1 |

These are single runs. The tier 1 pair also differs in workload: the beta.1 record had 26,180 entities, today's SemSource
stores 25,758 at the same point. The whole difference is document passages (5,046 then, 4,624 now); code (21,032) and
config (102) are equal. It is SemSource's doc splitter (#847), not the engine: the control stores the same 25,761
entities as the candidate, compared as below.

**Comparing IDs across runs.** Every fresh store mints its own deployment authority (`org.platform`), so full IDs differ
between separate runs. Those comparisons leave it out and use the other four parts of each ID. The sorted digests are in
[id-digests.jsonl](id-digests.jsonl), made from the saved ID lists by [id-digests.sh](id-digests.sh): the control, the
candidate's tier 0 store and its uninterrupted tier 1 run share one entity digest, and changing one symbol in a list of
the same length changes it. Before and after a restart is one store, so that comparison uses full IDs.

## 3. What changed in the engine

The numbers are in [store-checks.jsonl](store-checks.jsonl). [storecheck](storecheck/main.go) reads the buckets with a
plain watch, not with the listing under test.

- **Checked key listings (semengine#821).** No listing failed or came back short on the candidate. The control logged one
  failure on beta.1 (`kv keys by filter …: context deadline exceeded`, during the rebuild after a restart); our staleness
  pass recovered from it. One sample does not show a difference.
- **Paging (semengine#1017).** Our walk (`graph/prefixlist`) returned every stored entity exactly once in each case:
  207 pages at full speed in 13.8 s; 271 pages spread over 104 s, longer than the minute a listing is kept; and 271
  pages with 100 entities deleted under it, where one page came back empty with a cursor and the walk went on.
- **Restart with embeddings pending (semengine#1098, #750).** Tier 1 was turned on over the 25,761-entity tier 0 store
  and SemSource was restarted with 2,008 embeddings made and 23,753 pending. It was ready 1,452 s later with the
  same 25,761 full entity IDs and 25,761 embeddings, none pending or failed: without the authority, the set the
  uninterrupted tier 1 run embedded. No slow-consumer line in any candidate compose log. The script was changed after
  this run; see "The restart script" below.
- **Post-start prune with no deadline.** All 27 boots checked (26 on the candidate, 1 on beta.1 in the upgrade) got past
  it, the slowest reaching "running" in 4.3 s. No hang. Lost replies were not injected, and no boot had a component to remove.

### The restart script

The recorded run used an earlier `pending-restart.sh`, which printed its numbers but could exit 0 after a timeout or a
loss. The committed one fails on a timeout, on nothing pending at the restart, on changed entity IDs, on missing,
pending, failed, orphaned or wrongly sized embeddings, and on a slow-consumer line or a missing log.
[pending-restart-test.sh](pending-restart-test.sh) shows with stubs that each fault alone exits non-zero and a healthy
run exits 0. It has not been run against a real stack.

The saved output of the recorded run was judged again with it (`JUDGE_ONLY=1`,
[pending-restart-recheck.json](pending-restart-recheck.json)). Every condition holds except one that **cannot be
re-checked**: the earlier script saved no readiness verdict, so the re-check reports that condition as failed. What
remains for it is the console output, which has the "ready 1452 s" line and not the "not ready" line a timeout printed.

### What backs each observation

| Observation | Committed evidence | Only on the mini |
| --- | --- | --- |
| Walks, entity and embedding counts | store-checks.jsonl, [console output](tier0-store-checks-console.txt) | |
| Nothing lost; same sets across runs | digests in id-digests.jsonl, the re-check | the ID lists |
| No slow-consumer line, no failed listing | per-log counts and SHA-256 in [log-summary.jsonl](log-summary.jsonl) | the logs |
| Boot times, so no prune hang | seconds per boot in log-summary.jsonl | the logs |

A reader cannot recompute the last three rows from this directory alone: the digests and counts are this run's own.

## Attempts that did not count

- The first tier 1 compose run was stopped 5 minutes in by our 11 GiB free-disk guard: this run's own image build cache
  had used 4 GB. The cache was removed and the run repeated from an empty store. Nothing about the engine was seen.
- The first control run did not start: its image could not be built from a scratch clone that borrowed git objects.

## Seen, and not engine findings

- Turning tier 1 on started SemSource 6 s before semembed had loaded its model. 882 requests were refused in that time
  and every one was embedded later.
- During seeding our staleness pass reports `failing` until the indexes catch up (at tier 1 for 28 minutes), then
  recovers. It asks an index for a revision it has not reached. The control's pass failed and recovered too, with the
  listing error above. The 28 minutes were read from the log and have no committed evidence.
- After restarts, a few body reads timed out while the word index rebuilt, as in the beta.1 record and the control.

## Commands

The corpus lanes and the compose workload are the beta.1 commands with the candidate binary and
[compose-workload.sh](../semengine-beta1/compose-workload.sh) unchanged (so its projects and image are still named
`beta1q`); semembed was raised from 2 to 6 CPUs 9 minutes into the tier 1 run, as for beta.1.

```bash
go build -tags=qualification -o "$STORECHECK" ./docs/testing/semengine-beta2/storecheck
OLD_BINARY="$BETA1" NEW_BINARY="$BETA2" OUT="$EV/upgrade" docs/testing/semengine-beta2/upgrade-check.sh

# KEEP=1 leaves the tier 0 stack up for the walks and the restart with embeddings pending.
export WORKLOAD="$PWD/semengine" OUT="$EV/compose-t0" STORECHECK
TIER=0 KEEP=1 docs/testing/semengine-beta1/compose-workload.sh
export NATS_URL=nats://127.0.0.1:14222 PREFIX="$ORG_PLATFORM"
"$STORECHECK" walk 0s 1000 false
"$STORECHECK" walk 350ms 100 false
docs/testing/semengine-beta2/pending-restart.sh
docs/testing/semengine-beta2/id-digests.sh "$OUT"/pending-{before,after}.json
"$STORECHECK" walk 0s 100 true   # deletes 100 entities: a disposable store only
```

**`upgrade-check.sh` was changed after the recorded run** (#962). The version that ran accepted an existing `OUT`, and
there it deleted `src` and overwrote `semsource.json`. The run used a directory of its own, so its result stands. The
committed script creates `OUT` and refuses an existing path; [upgrade-check-test.sh](../semengine-beta3/upgrade-check-test.sh)
shows both with docker stubbed. It has not been run against a real store.

## Not checked

- SemSource's own answer quality (its scorecard bands) on the candidate, and any second model or provider.
- A tier 1 control on beta.1 the same evening, and repeated runs, so the timings carry no spread.
- An in-place upgrade of a large store: the upgrade store has 11 entities. Going back from the candidate to beta.1.
- A store above 26,000 entities; clustering, generation (tier 2), TLS, NATS permissions; a lost reply to a listing.
