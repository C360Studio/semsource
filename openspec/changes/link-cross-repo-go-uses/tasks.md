# Link cross-repository Go uses — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the spec deltas. Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 `source/ast/golang`: two checkouts; a checked consumer uses the peer's struct, named type, alias, interface,
  constant, variable and generic function (called, instantiated and as a value). Each edge's target equals the ID the
  peer's pass published. Premise: `outsideRef` returns nil for all but functions.
- [ ] 1.2 Guards, same fixture: a name declared twice, in a build-constrained file, or absent from the peer gets no edge;
  nor does a field, a standard-library type, or an import under a `go.work` or covered by a `replace`.
- [ ] 1.3 A hand-resolved consumer's plain generic call links; a local typed from that call's result stays untyped.
- [ ] 1.4 `processor/ast-source`: a consumer seeded before its peer gains the type and constant edges at its next sweep,
  and, when frozen, at its re-link; a constant removed from the peer loses its user at the next sweep.
- [ ] 1.5 `processor/code-context`: the note texts for each kind and provider. Guard: function, method and field notes
  are unchanged.

## 2. Implementation

- [ ] 2.1 `peers.go`, `imports.go`: the view carries constants, variables, type IDs and generic functions (D1, D2).
  `symbolCount` and the hand resolver's own lookups do not change.
- [ ] 2.2 `typecheck.go`: `outsideRef` and `peerID` map types, constants and variables (D1).
- [ ] 2.3 `dependents.go`: the two sentences (D3). Update `docs/design/code-edges-by-language.md`.

## 3. Verification

- [ ] 3.1 After #732 merges, merge `main`. If the Requirement "A Go seed's note says which provider answered" landed with
  text other than this delta assumes, update the delta and ask for approval again.
- [ ] 3.2 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/ast-source/...
  ./processor/code-context/...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.3 Overlay mutants (`scripts/ateam mutate`) of the mapping and the uniqueness rule are each caught.
- [ ] 3.4 Recount #731's table for semsource with the built code, no stack, and record each miss's reason in the PR. The
  semteams column is checked on the mini when a release carrying this is deployed there; say so in the PR.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
