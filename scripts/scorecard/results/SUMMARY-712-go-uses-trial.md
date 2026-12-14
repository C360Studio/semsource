# #712 trial: a type-checked Go uses index beside the hand resolver

**Verdict: pass.** Every edge the checker emitted is one gopls v0.20.0 reports (77,687 of 77,687, zero unreported,
zero query errors), the pass condition of `go-type-checked-uses-trial` (design.md, Migration Plan). 12 of the 13
target entries now have an edge; the 13th (K5) has none by design. The costs are seed time, a heavier image and a
growing container, measured below.

**Corpus:** a `corpus-rel.sh` tree (semsource `6698e9a071a9`, semengine `08a477cdd891`, semteams `508a215872c5`).
**Build:** PR #716 at 66f2e3a (main 4e1a7dc merged); `main` is 8cf9331.

## Checker against gopls (task 3.3, no stack)

`go-uses-trial/` runs the hand parser, then `golang.Check`, over each repository, and asks gopls (`references`, or
`implementation` for `implements`, one query per target, through one shared `-remote` daemon) whether each edge's
target is used inside its source's lines. Result: [`rel-712-go-uses-trial.json`](rel-712-go-uses-trial.json).

| Repository | Go files (type-checked) | Check | Hand edges | After the check | gopls reports |
|---|---|---|---|---|---|
| semengine | 1,460 (1,223) | 18 s | calls 20,666, refs 1,399, impl 116, embeds 67 | calls 27,489, uses 24,620, impl 526, refs 1,394, embeds 66 | 49,340 / 49,340 |
| semsource | 824 (726) | 1 s | calls 9,409, refs 439, impl 19, embeds 28 | calls 11,931, uses 9,562, impl 155, refs 439, embeds 28 | 21,097 / 21,097 |
| semteams | 265 (239) | 1 s | calls 3,233, refs 282, impl 2, embeds 9 | calls 3,672, uses 3,561, impl 74, refs 280, embeds 9 | 7,250 / 7,250 |

Files not type-checked are those no `./...` load builds (other build tags, `testdata`); they keep hand edges. Check
seconds are with a warm build cache; the first run took 19, 7 and 16 s.

**Hand edges the checker dropped (D3) that were correct:** 10 of 10 dropped, none retyped, all reported by gopls.

- 8 self-edges (semengine 6, semteams 2): a recursive type referring to itself (`health.Status`,
  `component.PropertySchema`, `openAPISchema`, ...) and one self-embedding test type. The checker records no `uses`
  edge from an entity to itself (a recursive call still records `calls`); such an edge adds no dependent to an
  impact answer.
- 2 `implements` in semengine from test types to interfaces their package does not import
  (`message.TestStoredEntity` → `graph.Graphable`, `payloadregistry.TestPayload` → `component.Validatable`). The
  checker looks for interfaces in a package's own and imported scopes (D2); gopls matches method sets across the
  workspace.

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
says so. The type check runs twice per seed (seed pass and re-link pass). Seed timings come from one run each on a
laptop under disk pressure, not the mini.
