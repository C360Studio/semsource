# #705: Go struct fields as entities, with uses from the type checker

**Verdict:** I03 now finds C1, C2 and C3. With set 2003, SemSource scores **30/52 with 0 wrong assertions**, up from
`main`'s 27/52 (#713, `SUMMARY-713-doc-40.md`). Every other question gets exactly the same score as on `main`.

**Stack:** this branch at 2b8a8e5, built locally and run on the mini as compose project `semrel705`. It used the #712
overlay (`rel-712-compose.yml`) on a fresh `corpus-rel.sh` tree. `phase: ready` came at 160 s and the full gate
(`stack_ready`) at 1,055 s. #713 recorded 157 s and 926 s for `main`'s code on the same corpus and overlay, from a
single run. The stack, its volume, its image and the corpus were removed afterwards.

| Inventory way | Set | Found | Wrong assertions |
| --- | --- | --- | --- |
| `grep` + `gopls` v0.20.0 | 2003 | 43/52 | 0 |
| SemSource MCP, this branch | 2003 | 30/52 | 0 |
| SemSource MCP, `main` (#713) | 2003 | 27/52 | 0 |

Result: [`rel-705-inventory-set2003.json`](rel-705-inventory-set2003.json).

| Question | `main` (#713) | This branch |
| --- | --- | --- |
| I01 | 9/11, missed K2 D6 | 9/11, missed K2 D6 |
| I02 | 8/10, missed D2 D3 | 8/10, missed D2 D3 |
| I03 | 3/10 | 6/10, missed C4 C5 C6 D3 (the `Enforce` readers and the tag text are #706's) |
| I04, I05, I06 | 4/12, 3/3, 0/6 | 4/12, 3/3, 0/6 |

**Without a stack** (`go-uses-trial -entries`, on the semsource pin alone): C2 and C3 each get
`code.relationship.uses` to `SourceRoots`, and the hand resolver gives neither. Run against `main`'s tool on the same
tree, the counts of calls, implements, references and embeds edges are the same, and uses rise from 9,571 to 17,474.

**Skipped and residual risk.** The seed-time comparison is one run against #713's one run, not an A/B on one machine
state. The full gate took 129 s longer, and run-to-run variance is unmeasured. The relationship and dogfood bands
were not run. An earlier attempt stopped at the 10 GiB disk floor. At that point, about 5 minutes in, the semsource
container's writable layer held 2.49 GB.
