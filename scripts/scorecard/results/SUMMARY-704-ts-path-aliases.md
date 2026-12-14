# #704: TypeScript `$lib` and tsconfig `paths` imports — inventory set 2005

**Stack:** this branch at c4194e9 (`openspec/changes/ts-path-aliases`), built locally as `semsource:rel704` and run on
the mini (EvilLabMini) as compose project `semrel704`, with the #712 overlay (`rel-712-compose.yml`) and
`rel-v1/rel.json` on a fresh `corpus-rel.sh` tree at the key's pins. `phase: ready` came by 147 s and the full gate
(`stack_ready`) at 917 s. Command:
`SEMSOURCE_HTTP_PORT=38712 scripts/scorecard/inventory.sh <corpus> rel-704-inventory-set2005` (exit 0). The stack,
its volume, its image and the corpus were removed afterwards (15 GiB free).

| Inventory way | Found | Wrong assertions | Bytes | Calls |
|---|---|---|---|---|
| `grep` + `gopls` v0.20.0 | 43/52 | 0 | see JSON | see JSON |
| SemSource MCP, this branch | 42/52 | 0 | see JSON | see JSON |
| SemSource MCP, `main` at 3ba583b (#724) | 41/52 | 0 | | |

| Question | Way | Found | Wrong assertions | Missed |
|---|---|---|---|---|
| I06 | `grep` + `gopls` | 4/6 | 0 | U3 U4 |
| I06 | SemSource MCP, this branch | 4/6 | 0 | U3 U4 |
| I06 | SemSource MCP, `main` (#724) | 3/6 | 0 | U1 U3 U4 |

I06's `code_impact parseSourceManifest` now lists `loadInventory` (`ui/src/lib/api/workbench.ts:102`) as its one
`caller`, `total: 1`, `complete: false`. On `main` the list was empty. Every other question finds and misses exactly
the entries it did in #724's run (`rel-724-inventory-set2005.json`); the `grep` + `gopls` way is unchanged.

Results: [`rel-704-inventory-set2005.json`](rel-704-inventory-set2005.json).

**Skipped and residual risk.** One run on one stack, so variance is unmeasured. The relationship and dogfood bands
were not run. Only the semsource UI exercises the new resolution in this corpus.
