# SemSource — the case for sponsors and adopters

> **One-liner.** AI coding agents answer questions about your codebase three ways today: grep and
> read files, vector search, or a code graph. We measured all three head-to-head on the same
> questions: when the answer to *"what breaks if I change this?"* was spread over several files, the
> graph was the only one that gave it, in about a tenth of a second and with zero fabricated answers.

**Last verified:** 2026-08-13 · questions v4 / questions-osh v1 · commit `92b0d9f`
(v1.0.0-beta.6 RC) · apples-to-apples method in `scripts/scorecard/` (see *Refreshing this
page* below). Cost claims corrected 2026-12-30 (§2).

## 1. There is a class of question the other two approaches missed

Questions like *"what depends on this function?"* have answers scattered across files — an
automated checker proves no single file or passage contains the full answer, so the result is
structural, not cherry-picked. On those questions:

| approach | multi-file questions | context spent on them |
| --- | --- | --- |
| grep-and-read (agent floor) | 0/4 | 70.5 KB |
| vector search, top-20 (RAG) | 0/4 | 70.8 KB |
| **SemSource graph** | **4/4** | **7.8 KB** |

None of the three used a language server, which answers this kind of question inside one checkout.

Vector search fails even when handed its twenty best results: relationships are stored by the
graph, not hoped for by retrieval. On the "find me the right snippet" questions, RAG and the
graph tie — which is exactly the honest framing: *RAG finds passages; the graph knows structure.
Agents need both classes of answer, and only one tool provides both.*

## 2. What it costs, and what that comparison does not show

Answering the full 26-question set (identical questions, identical grading):

| approach | recall | total context an agent must ingest |
| --- | --- | --- |
| grep-and-read | 19/26 | 938 KB (~235k tokens) |
| vector search | 22/26 | 426 KB (~106k tokens) |
| **SemSource graph** | **26/26** | **347 KB (~87k tokens)** |

Read this table narrowly. "Grep-and-read" is a fixed procedure that is charged for whole files, on one
repository, without a language server. An earlier version of this page took "a ninth of the token
cost" from it: the four multi-file questions in §1, and two "what depends on
this?" questions that both ways answered (4.6 KB against 42 KB). That ratio says nothing about an agent that has a language server, and the replies have
grown since: those two cost 14.5 KB on v1.0.0-beta.20.

**Against `grep` plus a language server, SemSource costs more, not less.** On v1.0.0-beta.20 its replies are
2.8 to 2.9 times the bytes on eight questions over the sem\* repositories
([where they go](../scripts/scorecard/results/SUMMARY-923-reply-bytes.md)). On v1.0.0-beta.19 an agent that
wrote its own queries read 1.35 to 1.56 times as much on the same questions
([one pass](../scripts/scorecard/results/SUMMARY-agent-beta19.md)).

## 3. It scales — proven on a codebase we do not control

Pointed at Open Sensor Hub core (1,932 Java files — an early adopter's real workload, not a
benchmark): **32,157 entities indexed to full readiness in 20 minutes**, **10/10 questions
answered with zero fabricated answers** — its first cold run scored 9/10 and the miss was a
real bug in our Java parser, fixed and publicly re-verified. First-call latency stayed **near
flat at ~148 ms median at 5× the entity count** of our own repo (87 ms); the naive vector-scan
alternative degraded linearly to ~9 s per question on the same corpus. One honest bound: on
*total* context across this small set, vector search and the graph tie (162 vs 171 KB) — the
graph spent less only on the multi-file class and against the whole-file grep procedure.

## Why the numbers can be believed

- **Reproducible.** Questions, grader, and harness are published in `scripts/scorecard/`;
  grading is exact string matching — no LLM judging its own homework.
- **Self-honest.** Answers that vary between runs are reported as *unstable*, never silently
  resolved to the better result. Question sets are version-locked; scores are never quoted
  across versions or corpora.
- **It can hurt us.** The benchmark's first run at scale found three bugs in our own product;
  we filed them publicly the same day (#141, #142, #143). A benchmark that can embarrass its
  authors is one an adopter can trust.
- **Zero fabrication, both corpora.** Deterministic ingestion means the graph never invents an
  entity — the "must miss" questions miss, every run.

## Talking-point cheat sheet

- **For an adopter** (especially a Java shop): lead with §3 — *their* codebase shape, cold
  start, ~100 ms answers, nothing made up.
- **For a sponsor**: lead with §1. Do not claim lower token cost: §2 says why.
- **On "why not just RAG?"**: don't argue; point at the §1 table. RAG tied on snippets, lost on
  relationships — and impact analysis is what agents ask before touching production code.
- **Keep 26/26 humble**: "on our own repo, with a published, checker-gated question set." The
  moment it sounds like a leaderboard, you inherit every AI benchmark's credibility problem.

## Refreshing this page

The numbers above come from committed scorecard baselines — regenerate, then update the tables
and the *Last verified* stamp:

```bash
scripts/scorecard/corpus-osh.sh <dir>            # OSH corpus at its pinned SHA
scripts/scorecard/check-composition.py <corpus>  # gates before every scored run
scripts/scorecard/run.sh <label>                 # arm B (the product)
scripts/scorecard/arm-c-cosine.sh <label>        # arm C (vector floor)
scripts/scorecard/arm-a-grep.sh <corpus> <label> # arm A (grep floor)
scripts/scorecard/compare.sh results/<...>.json  # the per-band table
```

Source of record: `scripts/scorecard/results/SUMMARY-rc-beta6.md` (both corpora, at the
beta.6 RC; earlier baselines: `SUMMARY-v4-baseline.md`, `SUMMARY-osh-v1.md`). Rules that keep
the page honest: never mix corpora, never mix question-set versions, latency compares only
same-machine runs — and the summary's "do not claim" section binds this page too.
