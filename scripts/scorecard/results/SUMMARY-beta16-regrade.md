# v1.0.0-beta.16 released image: the dogfood band and the relationship band (#657)

Step 4 of #657: the beta.15 dogfood regrade ([`SUMMARY-beta15-tier0.md`](SUMMARY-beta15-tier0.md), #387) and the
relationship band ([`SUMMARY-rel-v1.md`](SUMMARY-rel-v1.md), #610) repeated on the **released** `v1.0.0-beta.16`
image, with the same corpora, configs and harness. **Verdicts do not move on either band: dogfood 33/36, relationship
1/7, inventory 2/11.** What beta.16 adds shows up as bytes and, in one place, as latency. The milestone K links that
R01, R02 and R07 wait on exist on the live (watched) deployment. They are absent here because both bands ingest
each source once, and a one-shot source never gets them (#660, filed from this run).

**R03 does not carry #637's dependents note.** R03 asks `code_context`, whose reply has `"dependents": null`, and the
answer is byte-identical to beta.15's apart from the authority hash. The note is on `code_impact`. The inventory's
`code_impact {"query":"ManifestPayload"}` call carries it on both structs (below).

**Date:** 2026-12-09. **Machine:** the Intel Mac mini (i7-8700B, x86_64/Darwin), beside the live dogfood stack, which
was already on beta.16 (step 3) and was never named by these commands. **Image:**
`ghcr.io/c360studio/semsource:1.0.0-beta.16@sha256:9559bdb729d136edc68ea49ef8b9399cca6800373f2766d6833d4b02357dff23`,
publish run [48356084416](https://github.com/C360Studio/semsource/actions/runs/48356084416), tag on `08f81e3`.

## Dogfood band

| | | |
|---|---|---|
| Corpus | `git archive 758a805` minus `scripts/scorecard`, tree hash `b4c2cfd9026b20b5` (rechecked) | |
| Config | [`beta15-tier0/tier0.json`](beta15-tier0/tier0.json), unchanged | |
| Stack | `docker-compose.yml` + [`beta16-tier0/compose.semb16.yml`](beta16-tier0/compose.semb16.yml), project `semb16`, fresh NATS storage | |
| Set | `questions.json` v8 with D10 as at `86626c0`: [`beta16-tier0/questions-v8-d10-86626c0.json`](beta16-tier0/questions-v8-d10-86626c0.json) | |

**Why that set:** v8 is the current grader (#598). D10 tracks the SemEngine pin and the fixed corpus says alpha.5, so
#616 regraded dogfood against D10 as at `86626c0`. This run uses the same set, and beta.15's committed result is regraded
onto it for the comparison ([`beta16-tier0/beta15-dogfood-B-regraded-v8.json`](beta16-tier0/beta15-dogfood-B-regraded-v8.json)).
That regrade gives 33/36, as #616 reported.

| | beta.15 (regraded to this set) | **beta.16** |
|---|---|---|
| score | 33/36 | **33/36** |
| misses | X02, L02, L07 | X02, L02, L07 |
| entities | 7,828 | 7,828 |
| context bytes | 600,055 | **645,737 (+45,682, +7.6%)** |
| tools/list schema | 10,005 B | 10,175 B |

Per band: [`beta16-tier0/compare-dogfood.txt`](beta16-tier0/compare-dogfood.txt). Result:
[`beta16-tier0-dogfood-B.json`](beta16-tier0-dogfood-B.json).

**Every added byte is attributed.** Bodies and node counts are identical in all 36 answers.
- The 16 `doc_context` answers gain an `unlinked_mentions` block (#620–#622): 42,412 B of values plus 336 B of keys.
  The mentions are unlinked because the sources are `watch: false` (#660).
- Each of the 6 `code_impact` answers gains the 489-byte function-dependents note (#641, #576): 2,934 B.
- Those two add up to the whole +45,682 B.

**Latency: `doc_context` got slower.** The scored run's 382 / 1,093 ms (median / p95) ran while the live stack
re-seeded (about 200% CPU in each of its semsource and NATS containers), so it does not compare with beta.15's 159 / 603 ms. A back-to-back pair
on fresh storage, under the same steady load (the live stack's periodic reindex, about 140% CPU each), separates the
image from the load ([`beta16-tier0/latency-pair/`](beta16-tier0/latency-pair/compare.txt); same verdicts and bytes as
above):

| median ms (n) | beta.15 | beta.16 |
|---|---|---|
| all 36 | 161 (p95 563) | 271 (p95 870) |
| `doc_context` (16) | 169 | **325** |
| `code_impact` (6) | 561 | 587 |
| `code_context` (4) | 68 | 76 |
| `code_search` (10) | 64 | 63 |

One pair, one machine. The shift is confined to `doc_context`, the tool that now reads mentions. No cause is claimed.

## Relationship band and the inventory question

Run exactly as `SUMMARY-rel-v1.md` "How it ran", with
[`rel-v1-beta16/compose.rel16.yml`](rel-v1-beta16/compose.rel16.yml) (project `semrel16`, the beta.16 digest) in
place of `compose.rel.yml`. The corpus was rebuilt by `corpus-rel.sh` at the same pins. From `up` to the band's result file took
about 8 minutes (17:23 to 17:31 UTC); 42,918 entities, as beta.15.

| Q | beta.15 | **beta.16** | Context bytes | What changed |
|---|---|---|---|---|
| R01 | miss | miss | 12,086 → 12,575 | function note (+489); still 34 dependents, all semengine, `complete: true` |
| R02 | miss | miss | 1,722 → 2,211 | function note (+489); control `fuseSeeds` still found |
| R03 | miss | miss | 1,591 → 1,591 | nothing: `code_context`, `dependents: null`, no note |
| R04 | correct | correct | 35,447 → 41,025 | `unlinked_mentions` (+5,578) |
| R05 | miss | miss | 6,955 → 6,955 | nothing |
| R06 | miss | miss | 7,048 → 7,048 | nothing |
| R07 | miss | miss | 4,098 → 4,098 | nothing: no `mentioned_in` relation |

R03, R05, R06 and R07 are byte-identical to beta.15 once the authority hash is normalized. Results:
[`rel-v1-beta16-B.json`](rel-v1-beta16-B.json), [`rel-v1-beta16-inventory.json`](rel-v1-beta16-inventory.json)
(`status: scored`; served and local heads at the pins).

| Inventory way | Found | Wrong assertions | Bytes | Calls |
|---|---|---|---|---|
| `grep` + `gopls` v0.20.0 | 11/11 (unchanged) | 0 | 33,363 | 4 |
| SemSource MCP | 2/11 (K4, D4; unchanged) | **2 (unchanged)** | 10,527 → 11,111 | 3 |

- **SemSource's +584 B are #637's type-use note on both `ManifestPayload` structs.** Each still reads `total: 0, complete: true`.
- `inventory-grade.jq` counts a wrong assertion from `complete: true` alone, so the note does not change the count.
  Whether a disclosed omission should still count is a grader question. The instrument is unchanged here.
- The grep way's wall time (6.9 → 22.9 s) includes a Go toolchain download inside its `gopls` step. Its latency is not compared.

## Why R01, R02 and R07 still miss (#660)

Both bands' configs ingest each source once: `watch: false` and no `index_interval`, which
`internal/sourcespawn/components.go` makes a one-shot snapshot.
- **R07 (doc-to-code links).** Only the staleness lifecycle pass writes them. A frozen source never triggers that pass,
  so passages keep their mentions as `unlinked_mentions` and code nodes get no `mentioned_in`. Two boots of this store
  logged no lifecycle pass and no `doc links reconciled` record ([`rel-v1-beta16/evidence/one-shot-restart.jsonl`](rel-v1-beta16/evidence/one-shot-restart.jsonl)).
- **R01, R02 (cross-repository callers).** A caller links only on a pass that sees the peer's installed view. The three
  initial passes ran in parallel, and semsource's finished at 17:23:22Z, 11 s before semengine's view. No second pass
  follows. A restart repeated the order and the miss.
- **Contrast.** The live instance on the same image re-passes its watched sources. There, `NewBodyResolver` has 27
  semsource dependents (`linked_by: import_path_and_symbol`, `buildBodyResolver` among them), and `buildPayloadRegistry`
  is `mentioned_in` "SemSource § Architecture § Component pattern" ([`rel-v1-beta16/evidence/live-contrast.txt`](rel-v1-beta16/evidence/live-contrast.txt)).
  That is a different corpus (each repository's `main`), so it is evidence that the links exist, not a band score.
- **Diagnostic, not settled.** A fresh store with `index_interval: "60s"` added (project `semrel16d`) was meant to show
  the links arriving on the second pass. Instead, its name index stalled at `indexed_revision` 8,445, `lag` 12,973, for
  over five minutes, and every doc-link reconcile failed on `min_revision` ([`rel-v1-beta16/evidence/diagnostic-index-interval.jsonl`](rel-v1-beta16/evidence/diagnostic-index-interval.jsonl)).
  Not investigated. An edited config on an existing store does not apply (the retained configuration wins), so the
  diagnostic needed fresh storage.

## How it ran

```sh
W=<workdir>
git archive 758a805 | tar -x -C $W/dogfood && rm -rf $W/dogfood/scripts/scorecard   # b4c2cfd9026b20b5
mkdir -p $W/configs-dog $W/configs-rel
cp scripts/scorecard/results/beta15-tier0/tier0.json $W/configs-dog/
cp scripts/scorecard/results/rel-v1/rel.json $W/configs-rel/
scripts/scorecard/corpus-rel.sh $W/rel

SEMB16_CONFIGS=$W/configs-dog SEMB16_CORPUS=$W/dogfood SEMSOURCE_CONFIG=tier0.json docker compose -p semb16 \
  -f docker-compose.yml -f scripts/scorecard/results/beta16-tier0/compose.semb16.yml up -d nats semsource
SEMSOURCE_HTTP_PORT=28080 SCORECARD_QUESTIONS=scripts/scorecard/results/beta16-tier0/questions-v8-d10-86626c0.json \
  scripts/scorecard/run.sh beta16-tier0-dogfood-B

SEMREL_CONFIGS=$W/configs-rel SEMREL_CORPUS=$W/rel SEMSOURCE_CONFIG=rel.json docker compose -p semrel16 \
  -f docker-compose.yml -f scripts/scorecard/results/rel-v1-beta16/compose.rel16.yml up -d nats semsource
SEMSOURCE_HTTP_PORT=38080 SCORECARD_QUESTIONS=scripts/scorecard/questions-rel.json scripts/scorecard/run.sh rel-v1-beta16-B
GOPLS=$W/tools/gopls SEMSOURCE_HTTP_PORT=38080 scripts/scorecard/inventory.sh $W/rel rel-v1-beta16-inventory
```

The latency pair repeats the dogfood leg as projects `semb15x` (with `beta15-tier0/compose.semb15.yml` and
`SEMB15_*`) and then `semb16x`, labels `latency-pair-beta15` and `latency-pair-beta16`. Each stack ran alone and was
stopped, not removed, before the next started; no volume was deleted. On the mini, `docker pull` from an agent
shell needs the credential-helper shim.

## Not covered

- OSH, R1 rank stability, the fresh-storage repeat, setup03a and Tier 1, which #387 also ran. The owner asked for the
  dogfood and relationship bands.
- Arms A and C, and a laptop (over-the-LAN) leg.
- The relationship band under a config that re-passes (`watch: true` or an `index_interval`). The diagnostic
  attempt stalled (above). That is the comparison that would show the K links scoring.
- The cause of the `doc_context` latency rise, and the `semrel16d` index stall.
