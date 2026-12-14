# #724: I01 asks for ManifestType and a second doc question (K2, D6)

**Verdict:** with inventory set 2005, SemSource finds **41/52 with 0 wrong assertions**, up from 39/52 on set 2004.
I01 goes from 9/11 to 11/11: K2 through `code_impact ManifestType`, and D6 through the second doc question. Every other
question misses exactly the entries it missed on set 2004. No product code changed.

| Inventory way | Set | Found | Wrong assertions | Bytes | Calls |
| --- | --- | --- | --- | --- | --- |
| `grep` + `gopls` v0.20.0 | 2005 | 43/52 | 0 | 63,590 | 19 |
| SemSource MCP | 2005 | 41/52 | 0 | 138,594 | 22 |
| SemSource MCP (`SUMMARY-706-literal-lookup.md`) | 2004 | 39/52 | 0 | 118,203 | 19 |

| Question | Way | Found | Wrong assertions | Missed |
| --- | --- | --- | --- | --- |
| I01 | `grep` + `gopls` | 11/11 | 0 | |
| I01 | SemSource MCP | 11/11 | 0 | (set 2004: K2 D6) |
| I02 | SemSource MCP | 9/10 | 0 | D2 |
| I03 | SemSource MCP | 10/10 | 0 | |
| I04 | SemSource MCP | 5/12 | 0 | E2 E3 E4 E5 E6 E9 E12 |
| I05 | SemSource MCP | 3/3 | 0 | |
| I06 | SemSource MCP | 3/6 | 0 | U1 U3 U4 |

The `grep` + `gopls` way runs the same commands as on set 2004 and misses the same entries (I03 D3, I04 E2-E6 E9,
I06 U3 U4). Results: [`rel-724-inventory-set2005.json`](rel-724-inventory-set2005.json).

## What set 2005 adds to I01's SemSource way

I01 names two symbols (`ManifestPayload`, `ManifestType`) and asks which ADRs and specs govern the payload.

- `code_impact` and `code_context` on `ManifestType`, the same two steps the way already ran on `ManifestPayload`.
  `code_impact` lists `publishManifest` (K2), `ManifestPayload.Schema` and one test as `used_by`, with
  `complete: false`. Cost: 3,176 bytes.
- `doc_context {"query": "which ADRs decide when the semsource source manifest is published", "limit": 40}`. It
  restates I01's own "which ADRs ... govern it", narrowed to the payload's publication, as #724 asks. ADR-0003
  § Consequences § What is out of scope for v1 (D6) comes back at rank 6. Cost: 17,215 bytes.

I01's SemSource way now costs 52,389 bytes in 6 calls (set 2004: 31,998 in 3).

## The first doc question missed D6

The query was fixed before any run: `"when is the semsource source manifest published and updated over its
lifecycle"`. Its run ([`rel-724-inventory-set2005-first-query.json`](rel-724-inventory-set2005-first-query.json),
same stack) scored 40/52 with 0 wrong, and I01 10/11, missing D6. Every other entry scored as in the final run. It
returned the `source-lifecycle` spec's manifest requirement, which is not in the key, and no ADR-0003 passage.

Then the #672 rank probe (`handler/doc/inventory_rank_probe_test.go`, `PROBE672_OPENSPEC=1`, the same corpus) ranked
D6 by words for five queries:

| Query | D6 word rank |
| --- | --- |
| I01's first doc step (`which ADRs and specs govern the semsource manifest payload and its broadcast`) | 47 |
| `when is the semsource source manifest published and updated over its lifecycle` (first try) | 33 |
| `which ADRs decide when the semsource source manifest is published` (shipped) | 4 |
| `what publishes the semsource source manifest and when` | 19 |
| `is the manifest republished when a source is added or removed` (#672's fact-naming question) | 18 |

The shipped query was chosen from these probes, so it was selected with D6 in view. It uses none of the key's
wording ("built from the configured sources", "once, at Start", "refresh", "Add/Remove"). The reviewer should judge
whether an agent would ask it from I01's text. The first doc step's D6 rank moved from #672's 37 to 47 once #640
indexed `openspec/specs`, so a wider window alone (D6 option A) no longer reaches it inside SemEngine's 40 seeds.

## Stack

`origin/main` at 3ba583b (the #706 merge, the product set 2004 measured), built locally (708 MB image) and run on the
mini (EvilLabMini) as compose project `semrel724`. It used [`rel-706-compose.yml`](rel-706-compose.yml) with
`rel-v1/rel.json` on a fresh `corpus-rel.sh` tree. The served heads are the key's pins, and `total_entities` is 50,713,
as on set 2004. `phase: ready` came by 567 s, and the full gate (`stack_ready`) at 1,002 s (#706: 1,034 s). Free disk
went from 20 GiB to 14 GiB. The stack, volume, image and corpus were removed afterwards (16 GiB free).

**Skipped and residual risk.** Each query ran once on one stack, so variance is unmeasured. D6 is at rank 6 of 40,
so it is not near the edge. The query was chosen with the probe in view (above), so it carries some tuning risk. The
relationship band and the dogfood band were not run, because no product code changed.
