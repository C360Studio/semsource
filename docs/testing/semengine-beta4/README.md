# SemEngine v0.1.0-beta.4 candidate on SemSource (#976)

The [beta.3 trial](../semengine-beta3/README.md) repeated on the commit
[semengine#1252](https://github.com/C360Studio/semengine/issues/1252) proposes to tag, tiers 0 and 1. The tier 1
search-quality test was not asked of us this time and was not run. Run on 2027-01-02 on an Intel Mac mini (Macmini8,1,
Docker Desktop with 10 CPUs), one stack at a time.

**It passes.** No SemSource code or configuration change was needed to run on the candidate, and nothing looks like a
SemEngine defect. Two SemSource integration tests fail, as the SemEngine review predicted: they test our workaround for
behaviour the candidate fixes (section 2).

**Nothing is tagged yet.** SemSource pins the commit itself, as a pseudo-version.

| Input | Value |
| --- | --- |
| SemEngine | `d1086ecb2fd8eda09d2113c252382a8526feb72d`, as `v0.1.0-beta.3.0.20270101224134-d1086ecb2fd8` |
| SemSource | `main` at `c86cca77` with only the pin moved (`84d3907c`). Native binary SHA-256 `79f094b1…14f9` |
| Candidate images | Built from `84d3907c`: tier 0 `sha256:5509b88d…02d8`, tier 1 `sha256:37f18b64…1269` |
| Beta.3 side (upgrade and control) | `main` at `c86cca77`, which pins `v0.1.0-beta.3`. Native binary SHA-256 `69ba7f95…d57a`; control image `sha256:94c9166b…5937` |
| Go, NATS | 1.27.5; `nats:2.15.4-alpine@sha256:fa092d22…a523` |
| Embedding provider | `ghcr.io/c360studio/semembed:0.2.1@sha256:22ea57c6…292e`, `Snowflake/snowflake-arctic-embed-s`, 384 dimensions |

## 1. The trial

Every step exited 0 and every check passed, with the same check names as beta.3. The corpus and the workload commit
(`ff6fcb44`) are unchanged.

| Run | Checks |
| --- | --- |
| Known-answer corpus: foundation, statistical (tier 0) | 64/64, 67/67 |
| Desired source lifecycle: original, runtime-added | 33/33, 37/37 |
| Known-answer corpus, neural (tier 1); provider outage, stall and recovery | 72/72; 15/15 |
| SemEngine repository through `docker-compose.yml`: tier 0, tier 1 | 24/24, 27/27 |
| The same at tier 0 on beta.3 (control) | 24/24 |
| In-place upgrade: beta.3 store, then the candidate started twice | 11/11 |

Timings on the SemEngine repository, in seconds, single runs. Load is the one-minute average at the start and the
highest sampled. Every 15-second sample also looked for other work compiling or testing on the host; none was seen in
any of the trial's runs.

| Wait | Tier 0: control | Tier 0: candidate | Tier 1: beta.3 record | Tier 1: candidate |
| --- | --- | --- | --- | --- |
| Ingestion ready | 323 | 310 | 2,073 | 2,073 |
| Edit reaches the answers | 109, 117 | 109, 117 | 109, 111 | 109, 107 |
| Deletion seen | 12 | 12 | 12 | 15 |
| Ready after an application restart | 73 | 73 | 100 | 101 |
| Load, start and highest | 2.71, 7.05 | 1.45, 7.25 | 2.28, 8.88 | 2.80, 8.32 |

Load, time and free disk for every step are in [steps.jsonl](steps.jsonl). Free disk never went below 13.9 GiB in a live
run, and the 11 GiB guard never fired.

**The same entities.** Every fresh store mints its own deployment authority (`org.platform`), so comparisons between
stores leave it out. On the other four parts of each ID, the control, the candidate's tier 0 store and its tier 1 store
hold the same 25,761 entities, and the digest also equals the one in the beta.3 record
([id-digests.jsonl](id-digests.jsonl)). Before and after a restart is one store, compared on full IDs.

**Large-store checks**, repeated from beta.3 ([store-checks.jsonl](store-checks.jsonl)):

- Our prefix walk returned each of the 25,761 entities once at full speed (207 pages, 17.8 s) and slowed to 105 s. With
  100 entities deleted under it, one page came back empty with a cursor and the walk returned the other 25,661.
- Restarted with 2,111 embeddings made and 23,650 pending: ready 1,451 s later, same full IDs, all 25,761 embedded
  ([pending-restart-verdict.json](pending-restart-verdict.json)).

## 2. The suites in CI

[CI run 53311537577](https://github.com/C360Studio/semsource/actions/runs/53311537577) at `84d3907c`. Lint, unit, e2e and
the tier 0 gate pass. Integration fails on exactly two tests, both for the predicted reason:

| Test | Failure | Why |
| --- | --- | --- |
| `TestIntegrationNewerFileReplacesRetainedComponents`, both cases | `boot 2 removal records = 0` | SemEngine now deletes the omitted component itself, so our clean-up finds nothing and logs nothing. The assertions about the restart hold |
| `TestIntegrationPruneFailureDoesNotFailTheBoot` | `the failed prune removed components.doc-source-other anyway` | The test makes our clean-up fail and expects the component to stay. SemEngine removes it first |

Our clean-up in `cmd/semsource/config_drift.go` stays.

## 3. What changed in the engine

Counts per log are in [log-summary.jsonl](log-summary.jsonl).

| Change | What this trial shows |
| --- | --- |
| semengine#646, #1245: a newer file's push deletes the entries it omits | **Exercised only by the integration tests above**, where the omitted component is gone after the push. On the running stack the push path ran once (file 11.1.0 over 11.0.0, in the restart with embeddings pending) with nothing omitted, so nothing was deleted and no removal warning appeared |
| semengine#1250: the longer warning for an older file | **Not exercised.** No run starts with a file older than its store |
| semengine#1246: the whole configuration is checked before `PutComponentToKV` writes | **Accepting path exercised.** SemSource stores components through it in the corpus and lifecycle runs, a runtime-added source and a re-added one among them, and none was refused. No bad component was offered, so the refusal is not exercised |
| semengine#1240: NATS settings in the configuration file | **New settings not exercised**; SemSource does not use the new loaders. Its ordinary connection, and the reconnect after a broker restart, went through the changed client |
| semengine#1241: `host` for the metrics listener | **Not exercised.** SemSource sets no `host`. The metrics service started in every boot |
| semengine#1242: a credential check on the WebSocket upgrade | **Not exercised.** SemSource registers the output without one |
| semengine#1243: public TLS loaders | **Not exercised.** SemSource does not use them |

SemSource's Go code holds no `service.MetricsConfig` literal, so the compatibility point in the review's second report does
not reach it.

Also unchanged: no handler panic, slow-consumer line or failed listing in any log. All 26 candidate boots reached
"running", the slowest in 4.50 s.

## Seen, and not engine findings

Operator's observations; the logs are not committed.

- "community view unavailable" appears six times in the tier 0 stack's log and four times in the beta.3 record's. The two
  more are a 5-second retry landing on the planned broker restart, and the next one after it. Today's beta.3 control has
  the same pair, and the candidate does not change `graph-query`.
- "Failed to publish parse result" is an edit re-check cut off by the planned restart, as in the beta.3 record.
- 856 embedding requests failed in the restart check, where the provider is started and stopped; every entity was
  embedded in the end.

## Our own extra: an exact entity over MCP

After every tier 0 check, and not part of SemEngine's request: two `graph_search` calls over MCP on the stack
([mcp-extra.jsonl](mcp-extra.jsonl)). Asked for an entity's full ID, it returned that entity with its hint honoured, so the fix in
#974 works on a live store. Asked for the bare function name, it returned ranked matches and said the entity hint was not
found. That is the limit #974 states: SemEngine resolves IDs and aliases, not titles.

## Commands, and what differs from beta.3

The commands are [beta.2's](../semengine-beta2/README.md#commands) with its scripts, and
[compose-workload.sh](../semengine-beta1/compose-workload.sh) unchanged. [upgrade-check.sh](upgrade-check.sh) is
beta.3's with the two versions swapped. This is the first run on a real store of the version that refuses an existing `OUT`.

As for beta.3, the corpus tests were compiled first and run from `test/setup03a` with the same flags, the images were
built from a full clone in a separate Docker builder removed after each build, and semembed went from 2 to 6 CPUs 9
minutes into the tier 1 run. New this time: each step also records how many of its samples saw others compiling or
testing. Builds started below 15 GiB of free disk; every live run started above it.

The raw logs and ID lists stay on the mini. A reader cannot recompute the digests and log counts from this directory.

## Not checked

- The deletion of omitted entries, or a refused component, on the running stack; a failed or interrupted push.
- Going back from the candidate to beta.3, and an in-place upgrade of a large store (this one has 11 entities).
- NATS credentials or TLS, a metrics `host`, a WebSocket credential check, the public TLS loaders.
- The metrics endpoint could not be read from the stack, so "no panic" rests on the logs.
- The tier 1 search-quality test, SemSource's own answer quality, and any second model or provider.
- A tier 1 control on beta.3 the same day, and repeated runs, so the timings carry no spread.
- A store above 26,000 entities; clustering and generation (tier 2).
