# #706 task 3.0: literal lookup timing on one predicate (partial, stopped at the disk floor)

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
