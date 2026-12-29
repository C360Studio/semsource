# SemEngine v0.1.0-beta.1 on SemSource (#917)

The SemSource side of [semengine#932](https://github.com/C360Studio/semengine/issues/932): the five points of its
Definition of Done, at tier 0 and at tier 1 with semembed, on a SemSource built wholly on `v0.1.0-beta.1`. Run on
2026-12-28 on the mini (EvilLabMini, Intel Macmini8,1, Docker Desktop 29.9.3 with 10 CPUs, Compose 5.7.1), each run in
its own containers, with the dogfood stack down.

| Input | Value |
| --- | --- |
| SemEngine | `ff6fcb44041d69a8eab8e61c7a14fe397949b987` (`v0.1.0-beta.1`; the tag was made on this commit on 2026-12-29, so the binaries below name it `v0.1.0-alpha.24.0.20261228182922-ff6fcb44041d`) |
| SemSource | `3dc6b87d` (native binary, SHA-256 `96c2481b…91a3c7`) for the corpus runs; `e3ca00aa` (SHA-256 `754a642f…a19a06a`) for the provider-fault rerun and the tier 0 compose rerun; the tier 1 compose image from `7d118d1a`. Commits after `3dc6b87d` change only tests, docs and the qualification scripts |
| Go | 1.27.5 (`golang:1.27.5-alpine` in the image) |
| NATS | `nats:2.15.4-alpine@sha256:fa092d22…a523` |
| Embedding provider | `ghcr.io/c360studio/semembed:0.2.1@sha256:22ea57c6…292e`, `Snowflake/snowflake-arctic-embed-s`, 384 dimensions |

## Result

Every check passed. The two workloads are those of semengine `docs/setup-plan.md`, "Consumer qualification evidence":
the versioned known-answer corpus, and SemEngine's own repository as the second workload.

| Point of #932 | Tier 0 | Tier 1 |
| --- | --- | --- |
| 1. Ingestion, bounded completion | corpus: pass; SemEngine repo: 26,180 entities, 0 lost, ready with the word index in 311 s | corpus: pass; SemEngine repo: ready with the embedding index in 2,191 s |
| 2. Answers, provenance, content bytes | pass (exact bodies, path and authority, absence, doc passage bytes) | pass, plus answers by meaning (`provenance: embedding`) |
| 3. A source edit replaces the answer | pass; no obsolete callee kept | pass |
| 4. Deletion and recreation | pass: retained with `entity.lifecycle.stale`, cleared under the same ID | pass |
| 5. Application restart; broker restart with persistent storage | pass: word index ready again 86 s after the application restart, 2 s after the broker restart; a new edit lands after it | pass: embedding index ready again 119 s and 1 s after them |

| Run | Checks |
| --- | --- |
| Known-answer corpus, foundation (tier 0, no word index) | 64/64 |
| Known-answer corpus, statistical (tier 0 default) | 67/67 |
| Desired source lifecycle, original and runtime-added sources | 33/33, 37/37 |
| Known-answer corpus, neural (tier 1) | 72/72 |
| Provider outage, stall and recovery (tier 1) | 15/15 |
| SemEngine repository through `docker-compose.yml`, tier 0 | 24/24 |
| SemEngine repository through `docker-compose.yml`, tier 1 | 27/27 |
| In-place upgrade: alpha.21 store on nats 2.14.10, then beta.1 on nats 2.15.4, started twice | 11/11 |

Files: [harness-results.json](harness-results.json) (every corpus check by name, with binary and corpus SHA-256),
[compose-tier0-results.jsonl](compose-tier0-results.jsonl), [compose-tier1-results.jsonl](compose-tier1-results.jsonl)
(each check with its detail and wait), their configurations, and [upgrade-results.jsonl](upgrade-results.jsonl). The
full harness reports, application and broker logs stayed on the mini.

## Review round 1 rerun

The first compose script required the word index only at tier 1, so the tier 0 run passed both restarts while
`embedding` (graph-lexical, at tier 0) read `degraded` with its revision caught up. In that run's log, body reads
timed out (`nats: timeout`) during the rebuild after the application restart; graph-lexical reads them again every
30 s. The script now requires `embedding.ready` at both tiers and records the last status when a wait times out. The
rerun above saw the word index ready within the bounds, so the earlier sample was the 30 s repair window, not a
SemEngine failure. The tier 1 restarts already required it and are unchanged. The script also pins `NATS_URL` to the
project's broker. The first runs logged only `nats://nats:4222`, so they used it.

## One SemSource defect found and fixed here

`TestProviderFailureAndRecovery` asserted two alpha.7 defects as they stood, so an upstream fix would fail it:
semengine#724 (a failed embedding not retried until a restart) and semengine#722 (a restart embedding stored passages
again). Both were fixed in alpha.8, but the neural lane does not run in CI, so nothing noticed. The first run here
failed exactly those two checks: the outage passage was sent again after recovery, and a restart sent no text. The
test now requires the fixed behaviour. Nothing looked like a SemEngine defect.

## Commands

```bash
GOTOOLCHAIN=go1.27.5 go build -o "$BIN" ./cmd/semsource
NATS=nats:2.15.4-alpine@sha256:fa092d225d8f01cf6a2e8dd0cb51f2dc9457a4cabc47996c18eb1c0bd79aa523

# Tier 0: the corpus, both tier 0 compositions, and the source lifecycle.
for profile in foundation bm25; do
  SETUP03A_BINARY="$BIN" SETUP03A_OUT="$EV/tier0-$profile" SETUP03A_IDENTITY=governed SETUP03A_PROFILE=$profile \
    SETUP03A_NATS_IMAGE=$NATS go test -tags=qualification -count=1 -v ./test/setup03a -run '^TestKnownAnswerCorpus$'
done
SETUP03A_BINARY="$BIN" SETUP03A_OUT="$EV/tier0-lifecycle" SETUP03A_IDENTITY=governed SETUP03A_PROFILE=foundation \
  SETUP03A_NATS_IMAGE=$NATS go test -tags=qualification,removal -count=1 -v ./test/setup03a \
  -run '^TestDesiredSourceLifecycleWithoutRecovery$'

# Tier 1: one semembed for both runs.
docker run -d -p 127.0.0.1:18081:8081 -e SEMEMBED_PORT=8081 -e SEMEMBED_MODEL=Snowflake/snowflake-arctic-embed-s \
  --cpus 4 ghcr.io/c360studio/semembed:0.2.1@sha256:22ea57c60e33bcb8ae9bfd4f08888340824ed48dbc0c85b981b19a69557a292e
SETUP03A_BINARY="$BIN" SETUP03A_OUT="$EV/tier1-neural" SETUP03A_IDENTITY=governed SETUP03A_PROFILE=neural \
  SETUP03A_PROVIDER=http://127.0.0.1:18081/v1 SETUP03A_NATS_IMAGE=$NATS \
  go test -tags=qualification -count=1 -v ./test/setup03a -run '^(TestKnownAnswerCorpus|TestProviderFailureAndRecovery)$'

# SemEngine's repository through the shipped image and compose file, as compose projects beta1q-t0 and beta1q-t1.
git init semengine && git -C semengine fetch --depth 1 https://github.com/C360Studio/semengine.git \
  ff6fcb44041d69a8eab8e61c7a14fe397949b987 && git -C semengine checkout FETCH_HEAD
TIER=0 WORKLOAD="$PWD/semengine" OUT="$EV/compose-t0" docs/testing/semengine-beta1/compose-workload.sh
TIER=1 WORKLOAD="$PWD/semengine" OUT="$EV/compose-t1" docs/testing/semengine-beta1/compose-workload.sh

# In-place upgrade (the old binary built from main at aec71eda with Go 1.26.12).
OLD_BINARY="$OLD" NEW_BINARY="$BIN" OUT="$EV/upgrade" docs/testing/semengine-beta1/upgrade-check.sh
```

[compose-workload.sh](compose-workload.sh) edits, deletes and restores `service/max_delivery_observer.go` in the
checkout and answers every check through HTTP fusion, GraphQL and `/source-manifest/status`.

## Measured, and what users may notice

- Compose's default semembed limit of 2 CPUs embedded about 590 entities a minute here, which would have missed
  the 45-minute ingestion bound. 9 minutes into the tier 1 run it was raised to 6 CPUs with
  `docker update --cpus=6` (the lever in `configs/tiers/README.md`), and ran at about 780 a minute after that.
- A watched Go edit took 107 to 131 s to reach the answers in the SemEngine repository; deletion was seen in 40 to
  46 s. In the small corpus an edit is seen at once. The cause was not traced. A likely one is the type check of the
  edited package, which a watched edit repeats for the whole package. Docker Desktop passes file creation and
  writes into the container, but not deletions (checked with `inotifyd`), so a deletion waits for the periodic pass.
- The upgrade starts on alpha.21's stored configuration with the same composition findings and no error, so
  `compositionGeneration` stays 11.

## Not checked

- Answer quality at tier 1 (scorecard bands). The compose tier 1 check asks a paraphrase and requires the answer to
  come from the embedding search; it does not grade the hits. The corpus paraphrase check does have a known answer.
- The OSH corpus, scale and latency baselines, and the laptop.
- Physical purge, clustering, generation (tier 2), TLS, NATS permissions and the integration suite locally (CI runs it).
- The broker restart in compose did not stop the application, so it shows only that the running application
  reconnects and keeps working. The corpus run covers a narrower durability promise: with the application stopped,
  an ingestion write acknowledged before the broker restart keeps its sequence after it, and a file edited while the
  application was down is re-ingested from source (`pending_broker_restart_*`, `broker_restart_reingested_*`).
