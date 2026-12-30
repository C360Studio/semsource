# What the reply bytes are, and the options for gate row 2 (#923)

**No option that keeps every found entry makes SemSource cheaper than `grep` plus `gopls` on the sem\* inventory.** Its
replies cost 2.8 to 2.9 times the baseline's bytes. Removing repeated and unused fields brings that to about 2.0, grouping
rows by file to 1.6, and text instead of JSON to 1.3. Parity needs shorter lists as well, and those lose three
entries at each tier on `main` (61 to 58 at Tier 0, 60 to 57 at Tier 1), below the mark of 60.

**Charging the baseline for files it would read does not settle it either.** Charged to both ways, SemSource still costs
more. An agent that did its own reading on beta.19 also spent less with `grep` and a language server.

**Ruled (owner, 2026-12-30): publish the cost, stop claiming it is lower, and do cut B.** Asked whether to drop the
"cheaper" and "for less context" claims in favour of published cost, correct the sponsor page and file cut B ahead of
#931, the owner answered: "i am okay with option 1 for mvp." ROADMAP.md row 2 and the gate's sentence say so now, and cut B
is #935, not started. The owner also had [an independent consult](https://github.com/C360Studio/semsource/pull/934#issuecomment-8229275834), which
finds that this fixed-query measure compares two lists of places and not what an agent spends.

No reply shape or baseline charge moved. Date: 2026-12-30. Everything here is computed from committed answers by
[`reply-bytes.py`](../reply-bytes.py); no stack ran. All tables, both tiers and OSH: [`tables.md`](reply-bytes-923/tables.md).

## Where the bytes go

sem\* inventory, eight questions, beta.20 at Tier 0. `main` (after #847 and #638) is within 1,000 B of beta.20 in total.

| Question | `doc_context` | `code_impact` | `code_context` | `code_search` | SemSource | Baseline | Ratio |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| I01 | 33,034 | 15,114 | 5,064 | 0 | 53,212 | 33,363 | 1.6 |
| I02 | 15,459 | 5,119 | 2,825 | 0 | 23,403 | 904 | 25.9 |
| I03 | 18,234 | 6,715 | 108 | 0 | 25,057 | 7,131 | 3.5 |
| I04 | 0 | 6,480 | 0 | 5,753 | 12,233 | 10,163 | 1.2 |
| I05 | 0 | 10,150 | 3,313 | 0 | 13,463 | 7,460 | 1.8 |
| I06 | 0 | 3,457 | 2,698 | 7,926 | 14,081 | 4,569 | 3.1 |
| I07 | 16,975 | 10,391 | 6,890 | 6,529 | 40,785 | 8,794 | 4.6 |
| I08 | 19,785 | 6,539 | 2,360 | 4,244 | 32,928 | 2,633 | 12.5 |
| **All** | 103,487 | 63,965 | 23,258 | 24,452 | 215,162 | 75,017 | 2.9 |

Two questions carry the worst ratios because the baseline is tiny there: I02 is 904 B and I08 2,633 B, and each makes one
`doc_context` call of 15,000 to 20,000 B.

### What they are

| Tool | IDs | bodies | notes | names and headings | paths | repository | class | paging | other values | JSON keys and marks | Total |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `doc_context` | 27,837 | 0 | 0 | 39,166 | 9,497 | 7,295 | 0 | 30 | 1,714 | 17,948 | 103,487 |
| `code_impact` | 17,544 | 6,897 | 12,476 | 2,688 | 4,224 | 3,738 | 672 | 212 | 2,747 | 12,767 | 63,965 |
| `code_context` | 1,186 | 6,107 | 0 | 3,770 | 4,655 | 307 | 480 | 45 | 535 | 6,173 | 23,258 |
| `code_search` | 8,520 | 0 | 0 | 1,663 | 2,350 | 2,026 | 3,168 | 30 | 839 | 5,856 | 24,452 |
| **All** | 55,087 | 13,004 | 12,476 | 47,287 | 20,726 | 13,366 | 4,320 | 317 | 5,835 | 42,744 | 215,162 |

- **IDs are the largest part (26%).** An ID spells out the repository and the file, which stand beside it in the same row.
- **Names and headings (22%)** are mostly `doc_context`: each passage repeats its document's title. The part also holds
  `fragment` (9,904 B with its quotes), which is the last heading again in link form.
- **Field names and punctuation (20%)** are the cost of JSON with one object per row.
- **Bodies** are paid twice where a question calls `code_impact` and `code_context` on one symbol.
- **Coverage notes** cost 12,476 B, up to about 1,100 B for one symbol.
- **`class`** is a vocabulary address that SemEngine's contract says the agent ignores. **Paging** is 317 B.

### Per question and tool

| Reply | IDs | bodies | notes | names and headings | paths | repository | class | paging | other values | JSON keys and marks | Total |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| I01 `doc_context` | 9,235 | 0 | 0 | 11,661 | 3,057 | 2,463 | 0 | 10 | 576 | 6,032 | 33,034 |
| I01 `code_impact` | 4,700 | 461 | 3,079 | 563 | 1,262 | 981 | 144 | 43 | 694 | 3,187 | 15,114 |
| I01 `code_context` | 361 | 461 | 0 | 650 | 1,509 | 92 | 144 | 10 | 130 | 1,707 | 5,064 |
| I02 `doc_context` | 4,498 | 0 | 0 | 4,975 | 1,434 | 1,236 | 0 | 5 | 288 | 3,023 | 15,459 |
| I02 `code_impact` | 1,014 | 1,155 | 1,114 | 82 | 205 | 279 | 48 | 16 | 247 | 959 | 5,119 |
| I02 `code_context` | 103 | 1,155 | 0 | 381 | 354 | 31 | 48 | 5 | 51 | 697 | 2,825 |
| I03 `doc_context` | 5,038 | 0 | 0 | 6,769 | 2,017 | 1,203 | 0 | 5 | 281 | 2,921 | 18,234 |
| I03 `code_impact` | 1,345 | 1,577 | 1,565 | 191 | 280 | 279 | 96 | 34 | 204 | 1,144 | 6,715 |
| I03 `code_context` | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 5 | 26 | 77 | 108 |
| I04 `code_impact` | 1,886 | 122 | 1,594 | 303 | 407 | 390 | 96 | 24 | 290 | 1,368 | 6,480 |
| I04 `code_search` | 2,057 | 0 | 0 | 459 | 544 | 462 | 720 | 5 | 198 | 1,308 | 5,753 |
| I05 `code_impact` | 3,372 | 386 | 1,067 | 614 | 780 | 806 | 48 | 19 | 592 | 2,466 | 10,150 |
| I05 `code_context` | 108 | 386 | 0 | 873 | 726 | 31 | 48 | 5 | 81 | 1,055 | 3,313 |
| I06 `code_impact` | 379 | 1,884 | 563 | 32 | 65 | 62 | 48 | 17 | 50 | 357 | 3,457 |
| I06 `code_context` | 132 | 1,884 | 0 | 64 | 175 | 31 | 48 | 5 | 33 | 326 | 2,698 |
| I06 `code_search` | 2,707 | 0 | 0 | 403 | 771 | 681 | 1,056 | 15 | 278 | 2,015 | 7,926 |
| I07 `doc_context` | 4,796 | 0 | 0 | 5,941 | 1,699 | 1,223 | 0 | 5 | 288 | 3,023 | 16,975 |
| I07 `code_impact` | 2,569 | 1,256 | 2,697 | 438 | 599 | 491 | 144 | 41 | 345 | 1,811 | 10,391 |
| I07 `code_context` | 358 | 2,165 | 0 | 1,037 | 1,277 | 92 | 144 | 10 | 158 | 1,649 | 6,890 |
| I07 `code_search` | 2,338 | 0 | 0 | 540 | 601 | 523 | 816 | 5 | 232 | 1,474 | 6,529 |
| I08 `doc_context` | 4,270 | 0 | 0 | 9,820 | 1,290 | 1,170 | 0 | 5 | 281 | 2,949 | 19,785 |
| I08 `code_impact` | 2,279 | 56 | 797 | 465 | 626 | 450 | 48 | 18 | 325 | 1,475 | 6,539 |
| I08 `code_context` | 124 | 56 | 0 | 765 | 614 | 30 | 48 | 5 | 56 | 662 | 2,360 |
| I08 `code_search` | 1,418 | 0 | 0 | 261 | 434 | 360 | 576 | 5 | 131 | 1,059 | 4,244 |

## Totals on `main`

`main`'s product code is that of the #638 legs, which hold #847 too.

| Set | Baseline | Tier 0, beta.20 → `main` | Tier 1, beta.20 → `main` | Ratio on `main` |
| --- | ---: | ---: | ---: | --- |
| sem\* inventory | 75,017 | 215,162 → 214,164 | 207,339 → 206,889 | 2.85 and 2.76 |
| OSH inventory | 6,033 | 27,683 → 27,287 | 34,811 → 34,848 | 4.52 and 5.78 |
| OSH relationship | 20,134 | 158,096 → 158,192 | 161,295 → 161,518 | 7.86 and 8.02 |

## Options

### 1. Cut the replies

Bytes and ratio are for `main`. "Saved" is Tier 0 / Tier 1. Savings overlap, so single rows do not add up to the combined ones.

**What was graded.** Entries lost and wrong claims come from the unchanged grader, run after fields and rows are left out but
before IDs are shortened and before rows are grouped or written as text. They assume that those last steps keep the same
evidence, and keep each list of dependents joined to its symbol. So C to F were not graded in their final form, and the
grader cannot read those layouts today. No option adds a wrong claim on that basis. For B, the reviewer of PR #934
[graded the replies with their short IDs](https://github.com/C360Studio/semsource/pull/934#issuecomment-8230029541) on all
12 inputs: every score was unchanged, with zero wrong assertions.

| Option | Saved | Ratio | Entries lost, Tier 0 | Entries lost, Tier 1 |
| --- | ---: | ---: | --- | --- |
| 1 leave out `class` | 5,310 / 5,310 | 2.78 / 2.69 | none | none |
| 2 say each coverage note once per reply | 1,806 / 1,806 | 2.83 / 2.73 | none | none |
| 2b one-sentence note | 11,664 / 11,664 | 2.70 / 2.60 | none | none |
| 3 `code_impact` leaves out the symbol's body | 7,037 / 7,037 | 2.76 / 2.66 | none | none |
| 4 `doc_context` leaves out `fragment` | 12,749 / 11,506 | 2.68 / 2.60 | none | none |
| 5 short IDs | 38,339 / 36,655 | 2.34 / 2.27 | none | none |
| 5b no ID on a `code_impact` dependent | 15,480 / 15,480 | 2.65 / 2.55 | none | none |
| 6 group rows by repository and file | 28,985 / 30,264 | 2.47 / 2.35 | none | none |
| 7 `doc_context` returns 20, not 40 | 49,858 / 43,896 | 2.19 / 2.17 | I01 D2, I01 D3, I08 D1 | I01 D6, I03 D4, I07 D1 |
| 7b `doc_context` returns 10 | 76,153 / 68,851 | 1.84 / 1.84 | I01 D2, I01 D3, I03 D3, I08 D1 | I01 D6, I03 D4, I07 D1 |
| 8 `code_impact` pages of 10, not 25 | 8,550 / 8,550 | 2.74 / 2.64 | none | none |
| 9 `code_impact` counts tests, does not list them | 17,528 / 17,528 | 2.62 / 2.52 | none | none |
| **A = 1 + 2 + 3 + 4** | 26,902 / 25,659 | 2.50 / 2.42 | none | none |
| **B = A + 5** | 65,241 / 62,314 | 1.99 / 1.93 | none | none |
| **C = B + 6** | 94,226 / 92,578 | 1.60 / 1.52 | none | none |
| **D = C as text lines, not JSON** | 116,092 / 113,453 | 1.31 / 1.25 | none | none |
| **E = C + 7** | 115,033 / 109,023 | 1.32 / 1.30 | I01 D2, I01 D3, I08 D1 | I01 D6, I03 D4, I07 D1 |
| **F = D + 7 + 8 + 9** | 139,355 / 133,199 | 1.00 / 0.98 | I01 D2, I01 D3, I08 D1 | I01 D6, I03 D4, I07 D1 |

What each costs beside bytes:

- **1, 2, 4** take away nothing an agent uses. **3** means a second call when the body is wanted; on OSH's relationship
  set it alone saves 50,574 of about 158,000 B, because Java class bodies are long.
- **2b** drops the detail on which uses are missing. `complete: false` stays, but the reason goes.
- **5** needs the server to take the short form back (repository, path and passage number), which it does not today. **5b**
  loses the exact address of a caller whose name is not unique.
- **6** changes the layout, so `inventory-grade.jq` would have to read it. That is a grader change, reserved to the owner.
- **D** also ends JSON for any program that reads these replies.
- **E and F** score 58 at Tier 0 and 57 at Tier 1, under the mark of 60. Rows 7 and 7b model a smaller `limit` by keeping
  the first rows of the saved reply; the calls here ask for 40, and the tool's own default is already 20.

On OSH, B gives 3.1 and 3.9 times on the inventory and 4.6 and 4.7 on the relationship set, with no entry lost. C gives
2.8 and 3.3, and 3.9 and 4.1.

### 2. Charge the baseline for files it would read

| Charge | Baseline | SemSource | Ratio |
| --- | ---: | ---: | ---: |
| replies only, as measured | 75,017 | 214,164 | 2.85 |
| both ways + whole files holding the entries it found (51 and 51 files) | 831,174 | 965,423 | 1.16 |
| baseline only + whole files holding the entries it found | 831,174 | 214,164 | 0.26 |
| both ways + every file its replies name (167 and 237 files) | 2,777,067 | 4,775,048 | 1.72 |
| baseline only + every file its replies name | 2,777,067 | 214,164 | 0.08 |

This is `main` at Tier 0; Tier 1 is within the same range. No found entry changes. Row 2 passes only when the baseline
alone is charged. That is hard to defend: `doc_context` and the dependents of `code_impact` return places, not text, so
SemSource's caller would open them too.

**There is a measurement of what an agent really reads:** #818, one pass on beta.19, where the agent wrote its own queries
and every tool answer was charged. On the sem\* inventory the baseline read 620,411 B and SemSource 839,615 B at Tier 0 and
965,446 B at Tier 1. The same cuts applied to those saved replies, ungraded, since the agent might have asked differently:

| | As measured | A | B | C | D |
| --- | ---: | ---: | ---: | ---: | ---: |
| Tier 0, times the baseline | 1.35 | 1.26 | 1.15 | 1.05 | 0.96 |
| Tier 1, times the baseline | 1.56 | 1.43 | 1.30 | 1.19 | 1.08 |

Only D, at Tier 0, would have come in under what that agent read with `grep`. The rest of the gap there is bodies, which
these cuts mostly leave alone.

### 3. Restate row 2

Publish the cost and stop claiming it is lower. The gate's sentence ("for less context than it would spend with `grep` and
a language server") would change with the row. Saves 0 B and loses nothing; the ratio stays 2.85 and 2.76.

## Recommendation, as put to the owner

**Do B, then restate row 2; do not charge the baseline.**

- **B** saves 65,241 B at Tier 0 and 62,314 B at Tier 1 (ratios 1.99 and 1.93), loses no entry and needs no grader change. It
  is worth having for its own sake: it removes what is said twice.
- **Restate**, because no measurement here shows SemSource cheaper, and B does not change that. Suggested row: "**Cost
  published.** Context bytes against `grep` plus `gopls` are published at both tiers, and no reply repeats what it has
  already said." The gate's sentence would lose its "for less context" clause.
- **C** is the next step if about 2.0 is still too much: 1.6 and 1.5, at the price of a grader change.

B is a change to the MCP contract, so it needs its own OpenSpec proposal (#935). The clause "no reply repeats what it has
already said" was left out of the row: it becomes true only when B ships.

## Not covered

- **B to F are models.** The bytes come from rewriting saved replies, not from a server that returns them, so a live run
  has to confirm the figure and the score.
- **Follow-up calls.** An agent that needs a body `code_impact` no longer sends pays for one more call. Not modelled.
- **One run per leg,** and the agent pass is on beta.19 with one session per question.
- **The tool list** (11,206 B on `main`, a fixed cost per session) is in no figure here. Accepting short IDs may add to it.
- **The relationship band** has no baseline, so it has no ratio.

## Reproduce

```bash
cd scripts/scorecard
./reply-bytes.py --sizes results/reply-bytes-923/file-sizes.json results/issue638-rel-t0-inventory.json
./reply-bytes.py --agent results/agent-beta19
```

[`file-sizes.json`](reply-bytes-923/file-sizes.json) holds the sizes of the files either way names, read from GitHub's tree at
the corpus pins.
