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
| R01 | semengine function ← semsource caller | miss | 12,086 | 874 | all 34 dependents in one page (`limit: 100`), every one in semengine, `complete: true`; semsource's `buildBodyResolver` absent | #576, #581 |
| R02 | same, with a same-repository control | miss | 1,722 | 343 | control `fuseSeeds` found; semsource's `resolveCodeFile` absent, `complete: true` | #576, #581 |
| R03 | the inventory question, whole: a dependent in each repository, the governing ADR **and** the governing spec | miss | 1,591 | 234 | both `ManifestPayload` structs found (one per repository), with only `container` and `references` relations: no dependent, no doc | #637, #621/#622, #640 |
| R04 | semsource ADR + semteams tools doc | **correct** | 35,447 | 233 | | |
| R05 | config in two repositories | miss | 6,955 | 70 | the dependency entities exist with versions, but the prose question ranks go.mod-parsing code above them | #638 |
| R06 | code symbol → commit | miss | 7,048 | 58 | no read walks symbol → file → commit; the commit's words do not name the symbol | #639 |
| R07 | code symbol → governing doc | miss | 4,098 | 148 | no doc-to-code link in this image | #621, #622 |

Schema overhead: 10,005 bytes for 9 tools, per session. Three repeats per question; no question was UNSTABLE.
Latency is this machine's only.

Same-repository answers were right where the band checked them: R02's control and R01's 34 semengine dependents.
Every missing cross-repository fact came back with `complete: true` and no note (R01, R02); the inventory run shows the
same for both structs' empty dependents (below). R03 needs every kind of evidence (`test-matcher.sh` section 11): an
answer missing either repository's dependent, the governing ADR or the governing spec misses, and AGENTS.md alone does
not stand in for them.
R07 also showed a name collision: `buildPayloadRegistry` exists in both semsource and semteams, and both came back.

## The inventory question, both ways

"What in semsource and semteams depends on semsource's manifest payload, and which ADRs and specs govern it?"
[`inventory.sh`](../inventory.sh), graded by [`inventory-grade.jq`](../inventory-grade.jq) against the hand-written key
([`rel-v1/inventory-key.md`](rel-v1/inventory-key.md), 11 entries: 5 code, 6 docs). An entry counts only from evidence
in its own repository and file, inside its span or section. Result file: [`rel-v1-inventory.json`](rel-v1-inventory.json)
(`status: scored`; local and served heads both at the pins).

| Way | Calls | Found | Missed | Wrong assertions | Files outside the key | Bytes | Tokens (est., bytes/4) | Wall ms |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `grep` + `gopls` v0.20.0 | 4 | **11/11** | none | 0 | 30 | 33,363 | ~8,340 | 6,924 |
| SemSource MCP | 3 | 2/11 (K4, D4) | K1 K2 K3 K5 D1 D2 D3 D5 D6 | **2** | 14 | 10,527 | ~2,631 | 308 |

What was counted:

- **Wrong assertions** are claims the key contradicts, counted only from a dependents list SemSource returned whole
  (`complete: true`, as many entries as its total). SemSource made two: semsource's `ManifestPayload` has
  `dependents.total: 0, complete: true` while K1 and K3 depend on it, and semteams' copy has the same while K5 depends
  on it (#637). The grep way asserts nothing about completeness, so it can make none.
- **Files outside the key** are files a way returned evidence from that hold no key entry: search hits, not claims.
  Most of the grep way's 30 are the docs step's 158 lines from 32 Markdown files, which an agent would still read to
  find the 6 that govern; those reads are not charged, so the grep way's bytes are a floor. The rest are test files
  gopls and grep list. SemSource's 14 are 12 files of ranked passages (both roadmaps, semteams
  ADR-036/041/056, semengine ADR-066, port ledgers and READMEs), the seed's own file and `ManifestSource`'s file. Its two
  ADR-0003 passages sit in a key file (D6) but not in the governing section, so they count neither as found nor outside.

What the two ways show:

- **SemSource is cheaper and mostly wrong.** It found semteams' copy of the type (K4) and the AGENTS.md Architecture
  passages (D4). It cannot name either governing spec (D1, D5), because default doc ingest skips `openspec/` entirely,
  `openspec/specs` included (#640). Its doc search returned two ADR-0003 sections, but not the amendment that governs the
  manifest (D6), and neither ADR-0001 nor ADR-0013 (D2, D3).
- **The grep way is right but over-inclusive.** `gopls` found every semsource reference and, by design, none in
  semteams: the copy is linked by its wire type, not by an import, so only `grep` found K4 and K5.
- **What a correct SemSource answer needs:** struct dependents (#637), specs in the index (#640), and doc-to-code links
  (#621, #622) for docs that name the code. Finding the contract copy needs no new edge: name search already returns
  both types (K4), and the copy's own dependent (K5) waits on #637 like semsource's.
- **A failed measurement is not a miss.** Run with `SCORECARD_CALL_TIMEOUT=0.001`, with a `gopls` that fails, or
  against a fake server whose replies are `deferred: true, defer_reason: index_not_ready`, the script writes
  `status: unscorable` with the failures and no grade, and exits 3; a reply with a malformed second frame is classified
  the same way (`test-matcher.sh` section 13). Against three empty repositories, a port with no stack, or a stack whose
  semantic index is still catching up, it refuses to measure (exit 2).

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

Boot to `phase: ready` with `index.ready` took about 9 minutes on the mini (23:06 to 23:15 UTC). The band and the
inventory were rerun after each review round with these exact commands under `bash -e`, which exited 0: `run.sh` now
prints "no doc-band questions in this set" where it used to divide by zero, and its doc-band statistics on the
existing sets are unchanged.

## Not covered

- A laptop leg, Tier 1, R1 rank stability, and arms A and C on this corpus.
- One run. Latency figures compare with nothing.
- The proposal's decision 1 says the `url` gives the dogfood slugs. For code, docs and config the clone **directory
  name** does, so `corpus-rel.sh` names each directory by its URL slug. The first boot used plain names, minted
  `semteams`-style code slugs, and was discarded before scoring (`-p semrel down -v`).
