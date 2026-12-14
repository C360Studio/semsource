# #712 trial: a type-checked Go uses index beside the hand resolver

**Verdict: pass.** Every edge the checker emitted is one gopls v0.20.0 reports (78,544 of 78,544, zero unreported,
zero query errors), the pass condition of `go-type-checked-uses-trial` (design.md, Migration Plan). 12 of the 13
target entries now have an edge; the 13th (K5) has none by design. The costs are seed time, a heavier image and a
growing container, measured below.

**Corpus:** a `corpus-rel.sh` tree (semsource `6698e9a071a9`, semengine `08a477cdd891`, semteams `508a215872c5`).
**Build:** the checker table is PR #716 at 42de719 (review round 1 fixed; round 2 rerun below); the stack numbers and the set-2002 regrade
below were measured at 66f2e3a, before those fixes (main 4e1a7dc merged); `main` is 8cf9331.

## Checker against gopls (task 3.3, no stack)

`go-uses-trial/` builds every repository's peer view first, then runs the hand parser (with peers and the walk scope,
as the component does) and `golang.Check` with the parser's admission over each repository. It asks gopls
(`references`, or `implementation` for `implements`, one query per target, from the caller's module for a peer
target, through one shared `-remote` daemon) whether each edge's target is used inside the source's own declaration in
the edge's role: a `calls` edge needs a call of a function or method (not a conversion or an index), a `uses` edge a
use inside the source's own span (its own value for one name of a `var a, b = x, y`), as `judge.go` decides
(`judge_test.go` pins 12 wrong owner and role cases). Result: [`rel-712-go-uses-trial.json`](rel-712-go-uses-trial.json).

| Repository | Go files (type-checked) | Check | Hand edges | After the check | gopls reports |
|---|---|---|---|---|---|
| semengine | 1,460 (1,223) | 2.4 s | calls 20,666, refs 1,399, impl 116, embeds 67 | calls 27,430, uses 24,679, impl 753, refs 1,394, embeds 66 | 49,567 / 49,567 |
| semsource | 824 (726) | 1.6 s | calls 10,106, refs 439, impl 19, embeds 28 | calls 12,676, uses 9,577, impl 189, refs 439, embeds 28 | 21,566 / 21,566 |
| semteams | 265 (239) | 1.1 s | calls 3,233, refs 282, impl 2, embeds 9 | calls 3,665, uses 3,568, impl 235, refs 280, embeds 9 | 7,411 / 7,411 |

Files not type-checked are those no `./...` load builds (other build tags, `testdata`); they keep hand edges. Check
seconds are with a warm build cache. `implements` now compares every named type with every interface across a load's
packages, imported or not; semsource's hand calls include its peer calls into semengine. The v1 run (66f2e3a, a
line-span judge, no peers) reported 77,687 of 77,687.

**Rerun after review round 2 (0139e4a).** The judge now credits `implements` only at the implementing type's own
name, not anywhere on its line. The round-2 checker fixes change the watch path and attribution only inside
declarations sharing a line, which gofmt never writes. Rerun of the edge build plus gopls over `implements` only
(`-pred`; [`rel-712-go-uses-trial-implements.json`](rel-712-go-uses-trial-implements.json)): every repository's
hand and checked edge counts per predicate equal the table above; 1,177 of 1,177 checked `implements` edges reported
(semengine 753, semsource 189, semteams 235) and the 1 dropped hand `implements` too, 0 query errors, 0 load
failures (none of the three trees holds a package input linked outside its root). `calls` and `uses` were not asked
of gopls again; their judge is unchanged. Check seconds on this run were 20, 7 and 22 with a cold build cache. After review round 3 (the judge's ruling: whole reachable modules guarded, defined
interfaces on watch, a frozen re-link reusing the seed's check), a rerun without gopls gave the same per-predicate
counts, 12 of 13 entries, 0 load failures and 2.3, 1.5 and 1.1 s warm. Round 4 (go.mod files parsed strictly so local
replacements are guarded, and containment checked before each module file is read) was not rerun on the corpus.

**Hand edges the checker dropped (D3) that were correct:** 9 of 9 dropped, none retyped, all reported by gopls.

- 8 self-edges (semengine 6, semteams 2): a recursive type referring to itself (`health.Status`,
  `component.PropertySchema`, `openAPISchema`, ...) and one self-embedding test type. The checker records no `uses`
  edge from an entity to itself (a recursive call still records `calls`); such an edge adds no dependent to an
  impact answer.
- 1 `implements` in semengine, `message.TestStoredEntity` → `graph.Graphable`: the type exists only in
  `message`'s test variant, whose `Triple` is a different `go/types` type from the `message.Triple` that
  `Graphable.Triples()` returns through `graph`'s import, so `types.Implements` says no; gopls matches method names
  across package variants.

**The 13 entries.** K1, K2, K3, E8 and E11 are linked by `uses`, H1–H7 by `implements`; no hand edge linked any.
K5 has no in-pass edge: its target is in another repository, and the trial maps only peer functions and methods.

## Seed, image and offline (task 3.4, one stack at a time on this laptop)

| | `main` 8cf9331 | PR #716 66f2e3a |
|---|---|---|
| Image | 77.6 MB | 708 MB (Go toolchain, gcc and musl-dev for cgo) |
| `phase: ready` | 82 s | 144 s |
| Full gate (`stack_ready`: index, embeddings, doc links) | 687 s | 841 s |
| Seeding container growth | — | 2.49 GB (Go build cache 1.2 GB plus module cache) |
| Type-check fallbacks | — | 0 |

Earlier runs of 7022263 (the same code before the main merge) reached `phase: ready` at 145 s and 150 s; the second
stopped at the 8 GiB disk floor at 726 s with the index at 27,671 of 48,185.

**Offline boot** (`rel-712-compose-offline.yml`: the network is `internal`, no route out, empty module and build
caches): `phase: ready` at 95 s; each repository logs one "Go type check fell back to hand-resolved edges" warning
per pass (semengine 100 packages, semsource 113, semteams 72, first reason `could not import ... (invalid package
name: "")`) and the pass succeeds; the index caught up at 653 s. `code_impact` on `ManifestPayload` returned the hand
note ("This symbol's package was not type-checked and uses the hand resolver. ...") on both seeds.

**set-2002 regrade** ([`rel-712-inventory-set2002.json`](rel-712-inventory-set2002.json), at the gate):

| Way | #711 (8cf9331) | #712 (66f2e3a) | Wrong assertions |
|---|---|---|---|
| `grep` + `gopls` v0.20.0 | 43/52 | 43/52 | 0 |
| SemSource MCP | 13/52 | 25/52 | 0 |

Gained: I01 K1 K3 K5, I02 H1–H7, I04 E8 E11; none lost. K2 depends on `ManifestType`, which I01's fixed SemSource
calls never ask about (they query `ManifestPayload`); the checker does emit K2's edge.

## What follows

A pass closes #671 (body uses: `uses`), #702 (implementers: `implements` via `types.Implements`) and #703
(constants: `uses`) into the index, per the design. Every Go seed still says `complete: false` (D4).

**Skipped and residual risk.** Importers are not re-checked after a watch edit (`// shortcut:` in
`processor/ast-source/typecheck.go`), so an importer can point to a wrong live target until its next edit; the note
says so. The stack and set-2002 numbers predate the round-1 fixes (42de719 adds the admission cache and cross-load
`implements`, which can only add `implements` edges and checks in about the same time); they were not re-measured. The type check runs twice per seed (seed pass and re-link pass). Seed timings come from one run each on a
laptop under disk pressure, not the mini.
