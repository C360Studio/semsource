# #713: the inventory's doc steps ask for 40 headings (#709 design § D6 A)

**Verdict:** 40 headings reaches I01 D2 and D3, but not I01 D6, I02 D2 or I02 D3. Set 2003 scores 27/52 against set
2002's 25/52 on the same stack, with 0 wrong assertions in both. No `doc_context` limit reaches D6. It is not among the
40 candidates the lens seeds, so it needs a second question (design § D6 C) or a wider seed window.

**Stack:** this branch at 5839294 (code identical to `main` 7cb341d), built locally and run on the mini as compose
project `semrel713`, with the #712 overlay (`rel-712-compose.yml`). The corpus is a fresh `corpus-rel.sh` tree.
`phase: ready` came at 157 s and the full gate (`stack_ready`) at 926 s. Both sets were measured at the gate, one
after the other, on the same stack. The stack, its volume and its image were removed afterwards.

| Inventory way | Set | Found | Wrong assertions | Bytes | Calls |
|---|---|---|---|---|---|
| `grep` + `gopls` v0.20.0 | 2003 | 43/52 | 0 | 63,590 | 19 |
| SemSource MCP | 2003 | 27/52 | 0 | 96,700 | 15 |
| `grep` + `gopls` v0.20.0 | 2002 | 43/52 | 0 | 63,590 | 19 |
| SemSource MCP | 2002 | 25/52 | 0 | 73,627 | 15 |

Results: [`rel-713-inventory-set2003.json`](rel-713-inventory-set2003.json) and
[`rel-713-inventory-set2002.json`](rel-713-inventory-set2002.json). Set 2002 is `main`'s `inventory-rel.json`. It
reproduces #712's 25/52 (`rel-712-inventory-set2002.json`).

| Question | SemSource, set 2002 | SemSource, set 2003 | Doc step bytes (`.bytes`), 2002 → 2003 |
|---|---|---|---|
| I01 | 7/11, missed K2 D2 D3 D6 | 9/11, missed K2 D6 | 8,272 → 15,489 |
| I02 | 8/10, missed D2 D3 | 8/10, missed D2 D3 | 7,632 → 14,999 |
| I03 | 3/10 | 3/10 (D3 still missed) | 9,556 → 18,045 |
| I04, I05, I06 | 4/12, 3/3, 0/6 | unchanged | no doc step |

## Why the misses stay missed

A probe on the same stack asked `doc_context` I01's and I02's exact doc questions with `limit: 50`, the tool's
maximum. Both replies held **40 nodes**: the lens seeds 40 candidates (`resolveLimit`, recorded by #672), so a limit
above 40 adds nothing.

- **I01 D6** (ADR-0003 § "What is out of scope for v1") is not among the 40. ADR-0003 does appear at ranks 4
  (References), 10 (Context § Constraints) and 30 (Decision § Implementation outline). This is consistent with #672's
  offline rank of 48 after #640. No reasonable limit reaches it. A second question naming its own fact does (rank 6
  in #672's probe), which is D6 C. The other option is a wider seed window, which is SemEngine's to change. D2 was found
  at rank 28 and D3 at rank 32.
- **I02 D2 and D3** (spec v3 § 5.2 and § M1) are not a cutoff problem. The parent passages "§ 10. Milestones" (rank 1)
  and "§ 5. Source Handlers" (rank 5) are returned, but the subsections are merged into them, so no passage carries
  their headings. That is #707's row of the design's gap table (merged doc headings).

## Regression check

- **Inventory steps:** no other step or question changed. The `grep` + `gopls` way is identical on both sets.
- **Relationship band:** `run.sh` with `questions-rel.json` on the same stack scored **4/7**, the same as the #667
  baseline (R03, R05, R06 missed): [`rel-713-band.json`](rel-713-band.json).
- **Dogfood band:** not run. The change edits only `inventory-rel.json`, which the dogfood questions never read.

**Skipped and residual risk.** The D6 rank is "not in the top 40" from one live probe. Its exact live rank was not
measured, because the tool cannot return more than 40. The doc step's bytes roughly double (I01–I03 together: +23 KB).
