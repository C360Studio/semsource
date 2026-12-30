# #936: questions with no name to search for

**Verdict: stop.** On 12 questions that name a behaviour and no identifier, SemSource found as much as an agent with a shell,
but cost 1.76 times as much and returned 2.14 times the bytes. Two of the three stop marks are met: price, and false items.
The price mark is met in every pass and does not depend on any judgement.

72 of 72 sessions finished, three passes of each arm, on 2026-12-30. $49.19 at list price, of $90 allowed: $48.63 measured and
$0.56 for two trials. The rules were fixed before any session: [`PLAN.md`](noname-936/PLAN.md).

## Every mark

A is SemSource's seven read tools at Tier 0. B is a shell with `rg`, `git` and `gopls`. Each number is the median of three
passes per question, summed over the 12 questions.

| Measure | A | B | A against B | Pass mark | Stop mark |
| --- | ---: | ---: | ---: | --- | --- |
| Key entries found, of 101 | 95 | 94 | 101% | at least 95%: **met** | under 90%: not met |
| False items | 6 | 3 | 2.0 times | no more than B: **missed** | over 1.5 times: **met** |
| Tool-result bytes | 1,942,029 | 908,623 | 2.14 times | at most 0.7: **missed** | none |
| List price | $10.15 | $5.78 | 1.76 times | at most 0.7: **missed** | at least B's: **met** |

## Spread between passes

Each pass's own total over the 12 questions. These do not decide the verdict.

| Pass | Found A / B | False A / B | Bytes A / B | Price A / B |
| --- | --- | --- | --- | --- |
| 1 | 95 / 96 | 5 / 3 | 2,023,485 / 837,190 (2.42) | $10.77 / $5.40 (1.99) |
| 2 | 93 / 93 | 7 / 2 | 1,797,625 / 859,981 (2.09) | $9.42 / $5.58 (1.69) |
| 3 | 95 / 93 | 3 / 6 | 2,049,680 / 1,052,332 (1.95) | $10.76 / $6.70 (1.60) |

- **Price and bytes** point the same way in every pass, by a wide margin.
- **False items do not.** B had more of them in pass 3. The counts are small, and half of A's 6 come from one question, N02.
- **Found** differs by at most two entries in any pass, so neither arm finds more.

## Per question

Medians of three passes.

| Question | Key entries | Found A / B | False A / B | Kilobytes A / B | Price A / B |
| --- | ---: | --- | --- | --- | --- |
| N01 abandoned test brokers | 8 | 8 / 8 | 0 / 0 | 117 / 52 | $0.63 / $0.35 |
| N02 restart over a large graph | 8 | 6 / 6 | 3 / 0 | 147 / 44 | $0.77 / $0.29 |
| N03 a component never compiled in | 8 | 7 / 8 | 0 / 0 | 232 / 53 | $1.21 / $0.38 |
| N04 an ignored settings edit | 9 | 9 / 8 | 0 / 0 | 127 / 74 | $0.59 / $0.42 |
| N05 a repository added by an agent | 10 | 7 / 8 | 0 / 1 | 204 / 61 | $1.08 / $0.39 |
| N06 search switched off for good | 8 | 8 / 8 | 1 / 0 | 244 / 83 | $1.40 / $0.54 |
| N07 a lost body store | 11 | 11 / 11 | 1 / 0 | 225 / 119 | $1.14 / $0.84 |
| N08 a call that was removed | 8 | 8 / 8 | 0 / 0 | 158 / 130 | $0.82 / $0.82 |
| N09 the live feed and the token | 7 | 7 / 7 | 0 / 0 | 102 / 42 | $0.52 / $0.29 |
| N10 ranking by class | 8 | 8 / 7 | 1 / 1 | 115 / 49 | $0.62 / $0.32 |
| N11 identity of copied installs | 8 | 8 / 8 | 0 / 1 | 176 / 114 | $0.93 / $0.68 |
| N12 the firing cap | 8 | 8 / 7 | 0 / 0 | 93 / 87 | $0.45 / $0.46 |

SemSource returned fewer bytes on none of the 12. Its price was about the same on two, N08 and N12.

## What drove the difference

- **The missing name did not stop the shell.** The questions hold no string that leads to the key, yet B found 94 of 101. It
  guessed words, searched and read: of its 543 commands, 456 used `rg` or `grep`, 529 used
  `sed`, `cat`, `head` or `awk`, mostly to print parts of files, and 101 read `git` history.
- **B never called `gopls`**, in any of its 36 sessions. This result is SemSource against text search, not a language server.
- **SemSource needs more, larger replies.** A made 831 calls to B's 543. Passages (`doc_context`) were 39% of its bytes,
  `graph_search` 22%, `code_context` 19%, `code_search` 18%. The median reply was 5.8 KB against B's 4.2 KB. Every later turn
  carries the earlier replies again, so A read 20.2 M cached tokens to B's 11.8 M. Both wrote the same output, 253,000 tokens.
- **What each found.** Over all passes A earned 114 of 120 document entries to B's 104. B earned all 24 commit entries to A's
  17. Code was level, at 149 and 151 of 156.
- **Two commits SemSource never gave.** On N03 the commit never appeared in its replies. On N05 the right one did appear, and
  the agent named a later refactor instead. On N05 it also never listed the amended decision record.
- **Calling a list complete when it is not:** B did this 9 times in 36 sessions, A once. This is outside the marks,
  and it is the one clear point for SemSource.
- **A's false items** are mostly neighbours of the right place: test-broker plumbing beside the setting (N02), and an error
  mapper on a gateway that the refusal never passes through (N06).

## How the false items were judged

408 items stood outside the key. Two agents read each one without knowing its arm or that there were arms. They agreed on 405,
and a third settled the other three. 20 are false. The [verdicts](noname-936/runs/verdicts.json) were committed before any score
by arm was computed, and none was changed. [`judges.json`](noname-936/judges.json) holds every reading and
[`judge-brief.md`](noname-936/judge-brief.md) what they were told.

Accurate but unrequired evidence, tests included, counts as true. That made the judges lenient: a stricter reading would call more
items false in both arms. The judging took 13 agents and about 2.0 million tokens in the developer's session. It is not part of
the $49.19, as the coordinator ruled.

## What this does not cover

- **Agents without a checkout.** Both arms' facts came from repositories that B could read directly.
- **Tier 1**, where meaning-based search runs. Questions with no name to search for are where it might help most.
- **Other corpora.** These are three mostly Go repositories with unusually thorough documents. Java and OSH were not asked.
- **Other models, efforts and prompts.** Both arms ran `claude-opus-5-5` at medium with one prompt.
- **Time.** Sessions took about as long in both arms, 45 minutes for A and 48 for B in all, but time was not a mark.
- **Questions people really asked.** An agent wrote these from the files, and another model checked the key.

The key can still miss an entry, and masking tool names does not hide every trace of the arm. Neither affects price or bytes.

## How it ran

- **Image:** built from `main` at `4c366d42`; [`compose.yml`](noname-936/compose.yml). One Tier 0 stack, 50,849 entities.
- **Sessions:** Claude Code 2.1.358 throughout. All 72 answered on the first attempt. None was void, cut short by its budget or
  asked again, no usage limit or overage was met, and nothing was interrupted.
- **Order:** as planned, with the stack and B's container both up from the first session to the last.
- **Disk:** the first seed was stopped by the 11 GiB guard before any session. The stack was removed and seeded again from
  empty. Once its Go type check had finished, the 2.3 GB of Go downloads and build cache inside the SemSource container were
  deleted. Only ingest reads them, and the stored graph was not touched. Free disk then stayed above 12 GiB.
- **Transcripts:** committed whole but for two things taken out: the plan's usage events and the login's expiry time.
- **To grade again:** `python3 agent/noname.py verdict results/noname-936/runs --corpora <dir>`, where `<dir>` holds `sem/` as
  `agent/corpus.sh sem` builds it.

What follows from a stop is the owner's decision. It closes and freezes nothing by itself.
