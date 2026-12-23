# #796: TypeScript, JavaScript and Svelte literals on the sem* corpus

**With this branch, `code_search` finds the TypeScript and Svelte holders #796 names. The busiest literal partition
answers in under 1 s, as before. Inventory set 2006 stays at 59/74 with 0 wrong assertions.** I08's two UI entries (U1,
U2) are now found. Two doc entries beta.19 found, I01 D2 and I08 D1, are now missed. Their `doc_context` steps return
re-split passages from the doc splitter change merged after beta.19 (#787, PR #839), not from this change.

**Date:** 2026-12-23. **Machine:** the Intel Mac mini, one stack, from an empty store. **Build:** this branch at
572c514 (main a10ac26 plus the change), built locally. **Stack:** compose project `semrel796` with
[`rel-796-compose.yml`](rel-796-compose.yml) (nats and semsource only, Tier 0) and [`rel.json`](rel-v1/rel.json) on a
fresh `corpus-rel.sh` tree (the set 2006 pins). 51,756 entities. `phase: ready` came by 2 min 36 s (30 s samples) and the full gate
(index ready, doc links reconciled) at 17 min 33 s. NATS storage was 1,571 MiB, and the semsource container wrote
2.5 GB of Go modules and build cache. Free disk was 16 GiB at the start and 11.7 GiB at its lowest. The stack, volume,
image and corpus were removed afterwards.

An earlier start stopped at the disk watchdog (10.5 GiB) three minutes in, because the image build left 2.2 GB of
build cache. It was torn down and the cache pruned before the measured run.

## Task 3.1: lookup load

An offline parse of the same tree, with the shipped parsers, finds 116,567 Go, 17,052 TS/JS and 906 Svelte
(holder, value) pairs. TS/JS and Svelte add about 15% to Go's. The busiest partition is `code.literal.p175` with about
1,280 holders, led by `acme` (805; #706: 1,145 in its busiest). The issue's queries sit in partitions of 436-587
holders.

`code_search` (`POST /code-context/search`, default limit, five runs each, seconds; all 200):

| Query | Times |
| --- | --- |
| `/graph/triples` | 0.570 0.655 0.520 0.510 0.511 |
| `agent.run.approval-pending` | 0.461 0.455 0.457 0.457 0.460 |
| `/flowbuilder/flows` | 0.537 0.530 0.532 0.530 0.530 |
| `acme` (busiest partition) | 0.975 0.936 0.961 0.955 0.962 |
| `test` (second busiest) | 0.958 0.955 0.951 0.930 0.929 |
| `graph.query.entity` | 0.499 0.493 0.506 0.503 0.501 |
| `NoSuchSymbolXyz796` | 0.430 0.446 0.431 0.431 0.430 |
| a 201-byte query (no lookup) | 0.006 0.006 0.006 0.006 0.006 |

Against #706 (`acme` 0.90-1.06 s, `graph.query.entity` 0.46-0.65 s), nothing is materially slower. Every lookup is
well inside graph-index's 5 s budget.

Holders returned (limit 50), other than Go:

- `/graph/triples`: `TRIPLES_ENDPOINT` (`ui/src/lib/services/runStatusApi.ts:21`), `fakeBackend`, `serve`, and the
  test file `runStatusApi.test.ts`.
- `agent.run.approval-pending`: `deriveRunStatuses` and `createRunStatusStore` (`ui/src/lib/stores/runStatus.svelte.ts`),
  `approvalTriple`, and five test or e2e spec files.
- `/flowbuilder/flows`: `API_BASE` (`ui/src/lib/services/flowApi.ts:6`), `flowApi.test.ts`, `ui-profile.spec.cjs`.

A test file appears as a holder because its `describe`/`it` calls are top-level statements (design D3).

## Task 3.2: inventory set 2006

[`rel-796-t0-inventory.json`](rel-796-t0-inventory.json), against beta.19's
[`beta19-rel-t0-set2006-inventory.json`](beta19-rel-t0-set2006-inventory.json):

| Question | beta.19 SemSource | this branch | grep + gopls |
| --- | --- | --- | --- |
| I01 | 11/11 | 10/11 (D2 missed) | 11/11 |
| I02 | 9/10 | 9/10 | 10/10 |
| I03 | 10/10 | 10/10 | 9/10 |
| I04 | 5/12 | 5/12 | 6/12 |
| I05 | 3/3 | 3/3 | 3/3 |
| I06 | 4/6 | 4/6 | 4/6 |
| I07 | 10/13 | 10/13 (T6 missed) | 11/13 |
| I08 | 7/9 (U1, U2 missed) | 8/9 (D1 missed) | 9/9 |
| **Total** | **59/74, 0 wrong** | **59/74, 0 wrong** | 63/74 |

- **Gained:** I08 U1 and U2, the semteams UI holders of `agent.run.approval-pending`. That is #796's fix.
- **Still missed, as disclosed:** I07 T6, the route built inside `` `${base}/graph/triples?...` ``, which records
  `/graph/triples?` (design D2's limit).
- **Lost, not from this change:** I01 D2 (ADR-0001) and I08 D1 (ADR-029's addendum). Both come from a
  `doc_context` step. That verb reads passages only, and this change adds literal facts to code entities that no ranking
  text reads (guard test). The store now holds ADR-029 passages `_0011` to `_0014`, which beta.19 did not return. The
  passage that beta.19 credited (`_0010`, "Decision and framework alignment") still exists, but it now ranks below the
  40-passage limit. #839 changed passage boundaries after beta.19.

**Skipped and residual risk.** Single runs, so variance is unmeasured. The doc losses are attributed by mechanism, not
by a main-build leg on the same corpus. That leg would cost another stack run of about 30 minutes at the disk floor. The
holder counts come from an offline parse that approximates the handler's file selection.
