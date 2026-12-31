# v1.0.0-beta.19 released image: Tier 0 against Tier 1 (#678)

**On these question sets an embedding service buys no measured gain in right answers, and costs 2.6 to 3.5 times the CPU
and 3 to 4.5 times the wait on first ingest.** One graded question of 56 changes verdict between the tiers (dogfood L07),
and that change is a coincidence of the grader, not a better answer. The inventory finds 42 of 52 entries at both tiers:
one entry is gained and another lost.

Tier 0 is word search only, the default. Tier 1 adds vector search through semembed. Both ran on the same released image,
machine, corpora and questions; between two legs only the config and the semembed container differ.

**Date:** 2026-12-18 (UTC). **Machine:** the Intel Mac mini (i7-8700B, x86_64/Darwin; Docker has 10 CPUs and 23.5 GiB),
one stack at a time. **Image:**
`ghcr.io/c360studio/semsource:1.0.0-beta.19@sha256:541345a265f0b9ecaa93b12bd721eabd4befbc3baba6afb8be8ca3434a26e36d`,
publish run [50165065022](https://github.com/C360Studio/semsource/actions/runs/50165065022), tag on `1819bc8`.
**Embedder:** semembed `0.2.1@sha256:22ea57c6…a292e`, `Snowflake/snowflake-arctic-embed-s`, 384 dimensions, capped at the
default 2 CPUs.

## Answers

| | dogfood T0 | dogfood T1 | OSH T0 | OSH T1 | sem* T0 | sem* T1 |
| --- | --- | --- | --- | --- | --- | --- |
| Scorecard | 33/36 | 34/36 (L07, see below) | 13/13 | 13/13 | not asked | not asked |
| Relationship band | not asked | not asked | not asked | not asked | 4/7 | 4/7 |
| Inventory entries found | not asked | not asked | not asked | not asked | 42/52 | 42/52 |
| Inventory wrong assertions | not asked | not asked | not asked | not asked | 0 | 0 |
| Context, bands | 629,971 B | 646,958 B | 206,505 B | 228,667 B | 95,727 B | 96,888 B |
| Context, inventory | – | – | – | – | 141,123 B | 135,294 B |

- **The corpora and sets do not compare with each other.** Dogfood is questions v8, OSH 1004, the relationship band 2001
  and the inventory 2005. The relationship and inventory questions are about three sem* repositories, so they have
  their own corpus; OSH has none yet (#680).
- `grep` plus `gopls` finds 43 of 52 in 63,590 B with 0 wrong, the same in both runs. SemSource costs more than twice
  that at either tier.
- **Against beta.18 at Tier 0 nothing moved:** 33/36, 4/7 and 42/52 with 0 wrong, with the same misses
  ([`SUMMARY-beta18-regrade.md`](SUMMARY-beta18-regrade.md)).

## Which questions change verdict

| Question | Tier 0 | Tier 1 | What happened |
| --- | --- | --- | --- |
| Dogfood L07 | miss | correct | **Not a real gain.** The question is what stops dependency folders being swallowed during a scan; the answer is `handler/excludes.go`. Neither tier returns that file as a match. At Tier 1 the grader accepts the word "excluded" in an unrelated test, `TestCodeLens_ImpactExcludesContainment`, at rank 8. |
| Inventory I02, entry D2 | missed | found | **A real gain.** The spec's "5.2 Handler Interface" section comes in at rank 5 of 39. |
| Inventory I01, entry D2 | found | missed | **A real loss.** ADR-0001's consequences were at rank 37 of 40 at Tier 0 and drop out at Tier 1. |

No OSH question and no relationship question changes. The list is made by
[`verdicts.sh`](tier0-vs-tier1-beta19/verdicts.sh), in [`verdicts.txt`](tier0-vs-tier1-beta19/verdicts.txt).

Both dogfood tiers ran twice, each on a fresh seed: 0 of 36 verdicts change between repeats, so L07's flip is stable. OSH
and sem* ran once per tier.

## Cost

| | dogfood T0 | dogfood T1 | OSH T0 | OSH T1 | sem* T0 | sem* T1 |
| --- | --- | --- | --- | --- | --- | --- |
| Entities | 9,478 | 9,478 | 28,467 | 28,467 | 50,833 | 50,833 |
| **Seed time**, start to harness gate | 2 min 27 s | 11 min 0 s | 7 min 18 s | 21 min 43 s | 17 min 23 s | 62 min 38 s |
| of which graph, word index and doc links ready | 2 min 27 s | 2 min 58 s | 7 min 18 s | 9 min 28 s | 17 min 23 s | 21 min 48 s |
| **Seed CPU seconds**, total | 536 | 1,892 | 1,784 | 4,583 | 5,425 | 13,857 |
| SemSource / NATS / semembed | 385 / 151 / – | 499 / 220 / 1,173 | 606 / 1,178 / – | 865 / 1,556 / 2,162 | 2,246 / 3,179 / – | 2,973 / 4,039 / 6,845 |
| **Peak memory**, SemSource | 2.6 GB | 2.6 GB | 2.0 GB | 2.2 GB | 7.9 GB | 8.2 GB |
| NATS | 0.9 GB | 0.9 GB | 2.2 GB | 2.4 GB | 4.2 GB | 5.1 GB |
| semembed | – | 0.9 GB | – | 0.6 GB | – | 0.8 GB |
| Peak without file cache, SemSource / NATS / semembed | 0.6 / 0.5 / – GB | 0.7 / 0.5 / 0.7 GB | 1.5 / 1.0 / – GB | 1.7 / 1.0 / 0.5 GB | 3.5 / 2.2 / – GB | 3.9 / 2.5 / 0.6 GB |
| NATS storage on disk | 253 MiB | 349 MiB | 931 MiB | 1,209 MiB | 1,581 MiB | 2,107 MiB |
| Embedding requests / tokens | – | 8,849 / 1.6 M | – | 25,204 / 2.7 M | – | 48,162 / 8.7 M |
| Answer latency, median / p95 | 272 / 818 ms | 340 / 964 ms | 123 / 374 ms | 192 / 434 ms | 260 / 7,095 ms | 231 / 8,100 ms |

- **Most of the extra wait is embedding**, which runs against semembed's 2-CPU cap. The graph, word index and doc links
  are ready after the time in the second row. A larger cap was not tried.
- **Idle cost hardly differs.** Two minutes after the questions with nobody asking, SemSource used 14 to 26 CPU seconds in
  120 s at either tier, NATS 2 to 3, and semembed at most 1.
- **No question is materially slower** by the harness's rule (1.5 times and 500 ms). The slowest are R01 and R02, the
  `code_impact` questions of #730, at 4.1 to 4.4 s and 7.1 s at Tier 0, 4.9 to 5.0 s and 8.0 to 8.1 s at Tier 1.
- **How it is measured.** Peak memory is the container's cgroup peak, file cache included; "without file cache" is the
  largest anonymous memory in samples taken every 15 s, so a short spike can be missed. Seed CPU is the last sample before
  the gate, up to 16 s early. The ready times in the second row also come from those samples.

## Deciding between the tiers

For questions like these, Tier 0 is enough. These sets say little about questions that share no words with their
answer: the beta.19 release check had one, over a small made-up corpus, that Tier 0 could not find and Tier 1 put first
(see [`ROADMAP.md`](../../../ROADMAP.md)). Dogfood's seven "loose" questions are the nearest thing here. Tier 1 changed
one verdict among them, L07, without finding its answer. The default tier is unchanged.

## Found along the way

- **L07's matcher is too loose.** `exclude` matches any result holding the word. Tightening it needs a new question-set
  version, so it was left alone here. Done since in set
  [v9](../README.md#comparability--read-this-before-quoting-a-number) (#794): these answers regrade
  to 33/36 at both tiers, and no graded question changes verdict between them. The scores above stay as set v8 gave them.
- **Dropped messages at Tier 1.** SemSource's log has `nats: slow consumer` errors on OSH (16) and sem* (49), and none at
  Tier 0 or on dogfood. This is the known limit in the beta.19 notes. Entity counts match Tier 0 and the embedding index
  reached its target revision; the cause was not looked into here. #795 later traced OSH's lines to two of
  SemEngine's graph-embedding watches, which fetch again what they drop (`tier0-vs-tier1-beta19/evidence/osh-t1-sc795/`,
  C360Studio/semengine#1098).
- **Type-check fallback.** One build-tagged folder each in semsource and semteams has no type-checked edges, at both
  tiers, as on beta.18.

## How it ran

Every leg starts from an empty store and is removed with its volumes afterwards. `W` holds the three corpora, and any
live stack is stopped first:

```bash
mkdir -p $W/dogfood
git archive 758a805 | tar -x -C $W/dogfood && rm -rf $W/dogfood/scripts/scorecard   # tree hash b4c2cfd9026b20b5
scripts/scorecard/corpus-osh.sh $W/osh                                              # tree hash 9b1e77bc0bf0291f
scripts/scorecard/corpus-rel.sh $W/rel
scripts/scorecard/results/tier0-vs-tier1-beta19/run-legs.sh $W \
  dogfood-t0 dogfood-t1 dogfood-t1-rep osh-t0 osh-t1 rel-t0 rel-t1
```

- **Configs.** [`tier0.json`](beta15-tier0/tier0.json) and [`tier1.json`](beta15-tier1/tier1.json) for dogfood and OSH,
  [`rel.json`](rel-v1/rel.json) and [`rel-tier1.json`](rel-v1-beta17-tier1/rel-tier1.json) for sem*. Each pair differs
  only in `graph.semantic_search` and `model_registry`. The overlay is
  [`compose.tvt19.yml`](tier0-vs-tier1-beta19/compose.tvt19.yml).
- **`dogfood-t0-rep` is the first Tier 0 run.** The runner did not yet sample CPU and waited longer before the idle
  reading, so Tier 0 was run again as `dogfood-t0`, the leg used above. After the runs, the runner got one more change:
  it leaves the line with the machine's result path out of `run.txt`, and that line was removed from the kept files.
- **Disk.** The lowest free reading was 13.2 GiB.
- **Files.** Answers are in `beta19-<leg>-B.json` and `beta19-rel-<tier>-inventory.json`; cost samples in
  `tier0-vs-tier1-beta19/evidence/`; the per-band tables in `compare-dogfood.txt`, `compare-osh.txt` and
  `compare-rel.txt`.

## Not covered

- Relationship and inventory questions over OSH (#680), and Tier 2.
- Run-to-run variance on OSH and sem*.
- semembed with more than 2 CPUs or on a GPU, another embedding model, or a restart on a kept store.
- Latency over the LAN, or with several agents asking at once.
