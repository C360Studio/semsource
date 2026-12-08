# rel-v1: the relationship band and the inventory question, first result (#610)

A new series. Every earlier set runs on one repository; this one asks questions whose answer needs two repositories
or two kinds of thing (code, docs, config, commits), where a language server has no answer. It is its own comparability
domain (`questions_version` 2001) and never compares with dogfood or OSH results. It is the **"before"** for milestone
K's linking work (#576/#581 on PR #587, #621, #622, #609), none of which is in this image.

**Date:** 2026-12-08. **Image:** the released `ghcr.io/c360studio/semsource:1.0.0-beta.15@sha256:16e1992d36d727067d4f3e51c400c677a05a7c60418f50e780e2e08daa80fa40`,
Tier 0 ([`rel-v1/rel.json`](rel-v1/rel.json)), fresh NATS storage, compose project `semrel` on the Intel Mac mini
(i7-8700B) beside the live dogfood stack, which no command named. **Corpus:** [`corpus-rel.sh`](../corpus-rel.sh):
semsource `6698e9a071a9` (483 commits), semengine `08a477cdd891` (353), semteams `508a215872c5` (1,418), full clones
detached at those pins, read-only mounts. **42,918 entities.** Every entity carries the live dogfood instance's
repository slug (`github-com-c360studio-<repo>`); the smoke check found one code symbol and one commit per repository
under it.

## The band: 1/7

| Q | Kinds | Verdict | Context bytes | Latency ms (first call) | Why it is not correct | Issue |
| --- | --- | --- | --- | --- | --- | --- |
| R01 | semengine function ← semsource caller | miss | 9,121 | 772 | 34 same-repository dependents, `complete: true`; semsource's `buildBodyResolver` absent | #576, #581 |
| R02 | same, with a same-repository control | miss | 1,722 | 331 | control `fuseSeeds` found; semsource's `resolveCodeFile` absent, `complete: true` | #576, #581 |
| R03 | inventory, code half: semsource + semteams | miss | 1,585 | 226 | both `ManifestPayload` seeds found (one per repository), each with 0 dependents, `complete: true`, no note | #637 |
| R04 | semsource ADR + semteams tools doc | **correct** | 35,447 | 240 | | |
| R05 | config in two repositories | miss | 6,955 | 66 | the dependency entities exist with versions, but the prose question ranks go.mod-parsing code above them | #638 |
| R06 | code symbol → commit | miss | 7,048 | 53 | no read walks symbol → file → commit; the commit's words do not name the symbol | #639 |
| R07 | code symbol → governing doc | miss | 4,098 | 176 | no doc-to-code link in this image | #621, #622 |

Schema overhead: 10,005 bytes for 9 tools, per session. Three repeats per question; no question was UNSTABLE.
Latency is this machine's only.

Same-repository answers were right where the band checked them: R02's control and R01's 34 semengine dependents.
Every missing cross-repository or cross-kind fact came back with `complete: true` and no note (R01, R02, R03).
R07 also showed a name collision: `buildPayloadRegistry` exists in both semsource and semteams, and both came back.

## The inventory question, both ways

"What in semsource and semteams depends on semsource's manifest payload, and which ADRs and specs govern it?"
[`inventory.sh`](../inventory.sh), graded against the hand-written key ([`rel-v1/inventory-key.md`](rel-v1/inventory-key.md),
9 entries: 5 code, 4 docs). Result file: [`rel-v1-inventory.json`](rel-v1-inventory.json).

| Way | Calls | Found | Missed | Bytes | Tokens (est., bytes/4) | Wall ms |
| --- | --- | --- | --- | --- | --- | --- |
| `grep` + `gopls` v0.20.0 | 4 | **9/9** | none | 33,363 | ~8,340 | 10,669 |
| SemSource MCP | 3 | 2/9 (K4, D4) | K1 K2 K3 K5 D1 D2 D3 | 10,527 | ~2,631 | 833 |

- **SemSource is cheaper and mostly wrong.** It found semteams' copy of the type (K4) and the AGENTS.md payload pattern
  (D4). It asserted that neither `ManifestPayload` has any dependent (`total: 0`, `complete: true`) when semsource's has
  three production ones (#637). It cannot name the governing spec (D1), because default doc ingest skips `openspec/`
  entirely, `openspec/specs` included (#640). Its doc search returned ADR-0003 and unrelated passages, not ADR-0001 or
  ADR-0013 (D2, D3), which name the payload only in passing.
- **The grep way is right but over-inclusive, and its figure is a floor.** `gopls` found every semsource reference and,
  by design, none in semteams: the copy is linked by its wire type, not by an import, so only `grep` found K4 and K5.
  The docs step returned 158 lines from 32 files for the 4 that govern the payload; an agent would still read them to
  tell which, and those bytes are not charged.
- **What a correct SemSource answer needs:** struct dependents (#637), specs in the index (#640), and doc-to-code links
  (#621, #622) for docs that name the code. Finding the contract copy needs no new edge: name search already returns
  both types (K4), and the copy's own dependent (K5) waits on #637 like semsource's.

## Comparability, checked

`compare.sh` refused both mixed pairs (task 2.4), with real result files:

```text
$ compare.sh results/rel-v1-B.json <beta15-tier0-dogfood-B regraded with questions.json v8>
refusing: questions_version mismatch (2001 vs 8 in …/dogfood-v8.json) — re-run both sides on one set   (exit 1)
$ compare.sh results/rel-v1-B.json results/osh-v1-B.json
refusing: questions_version mismatch (2001 vs 1 in results/osh-v1-B.json) — re-run both sides on one set   (exit 1)
```

The v8 file was a scratch copy of `beta15-tier0-dogfood-B.json` regraded with `regrade.sh`; no committed result changed.

## How it ran

```sh
W=<workdir>
scripts/scorecard/corpus-rel.sh $W/corpus
mkdir -p $W/configs && cp scripts/scorecard/results/rel-v1/rel.json $W/configs/
SEMREL_CONFIGS=$W/configs SEMREL_CORPUS=$W/corpus SEMSOURCE_CONFIG=rel.json docker compose -p semrel \
  -f docker-compose.yml -f scripts/scorecard/results/rel-v1/compose.rel.yml up -d nats semsource
SEMSOURCE_HTTP_PORT=38080 SCORECARD_QUESTIONS=scripts/scorecard/questions-rel.json scripts/scorecard/run.sh rel-v1-B
GOPLS=$W/tools/gopls SEMSOURCE_HTTP_PORT=38080 scripts/scorecard/inventory.sh $W/corpus rel-v1-inventory
```

Boot to `phase: ready` with `index.ready` took about 9 minutes on the mini (23:06 to 23:15 UTC). `run.sh` ends with a jq error in its doc-band precision
summary, because this set has no doc bands. It is printed after the results file is written, and `run.sh` is
unchanged for the existing series.

## Not covered

- A laptop leg, Tier 1, R1 rank stability, and arms A and C on this corpus.
- Wrong entries are counted by hand above, not by the script.
- One run. Latency figures compare with nothing.
- The proposal's decision 1 says the `url` gives the dogfood slugs. For code, docs and config the clone **directory
  name** does, so `corpus-rel.sh` names each directory by its URL slug. The first boot used plain names, minted
  `semteams`-style code slugs, and was discarded before scoring (`-p semrel down -v`).
