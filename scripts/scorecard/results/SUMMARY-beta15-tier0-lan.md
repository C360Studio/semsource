# v1.0.0-beta.15, tier 0 dogfood, read from a laptop over the LAN (#600)

A follow-up to [`SUMMARY-beta15-tier0.md`](SUMMARY-beta15-tier0.md). SemSource runs only on the mini; a laptop
on the same LAN ran the scorecard against it as a read-only consumer (owner, 2026-12-07). **The laptop got the
same answers as the mini, byte for byte.** Each client's latency is recorded, but the two do not compare. This is a new series: it does not compare
with the beta.10 or beta.15 regrades, which ran over loopback on other stacks.

**Date:** 2026-12-08. **Stack:** the released image `ghcr.io/c360studio/semsource:1.0.0-beta.15@sha256:16e1992d…fa40`
on the frozen dogfood corpus `b4c2cfd9026b20b5` (hash rechecked), Tier 0 with [`beta15-tier0/tier0.json`](beta15-tier0/tier0.json),
fresh NATS storage, compose project `semb15lan` on the Intel Mac mini (i7-8700B), beside the live dogfood stack,
which it did not touch. `docker-compose.yml` plus [`beta15-tier0/compose.semb15.yml`](beta15-tier0/compose.semb15.yml)
plus [`beta15-tier0-lan/compose.lan.yml`](beta15-tier0-lan/compose.lan.yml), which adds the mini's LAN address to
the SemSource port. **Set:** dogfood `questions.json` v7 from `86626c0`. 7,828 entities.

| Leg | Client | Path | Score | Misses | Context bytes | Latency median / p95 (ms) | Answer hash |
| --- | --- | --- | --- | --- | --- | --- | --- |
| [`beta15-tier0-dogfood-lan-mini`](beta15-tier0-dogfood-lan-mini.json) | the mini (x86_64) | loopback | 28/36 | I01, X02, P01–P04, L02, L07 | 600,055 | 166.5 / 579 | `d10e29cb7593…` |
| [`beta15-tier0-dogfood-lan`](beta15-tier0-dogfood-lan.json) | laptop, Apple M3 Pro (arm64) | LAN, `192.168.1.54:28080` | 28/36 | the same | 600,055 | 163 / 558 | `d10e29cb7593…` |

- **Answers:** the hash is `jq -c '[.results[]|{id,verdict,answer}]' <file> | shasum -a 256`, in full
  `d10e29cb75935e8c36ad1f9ef6189581bbcd475363ec152630d940d17c51a903` for both legs.
- **Score:** 28/36 is the committed grader's figure, with the misses the beta.15 regrade explains (#598).
- **Latency:** each figure is what that client saw, timed around the whole MCP call including the client's own
  `curl`, `sed` and `jq`. The two legs differ in both the client (M3 Pro against i7-8700B) and the path (LAN
  against loopback), so they cannot say how much time the LAN adds; `scripts/scorecard/compare.sh` flags the pair
  for its two architectures. One run each, a few minutes apart, on a host shared with the live dogfood stack.
- **The hash differs from `beta15-tier0-dogfood-B`'s** although the verdicts are identical: each fresh stack mints
  its own platform id (`semsource-cedb12` here), and that id is part of every handle in the answers. Only the first
  question's difference was inspected.

## How it ran

On the mini, with `W` holding the corpus (`git archive 758a805`, minus `scripts/scorecard`), the config and the
question file:

```sh
export SEMB15_CONFIGS=$W/configs SEMB15_CORPUS=$W/dogfood SEMB15_LAN_ADDR=192.168.1.54 SEMSOURCE_CONFIG=tier0.json
O=scripts/scorecard/results
docker compose -p semb15lan -f docker-compose.yml -f $O/beta15-tier0/compose.semb15.yml \
  -f $O/beta15-tier0-lan/compose.lan.yml up -d nats semsource
SEMSOURCE_HTTP_PORT=28080 SCORECARD_QUESTIONS=$W/questions-86626c0.json scripts/scorecard/run.sh beta15-tier0-dogfood-lan-mini
```

On the laptop, from a clone at `8fcd615`, with no access to the mini beyond that port:

```sh
SEMSOURCE_HOST=192.168.1.54 SEMSOURCE_HTTP_PORT=28080 SCORECARD_QUESTIONS=/tmp/q-86626c0.json \
  scripts/scorecard/run.sh beta15-tier0-dogfood-lan
```

The laptop posted its numbers and result file on #600; the file here is that one (SHA-256 `b7e30d3c680f…6dd81`).

## Not covered

- OSH, Tier 1 and R1 from the laptop.
- LAN overhead: not determined. It needs the same client on both paths, and one run per client is all there is.
- Wi-Fi against wired: the laptop's link type was not recorded.
