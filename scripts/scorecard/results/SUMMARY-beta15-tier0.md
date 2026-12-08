# v1.0.0-beta.15 released image, tier 0, regraded against the beta.10 run (#387)

This is the [`SUMMARY-beta10-tier0.md`](SUMMARY-beta10-tier0.md) run repeated on the **released**
`v1.0.0-beta.15` image, with the same corpora, question sets, source configuration and grader.
**It ran on a different machine** (see "Machine"). **Retrieval does not regress on either corpus.
The committed grader still scores 28/36 and 10/13, because it does not read the paged `dependents`
block that `code_impact` has returned since #534 (#598). Every miss beyond beta.10's comes from
that.** The Tier 1 restart re-embed measurement is at the end.

**Date:** 2026-12-07. **Machine:** the Intel Mac mini (i7-8700B, x86_64/Darwin, Docker Desktop, linux/amd64
image). **Sets:** dogfood `questions.json` v7 as on main at `86626c0` (as beta.10, for D10), OSH
`questions-osh.json` v3. Repeats = 3. Verdicts are `correct` or `miss` only.

## Machine

The protocol said to use the same machine. The owner ruled otherwise on PR #597 (2026-12-07): "semsource is only
running on the mini - i do not have the reources to run it and all the other projects on the laptop
… we need to measure what we can on the min". So this run is a **stated deviation**, and that
changes what compares:

- **Still comparable with beta.10:** verdicts, misses, scores, context bytes, R1 ranks and the setup03a
  observations. Grading is deterministic, and the README allows recall and bytes to be compared
  across machine classes.
- **Not comparable:** latency. The machine class and CPU architecture differ, and the mini also runs the
  live dogfood deployment (beta.14, project `dogfood-sem`). The latency figures are recorded below, not compared.

These legs ran as their own compose projects (`-p semb15`, `-p semb15t1`). Each had its own NATS, volumes and
semembed, used loopback-only ports 28080/25222/29222 and 27080-27081/27222/27822, and ran one at a time.
Nothing touched the `dogfood-*` containers or volumes, and the mini stayed on beta.14. The laptop's view as an
over-the-LAN consumer is a follow-up, not part of #387 (owner, 2026-12-07).

## What ran

| | |
|---|---|
| SemSource | the released core image `ghcr.io/c360studio/semsource:1.0.0-beta.15@sha256:16e1992d36d727067d4f3e51c400c677a05a7c60418f50e780e2e08daa80fa40` (linux/amd64 from that index), published by run [47896071532](https://github.com/C360Studio/semsource/actions/runs/47896071532) from `60935eb` |
| SemEngine | `github.com/c360studio/semengine v0.1.0-alpha.8.0.20261127190819-b4def727267a`, `embedding_enabled` unset |
| Config | [`beta15-tier0/tier0.json`](beta15-tier0/tier0.json), byte-identical to beta.10's |
| Corpora | dogfood `b4c2cfd9026b20b5`, OSH `9b1e77bc0bf0291f`; hashes rechecked |
| Stack | `docker-compose.yml` (NATS `2.14.10` pinned by digest) plus [`beta15-tier0/compose.semb15.yml`](beta15-tier0/compose.semb15.yml); fresh NATS storage per corpus leg |

## Result

| | beta.10 (M3 Pro) | beta.15 (mini) | beta.15, diagnostic grader (#598) |
|---|---|---|---|
| dogfood, arm B | 32/36 · 559 KB · 8,192 entities | **28/36 · 600 KB · 7,828 entities** | 33/36 |
| dogfood misses | X02, P03, L02, L07 | I01, P01, P02, P04, X02, P03, L02, L07 | X02, L02, L07 |
| OSH, arm B | 12/13 · 175 KB · 29,422 entities | **10/13 · 203 KB · 28,464 entities** | 13/13 |
| OSH misses | C03 | I01, P01, P02 | none |
| R1 (restart, sources reversed) | 35/36, RANK-UNSTABLE (L03 ranks 18/19) | **36/36 identical, RANK-STABLE** | |
| fresh-storage repeat | L03 tail followed source order | **36/36 identical** to leg 1 (authority stripped) | |
| setup03a BM25 lane | 67 observations pass | **67 observations pass** | |
| latency median / p95, dogfood | 59 / 178 ms | 159 / 555 ms (not comparable) | |
| latency median / p95, OSH | 71 / 152 ms | 145 / 309 ms (not comparable) | |

Latency uses beta.10's convention: per-question `latency_ms` over all questions, the median, and p95 taken as the sorted value at
`round(0.95 × (n − 1))`. Recomputed that way from the committed beta.10 JSON, the beta.10 column gives its summary's
59/178 and 71/152 ms. Per-band tables are in [`beta15-tier0/compare-dogfood.txt`](beta15-tier0/compare-dogfood.txt)
and [`compare-osh.txt`](beta15-tier0/compare-osh.txt).

## Every moved verdict

**Grader misses, not retrieval (#598).** Since #534 (PR #552), `code_impact` pages every direct dependent into
`dependents[<seed handle>].entries[]` (each entry has `name`, `path` and `role`) and no longer lists them as the
seed node's `relations`. `grade.sh`'s two extractors read only `.nodes[]` and `.nodes[].relations`, so the
dependents are invisible to it. This accounts for dogfood I01/P01/P02/P04 and OSH I01/P01/P02. Each of those
answers names what the question expects; for example, dogfood P02's dependents are `initializeWatchers`,
`ownerFor`, `owner`, …. Adding the `dependents` block to both extractors and regrading copies gives 33/36 and
13/13, while the beta.10 controls stay at 32/36 and 12/13. The diff and the regrade output are in
[`beta15-tier0/diagnostic-dependents-regrade.txt`](beta15-tier0/diagnostic-dependents-regrade.txt). The
committed grader was not changed here: a grader change bumps the question-set version, and the protocol
holds the grader fixed.

**Newly correct:**
- **Dogfood P03** (`code_impact ScopedSystemSlug`, diagnostic grader only). beta.10 hit code_impact's 12-per-role
  naming cap, and `initializeWatchers` fell off the list. beta.15 pages all 14 dependents (`complete: true`,
  production first, #534), so both expected callers are named. This is a targeted change, so it is claimed.
- **OSH C03** (`code_search`, conceptual). It is correct under both graders: `DataStoreUtils` now appears in
  the result list. The #337 run (`SUMMARY-fix329-tier0.md`) recorded the same move as a lexical-ranking shift
  on the smaller entity set left after #329's one-ID-per-declaration guard. It is recorded, not claimed.

**Unchanged misses:** X02, L02 and L07 on dogfood are beta.10's misses, with the same reasons.

**Entities and bytes.**
- Dogfood has 7,828 entities, the same as #337. That is #329's collision guard.
- OSH has 28,464, 3 more than #337's 28,461. This is not investigated.
- **Context bytes rise 7.3% on dogfood (559.2 → 600.1 KB) and 16.1% on OSH (175.1 → 203.2 KB).** Below, the
  answers are split by tool and body bytes are reported separately from context bytes. #337's run
  (`fix329-*-B.json`, before #529) is the intermediate point.

  | answers | beta.10 body / context | #337 body / context | beta.15 body / context |
  |---|---|---|---|
  | dogfood, 30 not `code_impact` | 353,878 / 546,980 | 363,216 / 557,104 | 363,216 / 571,485 |
  | dogfood, 6 `code_impact` | 2,412 / 12,257 | 2,412 / 12,257 | 2,412 / 28,570 |
  | OSH, 10 not `code_impact` | 113,060 / 169,865 | 132,582 / 190,086 | 132,582 / 195,230 |
  | OSH, 3 `code_impact` | 937 / 5,254 | 937 / 5,177 | 937 / 8,003 |

  - **Dogfood, the 30 answers that are not `code_impact`:**
    - **beta.10 → #337:** 10 of these answers returned different bodies: D04, D06, D10, C04, C06, N02, L01, L02,
      L06 and LX03. L01, for example, went from 6,275 to 8,228 body bytes. Together that is +9,338 body bytes and
      +10,124 context bytes.
    - Twelve more answers return the same set of bodies, but in a different order, and their byte counts are
      unchanged: D01, D02, D03, D08, D09, C05, X01, X02, L03, L04, L05 and L07. D01, for example, has 20 nodes and
      18,101 body bytes in all three runs.
    - The remaining 8 are unchanged.
    - These changes happen in the stretch between beta.10 and #337, and no cause is claimed for them.
    - **#337 → beta.15:** bodies are identical, and context rises 14,381 B. Of that, 12,175 B are the 487
      `"repository":"…"` pairs that #529 (PR #550) added to the nodes (measured from the answers). The remaining
      2,206 B are not attributed.
  - **Dogfood, `code_impact`:** answers grow from 12.3 to 28.6 KB. Those answers now carry the `dependents` block
    (#534); the composition band goes 8.0 → 16.2 KB and impact 4.2 → 12.3 KB.
  - **OSH, the 10 answers that are not `code_impact`:**
    - **beta.10 → #337:** only C03 returned different bodies (13,787 → 33,309 B, +20,140 context). The other answers
      add 81 B between them. D01 and N02 return the same bodies in a different order.
    - **#337 → beta.15:** context rises 5,144 B, of which 3,750 B are 150 `repository` pairs. The rest includes
      changed graph match properties, for example a `source.config.file-path` property on G01's top
      match, and is not attributed further.
  - **OSH, `code_impact`:** 5.3 → 8.0 KB (`dependents`).
- The tools/list schema grows from 7,657 B to 10,005 B (the #529/#534/#539 arguments). It is session-fixed and excluded from the per-band figures.

## R1

[`beta15-tier0/r1-evidence/`](beta15-tier0/r1-evidence/) holds the restart evidence. The container was recreated
with `tier0-reversed.json`, and the new process logged all three initial ingests before leg 2 was scored.
`rank-diff.sh` reports 36/36 identical, RANK-STABLE. beta.10's L03 tail swap (#324) does not recur. Ranks 18 and 19
are now `retainedDisabledHint` and `retainedOnlyHint`, in the same order in all three legs. The fresh-storage repeat
([`beta15-tier0-dogfood-rep.json`](beta15-tier0-dogfood-rep.json)) carries a new platform authority in every
handle, so `rank-diff.sh` calls it 35 different. With the first two ID segments stripped, as beta.10 did, it is
36/36 identical ([`beta15-tier0/rep-diff.txt`](beta15-tier0/rep-diff.txt)). That comparison includes the
`dependents` handles.

## setup03a

`SETUP03A_PROFILE=bm25 SETUP03A_IDENTITY=governed`, `TestKnownAnswerCorpus`: 67/67 observations pass. The binary was
built from `60935eb` (the tagged commit) on darwin/amd64, SHA-256
`cd4e93b457d5e17329745d1a03421a6a5feeb24c19c90a21765ec7a499799cc1`. Report:
[`beta15-tier0/setup03a-bm25-report.json`](beta15-tier0/setup03a-bm25-report.json).
- One observation was renamed, not dropped: `memory_transport_not_durable` became
  `durable_transport_survives_broker_restart` when GRAPH moved to file storage by default (#395, `df08948`).
- The first attempt failed in under a second, because the harness read `docker run`'s pull output as the broker's
  container ID (#599). The rerun, with the image cached, is the one reported.

## Tier 1 restart re-embed (dogfood only)

This was carried into #387 from #388. The judge ruled dogfood only on PR #597 (Q2 B). It measures what a restart
embeds again once the embedder declares its dimensions (semengine#722, adopted in #378).

- **Config:** [`beta15-tier1/tier1.json`](beta15-tier1/tier1.json) is `tier0.json` plus
  `graph.semantic_search: true` and the `model_registry` from `configs/tiers/tier1-semantic.json`, which binds
  semembed `Snowflake/snowflake-arctic-embed-s` with `"dimensions": 384`.
- **Provider:** semembed `0.2.1@sha256:22ea57c6…292e` (the compose pin, 2 CPUs). It was never recreated between the
  two legs.
- **Stack:** [`beta15-tier1/compose.tier1.yml`](beta15-tier1/compose.tier1.yml), project `semb15t1`.
- **Driver:** [`beta15-tier1/run-tier1.sh`](beta15-tier1/run-tier1.sh), adapted from
  `tier1-alpha7/run-tier1.sh` with three changes: it uses the released image instead of a build, it runs no
  scorecard leg, and the clock starts at `up`/`restart`.
- **Settled** means `phase` `ready`, `index.ready` and `embedding.ready` are all true.

| | alpha.7 (#327, M3 Pro, local build) | **beta.15 (mini, released image)** |
|---|---|---|
| cold seed: provider requests / tokens | 7,271 / 1,426,105 | **7,270 / 1,426,023** |
| cold seed: seconds to settled | 571 | **638** |
| restart, same config and store: provider requests / tokens | 10 / 144 | **0 / 0** |
| restart: seconds to settled | 121 | **32** |

- **The restart embedded nothing.** It still re-ingested and re-indexed the whole corpus:
  - the container is the same (`before.txt`/`after.txt`, new `StartedAt`);
  - status went back to `seeding`;
  - all three initial ingests were logged again;
  - `embedding.indexed_revision` went from 7,828 to 15,656, with the target equal.

  Every entity was re-published and none needed a provider call.
- **Request counts compare** with alpha.7. **Seconds compare only within this column** (different machine), and
  they are the time until readiness was observed at 30-second polling, so each is an upper bound that may be up to 30 s too high. alpha.7's
  10 restart requests were already within noise, and the change to 0 is consistent with the `dimensions` fix.
- **The seed's GRAPH stream** ended at 25 messages / 53.5 KB (`graph-stream-seeded.json`). Since #394 it no
  longer retains consumed messages.
- **Not investigated:** the restarted process logged 15 WARN records after its new `StartedAt`, one of them configuration drift: "configuration file differs from the retained
  configuration" for `components.source-manifest` only (`semsource-restart.log`), although the file was byte-identical.
  The retained configuration stayed in effect and every outcome above holds.
- **Evidence:** [`beta15-tier1/evidence-dogfood/`](beta15-tier1/evidence-dogfood/) holds the poll log, both status
  snapshots and both logs. The number is also written into `docs/integration/beta11-adoption-note.md`, where that
  note left it to #387.

## Replay

As in `SUMMARY-beta10-tier0.md` "Replay", with these substitutions:

- `SRC` is `60935eb6f3b2e1f0034c59277b051644b08ec4ee`.
- `semb15` / `SEMB15_*` for `semb10` / `SEMB10_*`, and `beta15-tier0` for `beta10-tier0`.
- `SCORECARD_QUESTIONS` is `questions.json` from `86626c0` for every dogfood leg, including `r1.sh` (export it).
- OSH ran with `SCORECARD_READY_TIMEOUT=5400`.
- On the mini, a `docker pull` from an agent shell needs the credential-helper shim (Docker Desktop's keychain
  helper cannot prompt there). Pull `nats:2.14.4-alpine` before setup03a (#599).

## Not covered

- **Latency against beta.10**: a different machine (see "Machine").
- **The over-the-LAN consumer view from the laptop**: see [`SUMMARY-beta15-tier0-lan.md`](SUMMARY-beta15-tier0-lan.md) (#600).
- **R1 on OSH**: not run, as in the baseline.
- **Arms A and C**: not rerun. They don't depend on the SemSource image.
- **The UI image** (`semsource-ui`): verified by `ui-release-smoke` in the publish run, not by this scorecard.
- **OSH's +3 entities against #337**: not investigated.
