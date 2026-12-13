# Inventory set v2002 on beta.17: the "before" for milestone L (#669)

**Stack:** the released v1.0.0-beta.17 core image (`ghcr.io/c360studio/semsource:1.0.0-beta.17@sha256:c5a8cc1a…`,
the override `rel-v1-beta17/compose.rel17.yml`). It ran on the mini as its own compose project `semrel669`, at
Tier 0 plus the semantic index, over a fresh `corpus-rel.sh` tree (semsource `6698e9a071a9`, semengine `08a477cdd891`,
semteams `508a215872c5`), and was torn down with `down -v` afterwards. The set is `inventory-rel.json` version 2002:
I01 unchanged, plus I02–I06 with keys in [`rel-v1/inventory-keys-I02-I06.md`](rel-v1/inventory-keys-I02-I06.md).
The baseline is gopls v0.20.0 plus grep.

Two runs: **at the gate** (`rel-v1-beta17-inventory-set2002.json`, 13:50Z, the moment `run.sh`'s condition held:
ready, name index and semantic index caught up) and **settled** (`…-settled.json`, 13:53Z). Doc-to-code links land
after ready on a one-shot store (#673), and the only difference between the runs is I02's D1. Timeline and final status
are in [`rel-v1-beta17-set2002/`](rel-v1-beta17-set2002/).

| Inventory way | Found | Wrong assertions | Bytes | Calls |
|---|---|---|---|---|
| `grep` + `gopls` v0.20.0 | 43/52 | 0 | 63,590 | 19 |
| SemSource MCP, settled | 10/52 | 6 | 50,870 | 15 |
| SemSource MCP, at the gate | 9/52 | 6 | 49,947 | 15 |

## By scope

The owner's ruling on #669 (2026-12-10) asks for single-repository cross-kind entries to be reported apart.

| Scope | Questions | `grep` + `gopls` | SemSource (settled) | SemSource wrong assertions |
|---|---|---|---|---|
| One repository, across kinds | I02, I03, I06 | 23/26 | 3/26 | 2 |
| Across repositories | I04, I05 | 9/15 | 5/15 | 2 |
| Across repositories and kinds (the trial question) | I01 | 11/11 | 2/11 | 2 |

## By question (settled)

| Question | Way | Found | Wrong assertions | Missed |
|---|---|---|---|---|
| I01 | `grep` + `gopls` | 11/11 | 0 | — |
| I01 | SemSource MCP | 2/11 | 2 | K1 K2 K3 K5 D1 D2 D3 D5 D6 |
| I02 | `grep` + `gopls` | 10/10 | 0 | — |
| I02 | SemSource MCP | 1/10 | 1 | H1–H7 D2 D3 |
| I03 | `grep` + `gopls` | 9/10 | 0 | D3 |
| I03 | SemSource MCP | 2/10 | 0 | C1–C6 D1 D3 |
| I04 | `grep` + `gopls` | 6/12 | 0 | E2 E3 E4 E5 E6 E9 |
| I04 | SemSource MCP | 2/12 | 2 | E1–E6 E8 E9 E11 E12 |
| I05 | `grep` + `gopls` | 3/3 | 0 | — |
| I05 | SemSource MCP | 3/3 | 0 | — |
| I06 | `grep` (no TypeScript language server) | 4/6 | 0 | U3 U4 |
| I06 | SemSource MCP | 0/6 | 1 | U1–U6 |

At the gate SemSource differed only on I02: 0/10, because D1 (`AGENTS.md` Architecture) arrives with the doc links.
I01 reproduces beta.17's committed numbers (2/11, 2 wrong assertions), so the stack and corpus match #663's.

## Causes of the misses, one issue each

| Cause | Entries | Wrong assertions | Issue |
|---|---|---|---|
| A Go type's dependents miss functions that use it, while saying `complete: true` (semsource's struct misses K1 and K3, semteams' copy misses K5, as in [beta.17's regrade](SUMMARY-beta17-regrade.md)) | I01 K1–K3 K5 | I01 ×2 | #670, #655, #671 (open in L) |
| An interface's dependents list none of its implementers, while saying `complete: true` | I02 H1–H7 | I02 ×1 | #702 |
| A constant's dependents are empty, while saying `complete: true` (each of the two constants misses its own reader) | I04 E8 E11 | I04 ×2 | #703 |
| A TypeScript function's callers in another file are absent, while saying `complete: true` | I06 U1 | I06 ×1 | #704 |
| A struct field or config key has no node | I03 C1–C6 | — | #705 |
| `code_search` does not match a string literal (a wire subject) | I04 E1 | — | #706 |
| Merged doc passages keep only the first heading | I02 D2 D3 | — | #707 |
| No link from a TypeScript consumer to the Go route and types that serve it | I06 U2–U6 | — | #708 |
| OpenSpec capability specs are not ingested | I01 D1 D5, I03 D1 | — | #640 |
| doc_context does not return the governing ADR section | I01 D2 D3 D6, I03 D3 | — | #672 |
| Doc-to-code links land after ready on a one-shot store (at the gate only) | I02 D1 | — | #673 |
| A value reached only through a table row, a struct field or stored bytes | I04 E2–E6 E9 E12, I06 U3 U4 | — | #715 |

**Reached only through a table row, a struct field or a stored byte slice:** I04 E2–E6, E9 and E12, and I06 U3–U4.
graph-query subscribes on every row of `QueryVerbs`, the gateway binds its fields from the same table, the readers send
on `r.subject`, and `handleSources` serves the bytes `marshalManifest` stored. The baseline misses E2–E6, E9, U3 and
U4 too (it reaches E12 only through a subject comment at `chainpause/decision_handler.go:427`), so these entries bound
what a static index can answer rather than mark a SemSource defect. Tracked as #715 (unplaced, for a judge).

## What this measures, and what it does not

- The 4 + 2 wrong assertions all come from one pattern: an empty or short dependents list that says it is complete.
  This is the headline for L's fixes. The five new questions add 4 to I01's 2, across an interface, two constants and a
  TypeScript function, so a fix tuned only to I01's type would leave 4 of 6.
- Single-repository docs-to-code is where SemSource is furthest behind: 3/26 against 23/26. Only the docs half scores
  at all (I02 D1, I03 D2 and D4); no code entry in a single-repository question is found.
- I05 is the control: a plain call graph both ways get fully right, and SemSource does not credit semteams'
  same-named semstreams function (the trap).
- Not measured: Tier 1 (this run is Tier 0 plus the semantic index); latency is not comparable across runs
  (the gate run included gopls' first load).
