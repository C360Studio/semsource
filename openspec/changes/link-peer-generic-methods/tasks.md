# Link another repository's generic methods: tasks

## 0. Approval

- [ ] 0.1 Owner approves `proposal.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Tests that fail on main unless marked a guard

- [ ] 1.1 `source/ast/golang`: a checked consumer calls another repository's generic methods: pointer and value
  receivers, two type parameters, a method in another file than its type, an alias of an instantiation, embedding in
  either repository, from generic code, and as a method value and method expression. Literal expected IDs. Premise:
  `harvestMethod` (`imports.go`) returns for a receiver that is not a bare name.
- [ ] 1.2 Guards, same fixture: the plain control links; a method in a build-constrained file, or declared in two build
  variants, gets no edge.
- [ ] 1.3 Guard: a hand-resolved call on a generic type gets no method edge, in its own repository and across two.
- [ ] 1.4 `processor/ast-source`: a consumer indexed before the other repository gains the edge at its next sweep and,
  when frozen, at its re-link; removing the method drops the edge.

## 2. Implementation

- [ ] 2.1 `imports.go`: record generic receivers' methods in a table only the published view reads; the hand resolver's
  table is unchanged. `peers.go`: `fillPeerPackage` reads it for a generic type.
- [ ] 2.2 `docs/design/code-edges-by-language.md`: the sentence saying these methods do not link.

## 3. Verification

- [ ] 3.1 `task verify` to the end; `go test -race -tags=integration ./processor/ast-source/...`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`) of the new lines are each caught.
- [ ] 3.3 Recount semteams' edges with the built code and compare with the proposal.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
