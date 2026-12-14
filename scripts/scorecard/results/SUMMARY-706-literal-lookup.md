# #706: Go string literals and struct tag keys searchable

**Verdict (tasks 3.1, 3.2):** with inventory set 2004, SemSource finds **39/52 with 0 wrong assertions**, up from
#705's 30/52 on set 2003. No entry #705 found is lost. The relationship band holds at 4/7, with the same verdict on
every question as #713. Every `code_search` answered (no timeouts) and added 0.42-0.52 s, or about 0.9 s for the
common value `acme`.

| Inventory way | Set | Found | Wrong assertions |
| --- | --- | --- | --- |
| `grep` + `gopls` v0.20.0 | 2004 | 43/52 | 0 |
| SemSource MCP, this branch | 2004 | 39/52 | 0 |
| SemSource MCP, #705 (`SUMMARY-705-field-entities.md`) | 2003 | 30/52 | 0 |

Results: [`rel-706-inventory-set2004.json`](rel-706-inventory-set2004.json), [`rel-706-band.json`](rel-706-band.json).

| Question | #705 (set 2003) | This branch (set 2004) |
| --- | --- | --- |
| I01 | 9/11 | 9/11, missed K2 D6 |
| I02 | 8/10 | 9/10, missed D2 (gained D3) |
| I03 | 6/10 | 10/10 (gained C4 C5 C6 through `code_impact Enforce`, and D3) |
| I04 | 4/12 | 5/12, missed E2-E6 E9 E12 (gained E1, `QueryVerbs`) |
| I05 | 3/3 | 3/3 |
| I06 | 0/6 | 3/6, missed U1 U3 U4 (gained U2 U5 U6) |

The #709 ladder also expected I04's E12. That entry is `ReadPauseData`, which sends on the field `r.subject`; only
the constant `DefaultGraphQueryEntitySubject` holds the string, and search does find the constant. Reaching E12 needs
the constant's flow into the field, not a literal.

**Stack:** this branch merged with `main` after #722 (1e3d905), built locally and run on the mini (EvilLabMini) as
compose project `semrel706` with [`rel-706-compose.yml`](rel-706-compose.yml) and `rel-v1/rel.json` on a fresh
`corpus-rel.sh` tree. `phase: ready` came at 155 s (#705: 160 s) and the full gate (`stack_ready`, doc links
reconciled) at 1,034 s (#705: 1,055 s). Single runs each, so variance is unmeasured. `KV_ENTITY_STATES` held
431,515,274 bytes in 50,713 messages. No set 2003 stack recorded its byte count, so there is no size baseline. The
stack, volume, image and corpus were removed afterwards.

`code_search` on this stack (`POST /code-context/search`, five runs each, seconds; all 200):

| Query | Times |
| --- | --- |
| `graph.query.entity` | 0.645 0.473 0.463 0.462 0.463 |
| `source_inventory` | 0.463 0.422 0.421 0.421 0.420 |
| `json:"namespace"` | 0.503 0.522 0.497 0.493 0.491 |
| `json:"index_interval"` | 0.477 0.521 0.470 0.473 0.475 |
| `acme` | 0.912 0.915 0.942 1.064 0.897 |
| `NoSuchSymbolXyz706` | 0.494 0.513 0.482 0.486 0.486 |
| `Enforce` | 0.446 0.449 0.442 0.436 0.445 |
| a 201-byte query (no lookup) | 0.006 0.006 0.006 |

**Skipped and residual risk.** Seed and gate times are single runs. The ENTITY_STATES growth from literal triples is
not measured against a baseline. Concurrent searches were not timed: each one holds a graph-index query for its serial
read. The dogfood band was not run.

# Task 3.0: literal lookup timing (one predicate, then hash partitions)

**Outcome:** 256 hash partitions (`code.literal.p000`-`p255`, FNV-1a of the value) ship. That is the fewest layout
whose busiest lookup (1,145 holders: `acme` and a name miss hashed into the same partition) takes 0.92 s, well inside
graph-index's 5 s budget. No lookup or search timed out. The single predicate, run first, timed out on every lookup
(part 1). Part 2 below has the timings.

## Part 2: hash partitions on a finished index

**Stack:** a scratch build (local commit 155c161, never pushed) of this branch at 96c5820 that wrote every literal
under three layouts side by side, `code.literal.s64pN`, `s256pN` and `s1024pN`, with search routed through the
256 layout. It ran on the mini (EvilLabMini) as compose project `semrel706` with the same compose file. To finish an
index inside the disk headroom, the corpus was the Go code only (`ast` sources, `language: go`) of semsource and
semengine at the rel pins, without semteams, git history or docs. Literals exist only for Go, and these two trees are
the design's scratch count. Phase ready came at 108 s (26,727 entities), and the index and embeddings were ready at
460 s. Free disk went from 16 to 13 GiB. The stack, volume, image and corpus were removed afterwards (15 GiB free).

Lookups are `graph.query.predicate` with `value` on the value's partition; times are min / median / max ms over five
runs. "Holders" is that partition's holder count. The name miss is a fresh string hashed into the busiest partition
of each layout.

| Query | 64: holders, lookup | 256: holders, lookup | 1024: holders, lookup |
|---|---|---|---|
| `graph.query.entity` (12 matches) | 1,412: 1,104 / 1,130 / 1,383 | 396: 454 / 468 / 509 | 134: 252 / 254 / 312 |
| `source_inventory` (4) | 1,275: 1,012 / 1,021 / 1,049 | 308: 385 / 390 / 433 | 76: 215 / 215 / 228 |
| `json:"namespace"` (14) | 1,424: 1,104 / 1,129 / 1,263 | 438: 457 / 475 / 480 | 144: 260 / 262 / 271 |
| `json:"index_interval"` (3) | 1,557: 1,170 / 1,189 / 1,207 | 424: 450 / 469 / 656 | 81: 221 / 222 / 225 |
| `acme` (794) | 2,029: 1,473 / 1,493 / 2,012 | 1,145: 892 / 919 / 941 | 850: 690 / 693 / 722 |
| name miss, busiest partition | 2,330: 1,923 / 2,205 / 2,335 | 1,145: 896 / 912 / 914 | 850: 688 / 696 / 707 |

The 256-layout searches went through `POST /code-context/search`, five runs each, min / median / max ms. A query
over 200 bytes skips the lookup and took 6 ms; that is the baseline.

| Query | Search |
|---|---|
| `graph.query.entity` | 463 / 470 / 499 |
| `source_inventory` | 383 / 385 / 389 |
| `json:"namespace"` | 468 / 471 / 475 |
| `json:"index_interval"` | 459 / 478 / 479 (top node `SourceEntry`, which holds the tag) |
| `acme` | 938 / 952 / 1,076 |
| `NoSuchSymbolXyz706` | 457 / 460 / 467 |
| `NewController handler` | 51-60: 20 name hits fill the limit, so no lookup runs |

**Reading.** Each lookup costs about 170-200 ms plus about 0.63 ms per holder read, in every layout. So a search
whose name hits do not fill its limit gains about 0.4-0.5 s in the 256 layout, and up to about 0.95 s in the busiest
partition. The 64 layout's busiest partition reached 2.3 s. Adding semteams would grow it further, so it is not well
inside the budget. 1024 would save about 0.2 s typical and 0.2 s worst for four times the predicates; the design asks
for the fewest that fit.

**Skipped and residual risk.** semteams, git history and docs were not in this corpus. On the full rel store the
partitions hold more holders (about +30% if semteams' Go is similar), so the worst 256 lookup would be about 1.2 s.
Concurrent searches were not timed, and each holds a graph-index query for the whole serial read. Tasks 3.1 and 3.2
still measure the shipped build on the full rel corpus.

## Part 1: one predicate (stopped at the disk floor)

**Verdict:** the single-predicate layout (design § D1) misses graph-index's fixed 5 s query budget. Every value lookup
timed out at 5.0 s, so every `code_search` failed with 503. That includes the ordinary name miss, because a failed
lookup fails the search (D5). The run stopped at the 10 GiB disk floor, with graph-index part-way through its build.
Partitions remain unmeasured.

**Stack:** this branch at 4e9edfc, built locally (708 MB image) and run on the mini (EvilLabMini) as compose project
`semrel706`, using [`rel-706-compose.yml`](rel-706-compose.yml) with `rel-v1/rel.json` on a fresh `corpus-rel.sh`
tree (semsource `6698e9a071a9`, semengine `08a477cdd891`, semteams `508a215872c5`). `phase: ready` came at 162 s
and embeddings were ready by about 700 s. graph-index had not finished (`index.ready: false`) when free disk reached
10 GiB at 715 s. At that point it had indexed revision 20,454 of 48,185; it had been at 20,432 about 5 minutes earlier.
`KV_ENTITY_STATES` held 389,516,119 bytes in 45,790 messages. The stack, its volume, the image and the corpus were
removed afterwards.

## Timings (graph.query.predicate with value, then POST /code-context/search; five runs each, ms)

Early probe at about 180 s, index at revision ~8,000. The literal predicate's holder list returned 799 entities in
50 ms:

| Query | Matches | Lookup min / median / max | Search min / median / max |
|---|---|---|---|
| `graph.query.entity` | 1 | 1,083 / 1,112 / 1,312 | 1,107 / 1,223 / 2,014 |

At the disk floor (715 s, index at revision 20,454). The holder list returned 0 entities in 1,815 ms; its reply was not
kept, so the count is unread:

| Query | Lookup min / median / max | Search |
|---|---|---|
| `graph.query.entity` | 5,005 / 5,011 / 5,017, `value filter: read entity … context deadline exceeded` | 503, ~5,024 |
| `source_inventory` | 5,003 / 5,003 / 5,018, `context deadline exceeded` | 503 |
| `json:"namespace"` | 5,002 / 5,002 / 5,003, deadline | 503 |
| `json:"index_interval"` | 5,002 / 5,002 / 5,002, deadline | 503 |
| `acme` (common value) | 5,002 / 5,002 / 5,002, deadline | 503 |
| `NoSuchSymbolXyz706` (name miss) | 5,002 / 5,002 / 5,003, deadline | 503 |

## Reading

- About 800 holders already cost about 1.1 s per lookup, roughly 1.4 ms per serial read while graph-index was also
  building. The design's scratch count puts about 14,600 holders on semsource plus semengine alone, so one predicate
  would need on the order of 20 s at that rate. Missing the 5 s budget is not an artifact of the unfinished build.
- The busiest hash partition cannot drop below its most common value's holders (about 900 in the scratch count). At the
  rate measured here that is roughly 1.2-1.3 s per lookup added to every `code_search`, if reads under a finished,
  idle index are no faster. Whether that is "well inside" the budget, and what an idle index reads at, needs a second
  run with a partitioned build (design § D1, task 3.0).
- graph-index's indexed revision barely moved during the timed window. Whether the serial value reads delay its
  indexing was not established.

**Skipped and residual risk.** Partition timing, holder counts on a finished index, tasks 3.1 and 3.2, and storage
compared with set 2003's stack (a 48,185-revision store has no baseline here) were not measured. The early probe ran
under build load.
