# #818: the v1 marks, asked by an agent that writes its own queries (beta.19)

**Verdict:** an agent with only the question text and SemSource's seven read tools meets the v1 score marks at Tier 0 on
all four sets, but it meets the "zero wrong claims" half on only one: OSH inventory at Tier 0. Tier 1 misses both OSH
score marks. The same agent given `grep`, `git` and a language server instead scores at or above SemSource on every set,
lists fewer false items, and reads less: 1.13 MB in 135 calls, against 1.99 MB in 290 at Tier 0 and 1.98 MB in 231 at
Tier 1.

One pass of 63 sessions, no repeats (owner, 2026-12-20), on the released v1.0.0-beta.19 image. Model `claude-opus-5-5` at
effort medium, Claude Code 2.1.353, `claude -p` under the claude.ai Max login. **$24.03 at list price** for 10.1 M
tokens; no usage limit or overage was met, and no session was void or asked twice. Records, verdicts and transcripts:
[`agent-beta19/`](agent-beta19/). The fixed-query scores in [ROADMAP](../../../ROADMAP.md) are a different measurement
and are not compared with these.

## The marks

The marks (owner, 2026-12-10) ask for at least 80% of the inventory entries, and 5 of 7 on the relationship band
(5 of 6 on OSH), each with zero wrong claims. A wrong claim is an item that is not true, or a list called complete
that misses a key entry.

| Set (mark) | Baseline: shell, `grep`, language server | SemSource Tier 0 | SemSource Tier 1 |
| --- | --- | --- | --- |
| sem\* inventory (60/74) | 70, 12 false items | 67, 20 false items | 65, 18 false items |
| sem\* relationship (5/7) | 6, 9 false items, 1 list wrongly complete | 6, 9 false items, 1 list wrongly complete | 6, 6 false items, 1 list wrongly complete |
| OSH inventory (11/13) | 12, 1 list wrongly complete | **11, none wrong: met** | 10, 1 false item |
| OSH relationship (5/6) | 6, none wrong | 5, 1 false item | 4, 5 false items |

On score alone, Tier 0 meets all four marks and Tier 1 meets the two sem\* ones. The baseline arm is not held to the
marks; it shows what an agent finds without SemSource. R03 is graded from I01's session, as planned, so I01's false
items count in both sets.

| Set | Baseline bytes / calls | Tier 0 bytes / calls | Tier 1 bytes / calls |
| --- | --- | --- | --- |
| sem\* inventory | 620,411 / 67 | 839,615 / 122 | 965,446 / 111 |
| sem\* relationship (with I01) | 419,234 / 38 | 398,326 / 54 | 502,326 / 56 |
| OSH inventory | 22,734 / 7 | 229,254 / 42 | 97,460 / 12 |
| OSH relationship | 68,564 / 23 | 526,513 / 72 | 410,760 / 52 |

Bytes are what the tools returned to the agent. The baseline's shell cuts output at 30,000 characters, as Claude Code's
own does; no SemSource answer was cut.

## Misses and their causes

Each missed key entry was looked up in that session's tool results: was it shown to the agent and left out of its
answer, was only its file shown, or was it never shown?

| Arm | Missed | Shown, left out | File shown, not the entry | Never shown |
| --- | --- | --- | --- | --- |
| Baseline | 6 | 3 | 3 | 0 |
| Tier 0 | 11 | 6 | 1 | 4 |
| Tier 1 | 15 | 8 | 2 | 5 |

- **Shown and left out** is the largest cause in every arm: the AGENTS.md architecture section (I01 D4), the README's
  submodule section (I03 D4), `handleQueryEntityNATS` (I04 E4), the OSH replay helpers (OI01 R3, R4, R5) and the H2
  datastore's `build.gradle` (OR04 B1). The tools found them; the agent did not judge them part of the answer.
- **Never shown** happens only with SemSource: ADR-0001's consumer impact (I01 D2), the graph gateway's resolvers
  (I04 E5, E6 at Tier 0), semteams' tools README (R04 D1), `createReader` in the UI (I07 T6), `SOSServlet.handleRequest`
  at Tier 1 (OI01 R4) and `SMLUtils` (OR03 U4).
- Per question: [`agent-beta19/`](agent-beta19/) holds every session's answer, and `agent/grade.py agent-beta19
  --corpora <dir>` prints each question's misses.

## Wrong claims and their causes

350 items fell outside every key. 131 "what calls X?" items were checked by script (`agent/judge.py`), all true. 216 were
judged by three fresh agents, one batch each. Each was given a page that shows the question, the item, the agent's reason
and the corpus text at that place, and never the arm. 3 items from the trial were judged by the developer, who knew the
arm, all true. Every verdict and its evidence is in [`agent-beta19/verdicts.json`](agent-beta19/verdicts.json). There are
51 false items in all, of four kinds:

| Kind | Example |
| --- | --- |
| The thing asked about, listed as its own dependent | `ManifestPayload` and its methods for "what depends on ManifestPayload" (I01); `NewBodyResolver` for "what calls NewBodyResolver" (R01); `ConfigValidator` for "where is it run" (OR05) |
| A document that mentions the subject in passing or governs something general | a milestone checkbox (I02); a general ADR on UI composition (I01); thin adapter files that only point elsewhere (R07) |
| A neighbour with the same or a similar name | semteams' callers of `semstreams`' `NewBaseMessage`, when I05 asks for semengine's (12 at Tier 0, 9 at Tier 1); `validateGitURL` (I03); `ModuleConfigBase.clone` (OR03) |
| The wrong commit | a 2015 commit for "since 2020" (OI01); a refactor for "which commit removed it" (OR02); a later follow-up for "which commit added it" (OR06) |

**One override.** The judge marked the 12 I05 semteams callers true, naming the doubt itself: they call
`semstreams`' function. I05 asks for semengine's, and its key holds no semteams entry, so they are false here. Read the
other way, Tier 0 has 8 false items on the sem\* inventory and Tier 1 has 9, and the sem\* inventory mark is still
not met at either tier.

Several false items are judgement calls that the judges named as such, for example a generic send helper for "what
sends on graph.query.entity" (I04). The marks are strict: one false item fails a set. Five of the six SemSource sets
that met their score fail on wrong claims, so the verdicts matter more than the misses.

## Tokens and cost

| Arm | Sessions | Tokens | Cache written | Cache read | Output | List price | Per session |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Baseline sem\* | 14 | 1.56 M | 346,955 | 1,149,767 | 68,096 | $4.37 | $0.31 |
| Baseline OSH | 7 | 0.22 M | 51,958 | 149,426 | 16,120 | $0.77 | $0.11 |
| SemSource sem\* Tier 0 | 14 | 2.61 M | 540,376 | 2,001,995 | 63,684 | $6.00 | $0.43 |
| SemSource sem\* Tier 1 | 14 | 3.16 M | 616,906 | 2,482,278 | 63,312 | $6.70 | $0.48 |
| SemSource OSH Tier 0 | 7 | 1.34 M | 379,406 | 934,299 | 22,574 | $3.67 | $0.52 |
| SemSource OSH Tier 1 | 7 | 1.20 M | 240,678 | 934,029 | 20,755 | $2.53 | $0.36 |
| **All** | 63 | 10.08 M | 2,176,279 | 7,651,794 | 254,541 | **$24.03** | $0.38 |

790 tokens were uncached input. The trial projected $43 for the pass; most questions cost less than the trial's six.

## What one pass cannot show

- Repeats were kept for the version the owner would call v1, so each score is one answer. A different answer to one
  question flips several of these sets either way; `grade.py` marks which.
- The baseline's commands run in a container without a network, on corpora fetched at the pins only, because
  semsource's later history holds the answer keys. It is not the agent's full environment, which would also have a file
  reader.
- Both arms use the same prompt, schema and model; only the tool line differs ([`agent/prompt.md`](../agent/prompt.md)).

## How it ran

- **Order:** the trial's six sessions, then the baseline sessions in their two containers, then the SemSource sessions
  on four `run-legs.sh` stacks, one at a time, each asked by `agent/leg-hook.sh` once it was ready.
- **Disk:** the first sem\* Tier 1 stack was stopped by `run-legs.sh`'s 11 GiB disk guard while its embedding index was
  40% built, before any session. It was run again once 19 GiB was free; the Tier 1 SemSource container grows to about
  2.5 GB.
- **Runner fault:** the runner refused the trial's first stack, because a Tier 0 stack also reports its embedding as
  ready. It now reads the tier from the stack's config.
- **Corpus path:** a first sem\* Tier 0 stack seeded nothing, because `run-legs.sh` reads that corpus from `rel/`.

None of these cost a session.
