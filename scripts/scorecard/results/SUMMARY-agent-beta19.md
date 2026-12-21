# #818: the v1 marks, asked by an agent that writes its own queries (beta.19)

**Verdict:** an agent with only the question text and SemSource's seven read tools meets the v1 score marks at Tier 0 on
all four sets, but it meets the "zero wrong claims" half on only one: OSH inventory at Tier 0. Tier 1 misses both OSH
score marks. The same agent given `grep`, `git` and a language server instead scores at or above SemSource on every set,
lists fewer false items, and reads less. Counting each session once, the baseline read 809,764 bytes in 118 calls, against
1,849,245 in 276 at Tier 0 and 1,786,124 in 217 at Tier 1.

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
| sem\* inventory (60/74) | 70, 12 false items | 67, 19 false items | 65, 16 false items |
| sem\* relationship (5/7) | 6, 9 false items, 1 list wrongly complete | 6, 9 false items, 1 list wrongly complete | 6, 6 false items, 1 list wrongly complete |
| OSH inventory (11/13) | 12, 1 list wrongly complete | **11, none wrong: met** | 10, 1 false item |
| OSH relationship (5/6) | 6, none wrong | 5, 1 false item | 4, 5 false items |

On score alone, Tier 0 meets all four marks and Tier 1 meets the two sem\* ones. The baseline arm is not held to the
marks; it shows what an agent finds without SemSource. R03 is graded from I01's session, as planned, so I01's false
items count in both sets, and so do its bytes and calls in the table below. The totals above count each session once
(`agent/grade.py` prints them).

| Set | Baseline bytes / calls | Tier 0 bytes / calls | Tier 1 bytes / calls |
| --- | --- | --- | --- |
| sem\* inventory | 620,411 / 67 | 839,615 / 122 | 965,446 / 111 |
| sem\* relationship (with I01) | 419,234 / 38 | 398,326 / 54 | 502,326 / 56 |
| OSH inventory | 22,734 / 7 | 229,254 / 42 | 97,460 / 12 |
| OSH relationship | 68,564 / 23 | 526,513 / 72 | 410,760 / 52 |

Bytes are what the tools returned to the agent. The baseline's shell cuts output at 30,000 characters, as Claude Code's
own does; no SemSource answer was cut.

## Misses and their causes

Each missed key entry, with what the session's record shows. It does not say why the agent answered as it did.

| What the record shows | Baseline | Tier 0 | Tier 1 |
| --- | --- | --- | --- |
| The answer names the entry's place, but by a section or name the matcher does not count | I08 D1, R04 D2 | I02 D3 | I02 D3, I03 D4 |
| The answer names other symbols in the entry's file, not the entry | I04 E11, OI01 R3 | OI01 R3 | I04 E8, I04 E11, OI01 R3, OI01 R5 |
| The entry's file and name appear in tool results; the answer has nothing in that file | I04 E4 | I01 D4, I03 D4, I04 E4, OI01 R4 | I01 D4, I04 E6 |
| Only the entry's file appears in tool results | I01 D4 | OR04 B1 | I04 E5, OR04 B1 |
| Neither appears in tool results | | I01 D2, I04 E5, I04 E6, R04 D1 | I01 D2, I07 T6, OI01 R4, OR03 U4, R04 D1 |
| **Missed** | **6** | **11** | **15** |

- **Named by a different heading or name.** Both I02 answers describe M1 under the broader "10. Milestones". Tier 1's I03
  names README "Config File", whose "Git submodules" subsection holds the entry. The baseline's I08 names ADR-029's
  addendum at line 158; D1 is its subsection at line 165. The baseline's R04 names the subject `graph.ingest.add.{namespace}`
  rather than the "Wire shape" heading. These are found places that the grading does not credit; the scores are left as
  graded.
- **OR04 B1** needs the version 8.11.2. Neither SemSource transcript contains it; the baseline's does.
- **Neither appears** happens only with SemSource.

## Wrong claims and their causes

350 items fell outside every key. 131 "what calls X?" items were checked by script (`agent/judge.py`), all true. 216 were
judged by three fresh agents, one batch each, and two of their verdicts were corrected on review (below). Each was given a page that shows the question, the item, the agent's reason
and the corpus text at that place, and never the arm. 3 items from the trial were judged by the developer, who knew the
arm, all true. Every verdict and its evidence is in [`agent-beta19/verdicts.json`](agent-beta19/verdicts.json). There are
49 false items in all, of four kinds:

| Kind | Example |
| --- | --- |
| The thing asked about, listed as its own dependent | `ManifestPayload` and its methods for "what depends on ManifestPayload" (I01); `NewBodyResolver` for "what calls NewBodyResolver" (R01); `ConfigValidator` for "where is it run" (OR05) |
| A document that mentions the subject in passing or governs something general | a general ADR on UI composition (I01); thin adapter files that only point elsewhere (R07) |
| A neighbour with the same or a similar name | semteams' callers of `semstreams`' `NewBaseMessage`, when I05 asks for semengine's (12 at Tier 0, 9 at Tier 1); `validateGitURL` (I03); `ModuleConfigBase.clone` (OR03) |
| The wrong commit | a 2015 commit for "since 2020" (OI01); a refactor for "which commit removed it" (OR02); a later follow-up for "which commit added it" (OR06) |

**One override.** The judge marked the 12 I05 semteams callers true, naming the doubt itself: they call
`semstreams`' function. I05 asks for semengine's, and its key holds no semteams entry, so they are false here. Read the
other way, Tier 0 has 7 false items on the sem\* inventory and Tier 1 has 7, and the sem\* inventory mark is still
not met at either tier.

**Two corrections on review.** The judges had marked two items false that the evidence at the pins makes true. I02's
"10. Milestones" holds the M1 checkbox that is key entry D3 itself. Tier 1's I04 `request` performs the
`RequestClassified` send for `Client.Entity` on `graph.query.entity`. Both now read true in `verdicts.json`, with that
evidence.

Several false items are judgement calls that the judges named as such. The marks are strict: one false item fails a set. Five of the six SemSource sets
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

- **Repeats.** The owner kept repeats for the version they would call v1, so each score is one answer.
- **Score alone.** Leaving wrong claims aside, one question's answer could move these sets across their marks: every inventory set,
  since a question holds up to 13 entries, and OSH relationship at both tiers, which sits at or one below its mark. Only the two sem\* relationship sets, at 6 against 5, cannot move on one answer.
  `agent/grade.py` prints this for each set as "score alone".
- **The repeat rule is separate.** `grade.py` also prints what the proposal's repeat rule would have done. That rule stops
  as soon as a set has a wrong claim, so it would have repeated only OSH inventory at Tier 0. It was not applied.
- **Environment.** The baseline's commands run in a container without a network, on corpora fetched at the pins only,
  because semsource's later history holds the answer keys. It is not the agent's full environment, which would also have
  a file reader.
- **Same prompt.** Both arms use the same prompt, schema and model; only the tool line differs
  ([`agent/prompt.md`](../agent/prompt.md)).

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

**Runner limits, disclosed on review:**
- **Cap and stop.** The cap and the stop live in one runner process. They do not survive an interruption, a restart while
  sessions are still running, or two runs sharing one ledger; a session's cost is written only when it ends. This pass ran
  without interruption, one arm at a time, and all 63 sessions answered, so the ledger's $24.03 is complete. The runner
  must keep reservations and serialize ledger owners before any further agent measurement
  ([#827](https://github.com/C360Studio/semsource/issues/827)).
- **Fixed after the pass, with no record changed:**
  - A run now counts as finished only with a valid setup event.
  - A failure without an error status, such as a connection error, is left unfinished and asked again.
  - Grading and judging read only files that resolve inside the pinned repository, and pass git only a resolved
    commit ID.

  Regrading the 63 records under the new code gives the same scores and the same `outside.json`.
