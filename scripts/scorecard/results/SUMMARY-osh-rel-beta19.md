# OSH: relationship and inventory questions on v1.0.0-beta.19 (#680)

**On OSH, SemSource misses the v1 gate at both tiers, and `grep` plus a Java language server answers more for about a
sixth of the bytes.** It gets 3 of 6 relationship questions at Tier 0 and 4 at Tier 1, against 6 for the baseline. On
the inventory question it finds 10 of 13 entries at both tiers, against 12.

**The inventory's 10 is flattering.** Three of its six SemSource calls ask about a method by a name that neither the
question nor an earlier answer gives; the author knew it from writing the key. Without calls like that SemSource finds
**3 of 13** and the baseline 10. An agent starting from the question alone would land nearer those figures.

**Later check (#814):** the figures here without supplied names came from a script that missed some steps, OR06's among
them. One rule for every step gives lower scores for both ways, in
[`SUMMARY-supplied-names-beta19.md`](SUMMARY-supplied-names-beta19.md). The figures below are as published.

Tier 0 is word search only, the default. Tier 1 adds vector search through semembed.

**Date:** 2026-12-19 (UTC). **Corpus:** osh-core at `235c0eab`, a full clone with its 4,235 commits. **Image, machine and
embedder:** as in [`SUMMARY-tier0-vs-tier1-beta19.md`](SUMMARY-tier0-vs-tier1-beta19.md). One run per tier.

## Answers

| | `grep` + Java server | SemSource Tier 0 | SemSource Tier 1 |
| --- | --- | --- | --- |
| **Relationship questions correct** | 6/6 | 3/6 | 4/6 |
| Their entries found | 24/24 | 17/24 | 19/24 |
| Wrong assertions | 0 | 0 | 0 |
| Context | 20,134 B | 124,959 B | 128,402 B |
| **Inventory entries found** | 12/13 | 10/13 | 10/13 |
| The same, without names supplied by hand | 10/13 | 3/13 | 3/13 |
| Wrong assertions | 0 | 0 | 0 |
| Context | 6,033 B | 25,165 B | 32,399 B |

- **A relationship question is correct only when every entry of its key is found.** The gate's marks are 5 of 7 and 80%.
- **Zero wrong assertions proves little here.** Only a list returned as complete can count as wrong, and SemSource marked
  every Java list incomplete. Checked by hand against the Java server, its lists of callers outside tests were all right.
- **These figures do not compare with the sem\* ones.** A sem\* relationship question gets one call; these get two or three.
  The sem\* inventories also contain calls that name a symbol. Whether those were supplied by hand was not checked.

## Question by question

| Question | Kinds | Baseline | Tier 0 | Tier 1 | What was missed, and why |
| --- | --- | --- | --- | --- | --- |
| OR01 who extends `AbstractSensorModule`, and which guides explain it | code, docs | 5/5 | 5/5 | 5/5 | |
| OR02 the guide's removed `IMultiSourceDataProducer`, and the commit that removed it | docs, commit | 2/2 | 2/2 | 2/2 | |
| OR03 the cloning library: where declared, which version, who uses it | config, code | 5/5 | **0/5** | **1/5** | Commits fill all 25 search results at Tier 0 (#809). Nothing finds classes by the library they import (#810) |
| OR04 Lucene: where declared, who uses it, what builds on that | config, code | 6/6 | **5/6** | **5/6** | OSH declares it with its own `embeddedApi`, which is not ingested (#807). The five found rest on a class name supplied by hand; without it, 0/6 |
| OR05 the commit that introduced `ConfigValidator`, and where it runs | commit, code | 2/2 | **1/2** | 2/2 | The commit's message does not name the class (#639). Vector search finds it at rank 16 of 25 |
| OR06 the commit that added `${...}` expansion, and what expands today | commit, code | 4/4 | 4/4 | 4/4 | |
| OI01 the inventory: replay speed in two services, its doc and its commits | all but config | 12/13 | 10/13 | 10/13 | Two of four commits and the class that paces SOS records |

- **OI01 in detail.** `code_search "replaySpeed"` finds nothing, because literals are matched in Go only (#796). That text
  is all that joins the two services. The two missed commits say "replaying" where the query says "replay"; Tier 0 does
  not match word forms (C360Studio/semengine#665), and Tier 1 misses them as well. The baseline's one miss, `isReplayRequest`,
  is the method it asked the Java server about: the server lists uses, not the declaration.
- **No miss needs a type checker.** That is the trigger #801 waits for, and it did not fire. The four users of the cloning
  library can be read from their import lines, and every caller list outside tests already matches the Java server's.
- **Test callers are missing.** A Java test in the same package as its class gets no link (#808). The questions ask about
  code outside tests, so this costs nothing here.

## Cost

| | Tier 0 | Tier 1 |
| --- | --- | --- |
| Entities | 32,670 | 32,670 |
| Seed time, start to harness gate | 8 min 19 s | 23 min 4 s |
| Seed CPU seconds, SemSource / NATS / semembed | 677 / 1,620 / – | 1,003 / 2,150 / 2,320 |
| Peak memory, SemSource / NATS / semembed | 2.5 / 2.5 / – GB | 2.7 / 2.6 / 0.7 GB |
| NATS storage on disk | 1,099 MiB | 1,407 MiB |

- **One disturbance.** Another session ran `find` over the whole disk for about two minutes between 19:15 and 19:20 UTC,
  inside the Tier 1 seed. The embedder's CPU rate was 1.70 s per second in that window and 1.79 after it, so the seed time
  may be up to a minute long. No answer depends on it.
- **The Java server's own cost:** 45 s to import and build OSH once its Gradle files were downloaded, then 0.04 to 0.23 s
  an answer, and 2.2 s for the first. Its time is not in the result files, where its answers are replayed.
- SemSource's log has 16 `nats: slow consumer` errors at Tier 1 and none at Tier 0, as on OSH without history (#795).

## The older OSH questions, with history

[`questions-osh.json`](../questions-osh.json) also ran on this corpus. It scores 12/13 at Tier 0 and 13/13 at Tier 1,
against 13/13 at both on the copy without git history. C03 is the miss: its answer was at rank 19 of 20 and fell off once
4,235 commits were in the index (#809). The corpora differ, so this is not a regression in the product.

## How it ran

```bash
scripts/scorecard/corpus-osh-rel.sh $W/osh
K=scripts/scorecard/results/osh-rel
for t in 0 1; do
  LEG_CONFIG=$K/osh-rel-tier$t.json LEG_HOOK=$K/score.sh \
    scripts/scorecard/results/tier0-vs-tier1-beta19/run-legs.sh $W osh-t$t-history
done
# Without supplied names: $K/byhand.py at d29e0a2, since replaced by scripts/scorecard/supplied-names.py (#814)
```

- **Keys.** [`osh-rel/keys.md`](osh-rel/keys.md), read by hand in the checkout and committed in 9d87e50, before SemSource or
  the Java server had answered. One later change, made before Tier 1 was scored: OR02's page title now carries the
  file-name prefix SemSource gives passages. It changes no verdict.
- **The Java server** is Eclipse JDT Language Server 1.64.0 (sha256 `3621cbc4…5debdf6fd`), run before any stack and never
  beside one. [`jdtls-query.py`](../jdtls-query.py) ran in a throwaway container: `eclipse-temurin:21-jdk`
  (`sha256:66219c40…f572935c`) for OSH's Gradle build, with the Java 25 runtime of `eclipse-temurin:25-jre`
  (`sha256:b70934a4…1083d8fa`) for the server. It imported 16 projects with no errors.
  [`jdtls-answers.json`](osh-rel/jdtls-answers.json) holds its answers.
- **Baseline steps** are fixed `grep`, `git log` and server commands. Their bytes are a floor: the files an agent would
  then open are not charged. In the result files this way is still called `grep-gopls`.
- **Files.** `beta19-osh-t{0,1}-history-{relationship,inventory,B}.json`, and cost samples in
  `tier0-vs-tier1-beta19/evidence/osh-t{0,1}-history/`.

## Not covered

- Run-to-run variance: each tier ran once.
- Other OSH repositories, so no question crosses a repository boundary here (#682 is about that).
- What an agent would ask by itself. Both ways follow fixed steps, and some were handed a name.
