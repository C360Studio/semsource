# v1.0.0-beta.18 released image: dogfood, relationship and inventory (#674)

Steps 3 and 4 of #674, on the **released** `v1.0.0-beta.18` image. **The inventory finds 42 of 52 entries with 0 wrong
assertions**; `grep` plus `gopls` finds 43 with 0 wrong. Relationship is 4/7, now at the harness's gate. Dogfood stays
33/36. Three things did not go well: SemSource's inventory answers cost 2.2 times the bytes of `grep` plus `gopls`,
`code_impact` is 2 to 6 times slower (#730), and on the live mini none of `semengine` is type-checked (#729), which this
corpus does not show.

**Date:** 2026-12-15 (UTC). **Machine:** the Intel Mac mini (i7-8700B, x86_64/Darwin). One SemSource stack ran at a
time. **Image:**
`ghcr.io/c360studio/semsource:1.0.0-beta.18@sha256:5a9dc2ee6a8f27f69fcd9230f80c3e6c3c2937ea9a05d09ebd44a104acc0d213`,
publish run [49587022680](https://github.com/C360Studio/semsource/actions/runs/49587022680), tag on `52ebf26`.

| Band | beta.17 settled | **beta.18 at the gate** |
| --- | --- | --- |
| Inventory, set 2005 | not run (set 2002: 10/52, 6 wrong) | **42/52, 0 wrong** |
| Relationship (questions 2001) | 4/7 (3/7 at the gate) | **4/7** |
| Dogfood (questions v8) | 33/36 | **33/36** |

`run.sh` now waits for `doc_links.state` (#673), so doc links have landed before the first question. The separate
settled re-ask that beta.17 needed is gone.

## Inventory

| Way | Found | Wrong assertions | Bytes | Calls |
| --- | --- | --- | --- | --- |
| `grep` + `gopls` v0.20.0 | 43/52 | 0 | 63,590 | 19 |
| SemSource MCP | **42/52** | **0** | 138,971 | 22 |

| Question | SemSource | Missed | `grep` + `gopls` | Missed |
| --- | --- | --- | --- | --- |
| I01 manifest payload | 11/11 | | 11/11 | |
| I02 `SourceHandler` | 9/10 | D2 | 10/10 | |
| I03 `source_roots` | 10/10 | | 9/10 | D3 |
| I04 `graph.query.entity` | 5/12 | E2 E3 E4 E5 E6 E9 E12 | 6/12 | E2 E3 E4 E5 E6 E9 |
| I05 `NewBaseMessage` | 3/3 | | 3/3 | |
| I06 `parseSourceManifest` | 4/6 | U3 U4 | 4/6 | U3 U4 |

- **It reproduces the pre-tag figure.** Every question finds, misses and costs exactly what it did in #704's branch run
  ([`SUMMARY-704-ts-path-aliases.md`](SUMMARY-704-ts-path-aliases.md)), so that PR's last review changes moved nothing
  here.
- **It is not cheaper.** SemSource's answers hold 138,971 B against 63,590 B. The `grep` figure is a floor, since it
  leaves out the files an agent would still open, but the v1 gate's second criterion is not met on this set.
- **beta.17's 10/52 used fewer SemSource calls.** The 52 key entries are the same, but sets 2003 to 2005 added calls and
  a larger doc limit, so part of the gain comes from better questions.

Result: [`rel-v1-beta18-inventory-set2005.json`](rel-v1-beta18-inventory-set2005.json).

## Relationship band

R01, R02, R04 and R07 are correct; R03, R05 and R06 miss, as on beta.17 settled. R01 and R02 list the same 60 and 16
callers as before, now with `complete: false` (#711). Context is 95,649 B against 95,398 B.

**`code_impact` is slower (#730).** Three samples per question agree: about 5.0 s on R01 and 7.2 s on R02, against 2.4 s
and 1.1 s on beta.17. It is not seeding load, since the same calls took 6.5 to 7.4 s on the settled live stack. The
impact closure grew with the new edge kinds (R02: 43 to 186 nodes), which is the likely cause; nothing was profiled.

Results: [`rel-v1-beta18-B.json`](rel-v1-beta18-B.json), [`rel-v1-beta18/compare-rel.txt`](rel-v1-beta18/compare-rel.txt).

## Dogfood band

The same three questions miss (X02, L02, L07). Context falls from 651,581 B to 625,800 B, and the `tools/list` schema
grows from 10,175 B to 10,593 B. The store holds 9,461 entities, up from 7,828.

Results: [`beta18-tier0-dogfood-B.json`](beta18-tier0-dogfood-B.json),
[`beta18-tier0/compare-dogfood.txt`](beta18-tier0/compare-dogfood.txt).

## Readiness and disk

| Stack | Entities | `phase: ready` | Gate passed | Disk for container and NATS |
| --- | --- | --- | --- | --- |
| dogfood (`semb18`) | 9,461 | under 1 min | 2.5 min | not recorded |
| relationship (`semrel18`) | 50,713 | 2.6 min | 17.2 min | 2.49 GB + 1.61 GB |
| live mini, cold reseed, Tier 1 | 66,140 | 2.8 min | index 38.5 min, embeddings 87 min | 2.77 GB + 2.76 GB |

- `phase` read `degraded` for under a minute on both larger stacks. That is the 2-minute seed timeout, which recovers.
  No source lost anything on either.
- On `semrel18`, doc links reconciled at 18:26:44 (3,223 passages), after three passes that failed on index lag.
- On both graded stacks every module loaded. One build-tagged folder each in semsource and semteams fell back.

## The live mini

It moved by **clean reseed, not in place**, because #718 changed which declaration a name binds to. The steps and
readings are on [#674](https://github.com/C360Studio/semsource/issues/674#issuecomment-7743292687). It was stopped while
the bands ran, with its volumes kept, then started again on the same store: ready in about 2 minutes, index in 4,
embeddings in 6.

- **semengine is not type-checked there (#729).** Its `main` needs Go 1.26.12 and the image has 1.26.11, so the whole
  repository keeps hand-resolved edges. `code_impact BucketEntityStates` lists 0 dependents, with `complete: false` and
  a note, while the name is on 258 lines. This corpus pins an older semengine that the image can load.
- **It uses about 1.8 cores when idle** (two samples of 2 and 4 minutes, container CPU time). The type check runs on
  every one-minute sweep, but no beta.17 idle figure was taken, so the share it adds is not known.

## How it ran

Corpora and configs are those of [`SUMMARY-beta17-regrade.md`](SUMMARY-beta17-regrade.md): `git archive 758a805` minus
`scripts/scorecard` (tree hash `b4c2cfd9026b20b5`, rechecked) and a fresh `corpus-rel.sh` tree. From the repository
root, with `W` laid out as there and the live stack stopped:

```bash
export SEMSOURCE_HOST=127.0.0.1
dog() { SEMB18_CONFIGS=$W/configs-dog SEMB18_CORPUS=$W/dogfood SEMSOURCE_CONFIG=tier0.json docker compose -p semb18 \
  -f docker-compose.yml -f scripts/scorecard/results/beta18-tier0/compose.semb18.yml "$@"; }
rel() { SEMREL_CONFIGS=$W/configs-rel SEMREL_CORPUS=$W/rel SEMSOURCE_CONFIG=rel.json docker compose -p semrel18 \
  -f docker-compose.yml -f scripts/scorecard/results/rel-v1-beta18/compose.rel18.yml "$@"; }

dog up -d nats semsource && SEMSOURCE_HTTP_PORT=28080 \
  SCORECARD_QUESTIONS=scripts/scorecard/results/beta16-tier0/questions-v8-d10-86626c0.json \
  scripts/scorecard/run.sh beta18-tier0-dogfood-B
dog down -v

rel up -d nats semsource && SEMSOURCE_HTTP_PORT=38080 SCORECARD_QUESTIONS=scripts/scorecard/questions-rel.json \
  scripts/scorecard/run.sh rel-v1-beta18-B \
  && SEMSOURCE_HTTP_PORT=38080 scripts/scorecard/inventory.sh $W/rel rel-v1-beta18-inventory-set2005
rel down -v
```

A watcher would have stopped a run below 10 GiB of free disk; the lowest reading was 11.3 GiB. Both projects were
removed with their volumes. Harness output and pass logs are in `beta18-tier0/evidence/` and `rel-v1-beta18/evidence/`.

## Not covered

- Variance: each band ran once.
- Tier 1 for any band on beta.18, OSH, rank stability, arms A and C, and a laptop leg over the LAN.
- Any band on current `main` heads, where #729 would show.
