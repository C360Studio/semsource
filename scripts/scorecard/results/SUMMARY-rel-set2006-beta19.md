# sem* corpus across Go and TS/Svelte on v1.0.0-beta.19 (#679)

**With two questions that cross Go and TypeScript added, SemSource finds 59 of 74 inventory entries at Tier 0 and 58 at
Tier 1, with 0 wrong assertions. That is 79.7% and 78.4%, just under the gate's 80% mark.** The six older questions still
give 42 of 52. `grep` plus `gopls` finds 63 of 74. The new loss has one main cause: `code_search` matches string literals
in Go only (#796).

**Date:** 2026-12-19. **Machine:** the Intel Mac mini, one stack at a time, each from an empty store. **Image and corpus
pins:** those of [`SUMMARY-tier0-vs-tier1-beta19.md`](SUMMARY-tier0-vs-tier1-beta19.md) (#678), the "before" here.

**Later check (#814):** some steps, for both ways, use a symbol name that neither the question nor an earlier answer gives.
Without them SemSource finds 44 at Tier 0 and 43 at Tier 1, and `grep` plus `gopls` 55
([`SUMMARY-supplied-names-beta19.md`](SUMMARY-supplied-names-beta19.md)). The figures below are as published.

## The corpus already had TS and Svelte

The issue says the corpus is three Go repositories. It was not: `deploy/dogfood/sem.json` and the scorecard's
[`rel.json`](rel-v1/rel.json) have always asked for `typescript` and `svelte`, and semteams at the pin has 353 TypeScript
and 101 Svelte files, which #678's run had already ingested. What was missing was a question across the languages. So no
repository was added and no pin moved. To show what the languages add, one leg ran the same corpus with every source cut to Go
([`rel-go-only.json`](rel-set2006/rel-go-only.json)).

| Tier 0, same three repositories | Go only | All languages | Difference |
| --- | --- | --- | --- |
| Entities | 46,923 | 50,833 | +3,910 |
| of which TypeScript / Svelte | 0 / 0 | 2,274 / 1,476 | |
| Seed time, start to harness gate | 16 min 33 s | 17 min 23 s | +50 s |
| Seed CPU seconds, SemSource / NATS | 2,195 / 2,886 | 2,258 / 3,076 | +253 |
| NATS storage on disk | 1,463 MiB | 1,575 MiB | +112 MiB |
| Relationship band | 4/7 | 4/7 | |
| Inventory, 74 entries | 53 | 59 | +6 |

The other 160 entities are JavaScript (26), Python (67) and folders. One run per row, so a
difference of seconds in seed time is within what a repeat can move.

Against #678, on the same config:

| | Tier 0, #678 | Tier 0, now | Tier 1, #678 | Tier 1, now |
| --- | --- | --- | --- | --- |
| Entities | 50,833 | 50,833 | 50,833 | 50,833 |
| Seed time | 17 min 23 s | 17 min 23 s | 62 min 38 s | 64 min 10 s |
| Relationship band | 4/7 | 4/7 | 4/7 | 4/7 |
| Inventory I01–I06 | 42/52 | 42/52 | 42/52 | 42/52 |

No relationship verdict and no I01–I06 entry changed at either tier. This is also the repeat #678 did not have for sem*.

## The two new questions

Keys: [`inventory-keys-I07-I08.md`](rel-v1/inventory-keys-I07-I08.md), committed (`4aa6763`) before SemSource had answered
either question.

| | `grep` + `gopls` | SemSource T0 | SemSource T1 | SemSource T0, Go only |
| --- | --- | --- | --- | --- |
| **I07** `GET /graph/triples`: semteams' UI to semengine | 11/13, 8,794 B | 10/13, 38,256 B | 10/13, 35,866 B | 5/13 |
| missed | G5 G6 | T6 G5 G6 | T6 G5 G6 | T1–T6 G5 G6 |
| **I08** `agent.run.approval-pending`: semteams Go to its UI | 9/9, 2,633 B | 7/9, 29,535 B | 6/9, 30,479 B | 7/9 |
| missed | none | U1 U2 | U1 U2 D1 | U1 U2 |

- **Each side works on its own.** Asked for `getTriples`, SemSource lists all four callers, one of them inside a `.svelte`
  file.
- **Nothing joins the sides.** The calls had to name a symbol on each side. Given only the shared string, SemSource returns
  the Go holders and no TypeScript (#796), and does not say that TypeScript was not searched. I08's U1 and U2 are lost
  that way. The contract link itself is #708.
- **T6 would survive a fix to #796.** Its route sits inside a template literal, which an exact match cannot equal.
- **G5 and G6** are helpers one and two calls below the handler. Neither way's steps reach them.
- **D1 at Tier 1** is a strict miss. The answer holds ADR-029's addendum by its opening passage, not the decision section the
  key names. The key was left as committed.

## Totals, set 2006

| | `grep` + `gopls` | SemSource T0 | SemSource T1 |
| --- | --- | --- | --- |
| Entries found | 63/74 | 59/74 | 58/74 |
| Wrong assertions | 0 | 0 | 0 |
| Context | 75,017 B | 208,914 B | 201,639 B |

Three entries differ between the tiers: I01's D2 and I08's D1 are lost at Tier 1, and I02's D2 is gained. I07 is slower at
Tier 1, 5.6 s against 3.6 s; most of it is `code_impact` (#730). Tier 1 again logged `nats: slow consumer` errors, 67
(#795); Tier 0 logged none.

## How it ran

`W` holds the corpus as `rel/`, built by `corpus-rel.sh`:

```bash
L=scripts/scorecard/results/tier0-vs-tier1-beta19/run-legs.sh
$L $W rel-t1-set2006 rel-t0-set2006
LEG_CONFIG=scripts/scorecard/results/rel-set2006/rel-go-only.json $L $W rel-t0-goonly
```

`LEG_CONFIG` and `LEG_HOOK` are new in the runner. The hook held the Tier 1 stack for a few extra `code_search` calls after it
was scored. Answers are in `beta19-rel-<leg>-B.json` and `-inventory.json`, cost samples in
`tier0-vs-tier1-beta19/evidence/`. Lowest free disk was 12.6 GiB. The stacks and their volumes were removed.

## Not covered

- The `deploy/dogfood` stack itself was not booted. Its config names the same languages, plus semconnect, which also has
  TypeScript and Svelte.
- No relationship-band question was added: the band stays at seven so the gate's "5 of 7" keeps its meaning.
- **Seed timings had light company.** `grep`, `gopls` and the matcher tests ran on the host during the Tier 1 seed.
