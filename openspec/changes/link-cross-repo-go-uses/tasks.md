# Link cross-repository Go uses — tasks

## 0. Approval

- [x] 0.1 Owner approves `proposal.md`, `design.md` and the spec deltas.

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 `source/ast/golang`: two checkouts; a checked consumer uses the peer's struct, named type, alias, interface,
  constant, variable and generic function (called, instantiated and as a value). Each edge's target equals the ID the
  peer's pass published. Premise: `outsideRef` returns nil for all but functions.
- [x] 1.2 Guards, same fixture: a name declared twice, in a build-constrained file, or absent from the peer gets no edge;
  nor does a field, a standard-library type, or an import under a `go.work` or covered by a `replace`.
- [x] 1.3 A hand-resolved consumer's plain generic call links; a local typed from that call's result stays untyped.
- [x] 1.4 `processor/ast-source`: a consumer seeded before its peer gains the type and constant edges at its next sweep,
  and, when frozen, at its re-link; a constant removed from the peer loses its user at the next sweep.
- [x] 1.5 `processor/code-context`: the note texts for each kind and provider. Guard: function, method and field notes
  are unchanged.

## 2. Implementation

- [x] 2.1 `peers.go`, `imports.go`: the view carries constants, variables, type IDs and generic functions (D1, D2).
  `symbolCount` and the hand resolver's own lookups do not change.
- [x] 2.2 `typecheck.go`: `outsideRef` and `peerID` map types, constants and variables (D1).
- [x] 2.3 `dependents.go`: the two sentences (D3). Update `docs/design/code-edges-by-language.md`.

## 3. Verification

- [x] 3.1 After #732 merges, merge `main`. If the Requirement "A Go seed's note says which provider answered" landed with
  text other than this delta assumes, update the delta and ask for approval again.
- [x] 3.2 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/ast-source/...
  ./processor/code-context/...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [x] 3.3 Overlay mutants (`scripts/ateam mutate`) of the mapping and the uniqueness rule are each caught.
- [x] 3.4 Recount #731's table for semsource with the built code, no stack, and record each miss's reason in the PR. The
  semteams column is checked on the mini when a release carrying this is deployed there; say so in the PR.

## Review round 1 (PR #737, at b51ff6d)

- [x] R1.1 A name two files declare as different kinds gets no edge, checked or hand (finding 1).
- [x] R1.2 Calling another repository's function-typed variable is a `uses` edge, also when the index holds a constant of
  that name and when the resolution is applied again (finding 2).
- [x] R1.3 A checked use or call of a vendored dependency links to the repository indexed under its import path, copy
  indexed or not, at the first check and on a frozen re-link (finding 3, judge ruling C, comment 7752393276). The
  indexed copy stays the target while no repository serves the import.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
