# osh-core Tier 0 on main fb8903dc against beta.19

**OR01 is back to 5/5.** After #848's dependent ordering (#855), `code_impact AbstractSensorModule` puts
`SensorSystem` and `SWEVirtualSensor` first and third on its first page. That page holds 25 of the 37 dependents
(`next_offset` 25, `complete` false). No score fell against beta.19 on any set. With semengine alpha.21 (#862),
`code_impact` took 46–62 ms on the plain leg (beta.19: 114–232 ms) and 47–62 ms on the history leg (beta.19:
112–225 ms). `graph_search` rose by 27–39 ms on the plain leg and 29–63 ms on the history leg, and stayed under 100 ms.
An agent would not notice that, so it is not called a regression here.

Two legs, each from a clean seed, on the mini (EvilLabMini), 2026-12-25. The image was built from main `fb8903dc`. The
baselines are beta.19 on the same machine and the same harness (`SUMMARY-tier0-vs-tier1-beta19.md`,
`SUMMARY-osh-rel-beta19.md`). The plain leg answers question (b). OR01 is in `relationship-osh.json`, and that set runs
only over the corpus with git history, so question (a) needed the second leg, `osh-t0-history`.

## OR01

| | beta.19 | PR #846 (before #848) | main fb8903dc |
| --- | --- | --- | --- |
| Found | 5/5 | 3/5 (missed E1, E2) | **5/5** |
| `code_impact` step | 265 ms, 30,190 B | 3,474 ms, 40,254 B | 738 ms, 40,612 B |
| Whole question | 339 ms | 3,543 ms | 814 ms |

AbstractSensorModule has 37 dependents now, against 2 at beta.19. The first page holds 25 of them and ranks the
outside dependents first, so `SensorSystem` and `SWEVirtualSensor` are back on it. The other 12 are on the next page. The
step costs 738 ms, against 3,474 ms before alpha.21.

## Plain leg (`questions-osh.json`, no history): against `beta19-osh-t0-B.json`

13/13 on both. Entities: 28,743 (beta.19: 28,467).

| Q | tool | beta.19 | main | beta.19 ms | main ms |
| --- | --- | --- | --- | ---: | ---: |
| D01 | doc_context | correct | correct | 187 | 168 |
| D02 | doc_context | correct | correct | 374 | 194 |
| C01 | code_context | correct | correct | 177 | 180 |
| C02 | code_context | correct | correct | 123 | 98 |
| C03 | code_search | correct | correct | 84 | 80 |
| I01 | code_impact | correct | correct | 209 | **62** |
| N01 | code_context | correct | correct | 30 | 31 |
| N02 | doc_context | correct | correct | 171 | 164 |
| P01 | code_impact | correct | correct | 232 | **60** |
| P02 | code_impact | correct | correct | 114 | **46** |
| G01 | graph_search | correct | correct | 36 | 69 |
| G02 | graph_search | correct | correct | 37 | 64 |
| G03 | graph_search | correct | correct | 38 | 77 |

Node body bytes are the same, except D01 (16,655 → 14,885 B) and N02 (16,355 → 16,193 B). The whole response
(`context_bytes`) changed on 11 of the 13 questions, 206,505 → 209,220 B in total.

## History leg: against `beta19-osh-t0-history-*.json`

| Set | beta.19 | main |
| --- | --- | --- |
| `relationship-osh.json` (SemSource found) | 17/24 | **19/24** |
| `inventory-osh.json` | 10/13 | 10/13 |
| `questions-osh.json` | 12/13 (C03 known miss) | 12/13 (C03 known miss) |

| Q | beta.19 | main | beta.19 ms | main ms |
| --- | --- | --- | ---: | ---: |
| OR01 | 5/5 | 5/5 | 339 | 814 |
| OR02 | 2/2 | 2/2 | 133 | 180 |
| OR03 | 0/5 | 1/5 | 64 | 92 |
| OR04 | 5/6 | 6/6 | 384 | 309 |
| OR05 | 1/2 | 1/2 | 922 | 527 |
| OR06 | 4/4 | 4/4 | 634 | 318 |

The OR03 and OR04 gains came in before this pin (PR #846 had them too). On the history leg's B set, `code_impact` and
`graph_search` move the same way as on the plain leg (I01 211 → 62 ms; G01–G03 36–38 → 67–99 ms).

## Cost

| | beta.19 osh-t0 | main osh-t0 | beta.19 history | main history |
| --- | --- | --- | --- | --- |
| Seed to gate | 7 min 18 s | 7 min 50 s | 8 min 19 s | 8 min 59 s |
| SemSource CPU after the B set | 608 s | 621 s | 692 s | 705 s |
| SemSource memory peak | 1,903 MiB | 1,888 MiB | 2,342 MiB | 2,328 MiB |
| NATS data | 953,772 KiB | 955,532 KiB | 1,125,388 KiB | 1,122,608 KiB |

The CPU and memory readings were taken 9–11 s after the gate, once the B set had run. Seed time rose 438 → 470 s
(+7.3%) on the plain leg and 499 → 539 s (+8.0%) on the history leg. Neither leg logged an ERROR line. The lowest free disk was 16.9 GiB.

## How it ran

```bash
docker build -t semsource-local:main-fb8903dc --build-arg VERSION=main-fb8903dc .    # at fb8903dc
scripts/scorecard/corpus-osh.sh $W/osh                                               # pin 235c0eab
scripts/scorecard/results/osh-t0-main-fb8903dc/run-legs.sh $W osh-t0
rm -rf $W/osh && scripts/scorecard/corpus-osh-rel.sh $W/osh
LEG_CONFIG=scripts/scorecard/results/osh-rel/osh-rel-tier0.json \
LEG_HOOK=scripts/scorecard/results/osh-t0-main-fb8903dc/score.sh \
  scripts/scorecard/results/osh-t0-main-fb8903dc/run-legs.sh $W osh-t0-history
```

`run-legs.sh`, `compose.yml` and `score.sh` in `osh-t0-main-fb8903dc/` are copies of the #678 and #680 files. Only the
results directory, the label prefix and the image changed. The NATS pin is the same as beta.19's (2.14.10). After the
run, the stacks, their volumes, the local image and the corpora were removed.

## Not covered and residual risk

- One seed per leg, so run-to-run variance is unknown. Whether the `graph_search` rise (27–63 ms) and the seed-time
  rise (+7.3%, +8.0%) last is not shown.
- Tier 1 was not run.
- The image is a local build, not a released, digest-pinned image. A release build of the same commit should match, but
  that was not checked.
