# Design

## Context

- `scanPackage` (`source/ast/golang/imports.go:100`) skips every `_test.go` file (`:115`), so production
  resolution never binds a test type (comment `:84-86`). It caches one entry per directory keyed by a file
  signature (`:134-138`); `harvest` (`:234`) records `decls`, `methods`, `methodDecls` and `importPaths` only for
  files of the directory's own package.
- `implementsOf` (`implements.go:107`) refuses a type the scan does not hold as its unique declaration (`:120`),
  so a type declared in a `_test.go` file never gets an edge. Candidates are the type's own directory plus the
  admitted in-repo directories its production files import (`candidateDirs`, `:153-172`); interfaces are never
  implementers (`:110-112`). This is the #533 ruling D2 (`archive/2026-12-04-go-interface-implementers`).
- Interface embedding is already an `embeds` edge (`parser.go:403-414`); Go references come only from struct
  fields, `var` types and alias targets (`parser.go:379-389`, `:427-438`, `:452-463`); bodies feed `Calls` only.
- `listDependents` (`processor/code-context/dependents.go:193`) sets `Complete` false only on a failed neighbors
  read, a damaged entity or a source that did not hydrate (`:218`, `:222`, `:265`); `dependents` (`:150-158`)
  has no other signal. `code_impact` passes the reply through unchanged (`processor/mcp-gateway/query_tools.go:121`).
- semengine `b4def727`: `graph` imports `message` (`graph/graphable.go:3`), so nothing in `message` can import
  `graph`. Test files declaring `EntityID() string` + `Triples() []message.Triple`: five in `graph-ingest`, five
  in `objectstore` (four build-tagged `integration`), one in `message`, one tagged in `internal/smoke`.

## Goals / Non-Goals

Goal: list the implementers the existing rule can prove, test doubles included, and make every Go interface's
dependents say which classes the index does not record. Non-goals: see the proposal.

## Decisions

### D1 Test-file implementers (recommend A)

- **A.** A second, test-inclusive scan per directory (own cache key) adds the in-package `_test.go` files. It is
  read only by `implementsOf` for a type declared in a `_test.go` file: the type's unique declaration, its
  methods and its package's imports (test files' included) come from it; candidate interfaces and every
  `typeKey` lookup keep the production scan. An external `p_test` file is not own-package, so it gives nothing;
  a build-tagged test file is constrained, so its type gives nothing. Cost: one more parse of each directory
  that has an implementer candidate in a test file; blast radius `implements.go` + `imports.go`.
- **B.** No change; the note (D2) names test types. Cheapest; forecloses nothing, lists nothing.
- Adopter seam: none. Test implementers appear as `implemented_by` with `test: true` after the next parse.
  Production `references`, `calls` and `implements` must be byte-identical to today; a test pins it.

### D2 Disclosure of unrecorded classes (recommend A)

- **A.** `dependents` gains `note` (omitted when empty), set per seed from its entity ID: a Go interface
  (`<org>.<platform>.<system>.golang.interface.<instance>`) gets one fixed sentence naming the classes in the
  proposal. `complete` is unchanged. Cost: a field and a lookup in `dependents.go`; other lenses never match.
- **B.** `complete: false` on every Go interface seed. No shape change, but `complete` stops telling a failed
  read from a permanent limit, and an agent told to retry never gets `true`.
- **C.** Description text only. It already says Go `implemented_by` is partial; the dogfood reading shows it is
  not enough, and the description is within a few hundred bytes of its 8,192-byte budget.
- Adopter seam: a consumer that ignores unknown fields sees no change; one that wants the caveat reads `note`.
  #576 and #577 can add their own sentences to the same field.

### D3 Recall beyond the ruled candidates (recommend A)

- **A.** Keep #533 D2: no repository-wide search, no interface-to-interface match, no body references.
- **B.** Repository-wide structural match over every admitted directory, interfaces included. Would list
  `message.Storable` and the `message` test struct; costs a repository-wide interface index invalidated by any
  watch edit, and reopens the coincidental-match risk the #533 ruling accepted as a recall limit.

## Risks / Trade-offs

- A test type duplicating a production name is ambiguous in the test-inclusive scan and gets no edge (it cannot
  compile either).
- The note is static per kind: it says what the index never records, not whether anything is actually missing.
- More Go `implemented_by` edges change `code_impact` answers; the scorecard's Go questions are re-run.

## Migration Plan

Additive. Edges appear on each file's next parse (the sweep fingerprint already covers `implements`); the field
appears on the next reply. No identity change, no reseed. Rollback is a revert.

## Open Questions

- Q1 (owner): D1 — list test-file implementers? Recommend A.
- Q2 (owner): D2 — `note` beside the list, or `complete: false`? Recommend A.
- Q3 (owner): D3 — keep the #533 candidate ruling? Recommend A.
