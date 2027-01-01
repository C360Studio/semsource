# SemEngine v0.1.0-beta.3 on SemSource (#962)

The two checks [semengine#1238](https://github.com/C360Studio/semengine/issues/1238) asked for before the beta.3 tag:
the tier 1 search-quality test, and the [beta.2 trial](../semengine-beta2/README.md) repeated on the candidate. Run on
2026-12-31 on an Intel Mac mini (Macmini8,1, Docker Desktop 29.9.3 with 10 CPUs), one stack at a time.

**Both pass.** No SemSource code or configuration change was needed, and nothing looks like a SemEngine defect.

**The tag is the tested commit.** `v0.1.0-beta.3` was tagged on 2027-01-01 at `1873a7ffd7e1aec619dd13bd3cf95ffbc8d0c49d`,
and SemSource now pins the tag. Every candidate run below used that commit before it was tagged, and none was repeated.
The module downloaded by the tag and by the earlier pseudo-version holds the same 4,644 files, byte for byte.

**SemSource has moved since.** The runs used SemSource `2a30d0ee`: `main` at `2318894f` with only the pin moved. This
branch now also holds `main` up to `0dc57b41`, and no run here covers what that adds:

- Server code: #955 (one readiness rule for a source on `/status`, `/capabilities` and `/health`), #960 (object-store
  source readiness and skip counts), and #966 and #967 (agent read tools and their results in the workbench, with
  changes in `processor/source-manifest` and `processor/mcp-gateway`).
- Workbench UI: #956, #964 and #965.

| Input | Value |
| --- | --- |
| SemEngine | `1873a7ffd7e1aec619dd13bd3cf95ffbc8d0c49d`, run as `v0.1.0-beta.2.0.20270101000119-1873a7ffd7e1`, now `v0.1.0-beta.3` |
| SemSource | `main` at `2318894f` with only the pin moved (`2a30d0ee`). Native binary SHA-256 `8416d5ce…f5ec`; compose image from the same commit |
| Beta.2 side (upgrade and control) | `main` at `2318894f`, which pins `v0.1.0-beta.2`. Native binary SHA-256 `7799117a…b562` |
| Go, NATS | 1.27.5; `nats:2.15.4-alpine@sha256:fa092d22…a523` |
| Embedding provider | `ghcr.io/c360studio/semembed:0.2.1@sha256:22ea57c6…292e`, `Snowflake/snowflake-arctic-embed-s`, 384 dimensions |

## 1. Search quality

`task -x scorecard:tier1` in a clean, detached checkout, run once: **exit status 0**. `searchGraph`'s merged row has
R@10 61.6% and MRR 0.410, against a floor of 60% and 0.40; words alone 56.0%, vectors alone 52.0%. Every score is the
same as beta.2's. One-minute load 2.41 before, at most 5.97 during, 3.65 after; 3 min 41 s with an empty Go build cache.
Full output: [scorecard-tier1-output.txt](scorecard-tier1-output.txt) (home directory shortened to `~`, temporary directory to
`<tmp>`). It shows the scores and the floor verdict; exit status, load and run count are the operator's observation.

## 2. The five points

Every check passed, with the same check names as beta.2. The corpus and the workload commit (`ff6fcb44`) are unchanged.

| Run | Checks |
| --- | --- |
| Known-answer corpus: foundation, statistical (tier 0) | 64/64, 67/67 |
| Desired source lifecycle: original, runtime-added | 33/33, 37/37 |
| Known-answer corpus, neural (tier 1); provider outage, stall and recovery | 72/72; 15/15 |
| SemEngine repository through `docker-compose.yml`: tier 0, tier 1 | 24/24, 27/27 |
| The same at tier 0 on beta.2 (control) | 24/24 |
| In-place upgrade: beta.2 store, then the candidate started twice | 11/11 |

Timings on the SemEngine repository, in seconds, single runs. The control is today's `main` on beta.2, run the same
evening. Load is the one-minute average at the start and the highest sampled; other runs on the host were asked not to
compile during these three.

| Wait | Tier 0: control | Tier 0: candidate | Tier 1: beta.2 record | Tier 1: candidate |
| --- | --- | --- | --- | --- |
| Ingestion ready | 317 | 326 | 2,051 | 2,073 |
| Edit reaches the answers | 112, 117 | 113, 120 | 115, 107 | 109, 111 |
| Deletion seen | 12 | 12 | 12 | 12 |
| Ready after an application restart | 73 | 70 | 94 | 100 |
| Load, start and highest | 4.03, 6.52 | 2.54, 7.41 | not recorded | 2.28, 8.88 |

The small runs shared the host with other work; load reached 50 during the neural corpus run, so its time (91 s) is not
comparable. Load, time and free disk for every step are in [steps.jsonl](steps.jsonl).

**The same entities.** Every fresh store mints its own deployment authority (`org.platform`), so comparisons between
stores leave it out. On the other four parts of each ID, the control, the candidate's tier 0 store and its tier 1 store
hold the same 25,761 entities, and the digest also equals the one in the beta.2 record
([id-digests.jsonl](id-digests.jsonl)). Before and after a restart is one store, compared on full IDs.

**Large-store checks**, repeated from beta.2 ([store-checks.jsonl](store-checks.jsonl)):

- Our prefix walk returned each of the 25,761 entities once at full speed (207 pages, 18.6 s) and slowed to 105 s. With
  100 entities deleted under it, one page came back empty with a cursor and the walk returned the other 25,661.
- Restarted with 2,017 embeddings made and 23,744 pending: ready 1,472 s later, same full IDs, all 25,761 embedded.
  This is the first run of the committed `pending-restart.sh` against a real stack; its verdict is in
  [pending-restart-verdict.json](pending-restart-verdict.json).

## 3. What changed in the engine

Read from our logs; counts per log are in [log-summary.jsonl](log-summary.jsonl).

| Change | What this trial shows |
| --- | --- |
| semengine#838, a handler panic is recovered and logged | **Not exercised.** No panic line in any log, and none was injected. SemSource subscribes through the calls it covers at 13 places in its code, one of which registers six verbs |
| semengine#1125, the wait for a stream says why it failed | **Not exercised.** Only the rule processor and an object store that reads a stream use that wait; our object store listens on a plain subject |
| semengine#1211, a refused graph write in a rule is run again | **Not exercised.** SemSource runs no rule pack |
| semengine#1210, graph-ingest stops after the components that write through it | **The order is visible, its rule case is not exercised.** At all three stops of the tier 0 run, graph-ingest's stop is the last line before `semsource stopped`. In the control, 26 more lines follow it. Operator's observation: the committed counts hold no stop order |

Also unchanged: no slow-consumer line and no failed listing in any log. All 26 candidate boots reached "running", the
slowest in 4.35 s.

## Seen, and not engine findings

- Operator's observations, causes included; the logs are not committed. Three log lines were not in the beta.2 record's
  tier 0 run or are easy to misread. "Failed to publish parse result" is an edit re-check cut off by the planned
  restart, and the control has it too. "Seed timeout" appeared once, with 3 of 3 sources received, while the indexes
  caught up after tier 1 was turned on. 1,073 embedding requests failed in the tier 0 follow-up, at the start of tier 1
  or when it was stopped; every entity was embedded in the end.
- The trial waited twice for 15 GiB of free disk (operator's observation). No run was stopped by the 11 GiB guard, and
  none was repeated.

## Commands, and what differs from beta.2

The commands are [beta.2's](../semengine-beta2/README.md#commands) with its scripts, and
[compose-workload.sh](../semengine-beta1/compose-workload.sh) unchanged. [upgrade-check.sh](upgrade-check.sh) is
beta.2's with the two versions swapped.

**Both copies of `upgrade-check.sh` were changed after the recorded runs.** The version that ran accepted an existing
`OUT`, and there it deleted `src` and overwrote `semsource.json`. The run used a directory of its own, so its result
stands. The committed scripts create `OUT` and refuse an existing path; [upgrade-check-test.sh](upgrade-check-test.sh)
shows both with docker stubbed. They have not been run against a real store.

Three things around the commands differ:

- The corpus tests were compiled first (`go test -c`) and run from `test/setup03a`, with the same flags.
- The image was built from a full clone, so it reports its commit, in a separate Docker builder
  (`BUILDX_BUILDER=beta3q`) that was removed after each build.
- semembed went from 2 to 6 CPUs 9 minutes into the tier 1 run, as for beta.2.

The raw logs and ID lists stay on the mini. A reader cannot recompute the digests and log counts from this directory.

## Not checked

- SemSource changes merged after `2318894f`, on a running stack.
- SemSource's own answer quality (its scorecard bands), and any second model or provider.
- A panic in a handler, a missing stream, a rule pack, or graph-ingest as a process of its own.
- The `handler_panic` metric: it could not be read from the stack, so "no panic" rests on the logs.
- A tier 1 control on beta.2 the same evening, and repeated runs, so the timings carry no spread.
- An in-place upgrade of a large store (this one has 11 entities), and going back from the candidate to beta.2.
- A store above 26,000 entities; clustering, generation (tier 2), TLS and NATS permissions.
