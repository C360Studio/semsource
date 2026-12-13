# v1.0.0-beta.17 released image: the relationship band and the inventory question at Tier 1 (#667)

This repeats the relationship leg of the beta.17 regrade ([`SUMMARY-beta17-regrade.md`](SUMMARY-beta17-regrade.md), #663) with one
change: `graph.semantic_search: true` and the compose semembed pin. The corpus, questions, harness and image are the same.
**Tier 1 moves the inventory from 2/11 to 3/11: the doc answer now finds ADR-0013's cutover section (D3). D2 and D6 are
still missed. The relationship band is 4/7, the same four questions as Tier 0 settled. No verdict flips because of Tier 1:
R07 is correct at the gate only because the doc links had landed by then.**

**Date:** 2026-12-13 (UTC). **Machine:** the Intel Mac mini (i7-8700B, x86_64/Darwin). The live dogfood stacks were stopped
by the coordinator at about 11:11Z on the owner's request, before this run's `up` (11:11:35). No other container ran.
No command named the live stacks. **Image:**
`ghcr.io/c360studio/semsource:1.0.0-beta.17@sha256:c5a8cc1a830a1c990ed6a39d99e6765589736718a8c75562dc0f7c0fcd77364f`
(the #663 digest). **Embedder:** `ghcr.io/c360studio/semembed:0.2.1@sha256:22ea57c6…a292e`, the `docker-compose.yml`
pin, `Snowflake/snowflake-arctic-embed-s`, 384 dimensions, `SEMEMBED_CPUS` default 2.
**Config:** [`rel-v1-beta17-tier1/rel-tier1.json`](rel-v1-beta17-tier1/rel-tier1.json), which is
[`rel-v1/rel.json`](rel-v1/rel.json) plus `graph.semantic_search` and the `model_registry` block of
[`beta15-tier1/tier1.json`](beta15-tier1/tier1.json), and nothing else. The store held 42,918 entities, as at Tier 0.

A first attempt began at 11:09:01, while the live stacks were still running. It was discarded after two minutes: its
project was removed with its volumes, and its samples were deleted. Everything below comes from the second, fresh run.

## Relationship band

The Tier 0 columns are the #663 records. "Gate" means asked once the harness's gate passed (`phase: ready`, `index.ready`,
`embedding.ready`). "Settled" means re-asked after `doc links reconciled` logged `error: null`.

| Q | Tool | Tier 0 gate | Tier 0 settled | **Tier 1 gate = settled** | Context bytes (T0 settled → T1) | What Tier 1 changes |
|---|---|---|---|---|---|---|
| R01 | `code_impact` | correct | correct | **correct** | 23,489 → 23,489 | nothing: byte-identical once the authority hash is normalized |
| R02 | `code_impact` | correct | correct | **correct** | 7,484 → 7,484 | nothing |
| R03 | `code_context` | miss | miss | **miss** | 1,591 → 1,591 | nothing |
| R04 | `doc_context` | correct | correct | **correct** | 43,155 → 40,826 | `merge: merged`. Still 20 passages, reranked: ADR-0003's Reply shape, Idempotency and Decision take ranks 1–3, and README's "What It Does" (×2) and "SemSource" come in. Fewer linked `mentions` ride along (37 → 22). |
| R05 | `graph_search` | miss | miss | **miss** | 6,955 → 8,145 | `merge: merged`. Chunks and one commit move up among the go.mod functions (ADR-0013 § Decision, adoption notes, roadmap). Neither required module version appears. |
| R06 | `graph_search` | miss | miss | **miss** | 7,048 → 7,513 | `merge: merged`. Docs and chunks named "SemEngine" and one beta.10 release commit interleave with the `NewBodyResolver` code hits. Neither expected answer (`7901bfd` or its subject) appears. |
| R07 | `code_context` | miss | correct | **correct** | 5,676 → 5,676 | nothing: identical to Tier 0 settled. It is correct at the gate because the links-only pass succeeded at 11:33:15, 43 minutes before the gate. |

- **Gate and settled are the same at Tier 1.** All seven answers are byte-identical between the two runs (authority hash
  and latency normalized). Embedding took about 65 minutes to finish, and the doc links landed 43 minutes before it did.
  So at Tier 1 the harness gate is late enough to see the links, unlike at Tier 0.
- **The code tools do not merge.** `code_context` and `code_impact` replies carry no `merge` field, and their bytes are
  unchanged.
- Results: [`rel-v1-beta17-tier1-B.json`](rel-v1-beta17-tier1-B.json) (gate) and
  [`rel-v1-beta17-tier1/rel-v1-beta17-tier1-B-linked.json`](rel-v1-beta17-tier1/rel-v1-beta17-tier1-B-linked.json)
  (settled). The band table is in [`rel-v1-beta17-tier1/compare-rel.txt`](rel-v1-beta17-tier1/compare-rel.txt).

## The inventory question

| Inventory way | Tier 0 (gate and settled) | **Tier 1 (gate and settled)** | Wrong assertions | Bytes | Calls |
|---|---|---|---|---|---|
| `grep` + `gopls` v0.20.0 | 11/11 | **11/11** | 0 | 33,363 | 4 |
| SemSource MCP | 2/11 (K4, D4) | **3/11 (K4, D3, D4)** | 2 (unchanged) | 11,111 → 9,611 | 3 |

At Tier 1, SemSource's three replies are identical between the gate and settled runs.

Per key entry, SemSource way:

| Entry | Tier 0 | Tier 1 | Why |
|---|---|---|---|
| K1, K2, K3 (semsource dependents) | missed | missed | `code_impact`/`code_context` do not merge, and their replies are unchanged. The seed is a type, and type uses are not indexed (#637's note). `ManifestPayload`'s dependents read `total: 0`, which counts as the wrong assertions on K1 and K3. |
| K4 (semteams' copy) | found | found | unchanged |
| K5 (semteams `RegisterPayloads`) | missed | missed | unchanged; still the wrong assertion on semteams' copy |
| D1 (spec `ingestion-readiness`) | missed | missed | no `openspec/specs/` passage is in either reply |
| **D2** (ADR-0001, Negative / Consumer Impact) | missed | **missed** | ADR-0001 is in neither reply, in any section |
| **D3** (ADR-0013, Consumer contracts: v1.0.0-beta.9) | missed | **found, rank 3** | new in the merged answer; Tier 0's 20 passages do not include ADR-0013. The saved node carries no per-list rank, so whether the word or the vector list contributed it is not shown |
| D4 (`AGENTS.md` § Architecture) | found (rank 15) | found (rank 4) | moved up |
| D5 (spec `advertised-surface-coverage`) | missed | missed | no spec passage, as for D1 |
| **D6** (ADR-0003, What is out of scope for v1) | missed | **missed** | ADR-0003 appears four times at Tier 1 (Context § Constraints at rank 1, Decision, Decision § Request shape, References) against two at Tier 0, but never in that section |

The Tier 1 `doc_context` reply has `merge: {honoured: true, detail: merged}` and 17 passages. Tier 0's had 20. Which
sections hold D2, D6 and the two specs, and how they rank on each list, was not inspected: the stack was stopped after the
run. Results: [`rel-v1-beta17-tier1-inventory.json`](rel-v1-beta17-tier1-inventory.json) (gate) and
[`rel-v1-beta17-tier1/rel-v1-beta17-tier1-inventory-linked.json`](rel-v1-beta17-tier1/rel-v1-beta17-tier1-inventory-linked.json)
(settled). Both have `status: scored`, and both their served and local heads are at the pins.

## How the seed ran

The samples are in [`status-samples.jsonl`](rel-v1-beta17-tier1/evidence/status-samples.jsonl), one every 30 s, with the
timeline in [`timeline.txt`](rel-v1-beta17-tier1/evidence/timeline.txt) and the log records in
[`links-and-relink.jsonl`](rel-v1-beta17-tier1/evidence/links-and-relink.jsonl) (`error` cut to its first line).

| Time (UTC) | Event |
|---|---|
| 11:11:35 | `up nats semsource` (semembed already healthy) |
| 11:13:13 | first sample at `phase: ready`, 42,918 entities |
| 11:13:32 | `frozen path re-linked` republished 165 semsource files (R01/R02's callers) |
| 11:16:40–11:28:40 | five `doc links reconciled` with `passages_relinked: 0` and an error, `confirm mention "id//opus" of …semengine…web.chunk…README…` |
| 11:31:18 | first sample at `index.ready` (45,214) |
| 11:33:15 | `doc links reconciled`: `passages_relinked: 1674`, `error: null`; then `staleness lifecycle pass recovered` |
| 12:16:39 | harness gate passes: `embedding.ready`, 46,888 of 46,888 |
| 12:17:00 – 12:18:16 | gate band, gate inventory, settled band, settled inventory |

- **Embedding.** The seed made 40,791 semembed requests (7,985,593 tokens), read from semembed's counters before `up` and
  after the gate band. It ran at about 12–14 revisions a second, under semembed's 2-CPU cap. The runner that took
  this figure (at `27f9613`) did not check that both reads succeeded. The figure still holds: a lost second read gives
  a negative or zero delta, not 40,791, and semembed was a fresh container that had served no request before `up`,
  so a lost first read gives the same number.
- **Doc-link errors.** The failing reconciles fail on a different error than Tier 0's (a mention confirmation, not the
  revision fence). The sixth succeeded. Cause not investigated.
- **`_INBOX` slow consumer.** The log has 46 `nats: slow consumer, messages dropped` errors on `_INBOX` subjects between
  11:12:21 and 12:15:27. The Tier 0 run's log was not kept, so this is not compared.
- **Latency is not compared** with Tier 0. #663 ran beside the live stack under load, and this run ran alone. The medians
  are in `compare-rel.txt` for the record only.

## How it ran

[`rel-v1-beta17-tier1/run-rel-tier1.sh`](rel-v1-beta17-tier1/run-rel-tier1.sh), with bash from the repository root,
against a fresh `corpus-rel.sh` tree (heads checked at the three pins):

```bash
scripts/scorecard/corpus-rel.sh $W/rel
scripts/scorecard/results/rel-v1-beta17-tier1/run-rel-tier1.sh $W/rel
```

- **Its own project.** It runs project `semrel17t1` with
  [`compose.rel17t1.yml`](rel-v1-beta17-tier1/compose.rel17t1.yml) and its own semembed, on loopback ports
  48080/45222/49222/48081. Every compose command names the project.
- **Endpoints are pinned, not inherited.** The overlay sets `NATS_URL=nats://nats:4222` on SemSource. `docker compose
  config` with `NATS_URL=nats://evil:4222` exported still renders `nats://nats:4222`. Every `run.sh` and `inventory.sh`
  call sets `SEMSOURCE_HOST=127.0.0.1` and port 48080. `NATS_URL` and `SEMSOURCE_HOST` were also unset in the launching
  shell.
- **Bounds.** It waits up to 2 hours for the gate (`SCORECARD_READY_TIMEOUT=7200`) and up to 40 minutes for the doc links.
- **Failure handling** (revised in review rounds 1 and 2, after the run; scores and evidence are from the `27f9613`
  runner, whose every step succeeded). The chronologically first failure wins the exit status:
  - a failed step, a timeline write included, exits with its own status, and nothing after it runs;
  - 4 when either semembed counter read fails (the cost is reported `unavailable`, never computed; measuring goes on);
  - 5 when cleanup fails (stopping the active step and the sampler, final status, log or `stop`);
  - 143, 130 or 129 on TERM, INT or HUP.

  Cleanup is a trap installed before the first `up` and runs exactly once, on a normal exit or a caught signal. Long
  steps and the sampler run as their own process groups, so an interrupted wait ends them, and the stop names the
  project. [`test-run-rel-tier1.sh`](rel-v1-beta17-tier1/test-run-rel-tier1.sh) checks these paths with stubbed Docker,
  curl, `tee` and harness scripts: the exact deltas, the project-scoped stop, and TERM during a blocked gate.
- **Files.** `run.sh` and `inventory.sh` wrote to `scripts/scorecard/results/<label>.json`. The two settled files were
  then moved into `rel-v1-beta17-tier1/`. The full SemSource log (5.9 MB) was cut down to the records above.
- **Cleanup.** The project was stopped, not removed, so its volume stays until the review is done.

## Not covered

- The dogfood band, OSH, R1, setup03a, arms A and C, and a laptop leg. #667 asks for the relationship band and the inventory.
- Why D2, D6, D1 and D5 stay out of the doc answer: their passages' ranks on the word and vector lists were not read.
- A Tier 1 restart (re-embed) leg, and a latency comparison with Tier 0.
