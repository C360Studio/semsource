# Link another repository's generic methods: tasks

## 0. Approval


## 1. Tests that fail on main unless marked a guard

- [x] 1.1 `source/ast/golang`: a checked consumer calls another repository's generic methods: pointer and value
  receivers, two type parameters, a method in another file than its type, an alias of an instantiation, embedding in
  either repository, from generic code, and as a method value and method expression. Literal expected IDs. Premise:
  `harvestMethod` (`imports.go`) returns for a receiver that is not a bare name.
- [x] 1.2 Guards, same fixture: the plain control links; a method in a build-constrained file, or declared in two build
  variants, gets no edge.
- [x] 1.3 Guard: a hand-resolved call on a generic type gets no method edge, in its own repository and across two.
- [x] 1.4 `processor/ast-source`: a consumer indexed before the other repository gains the edge at its next sweep and,
  when frozen, at its re-link; removing the method drops the edge.

## 2. Implementation

- [x] 2.1 `imports.go`: record generic receivers' methods in a table only the published view reads; the hand resolver's
  table is unchanged. `peers.go`: `fillPeerPackage` reads it for a generic type.
- [x] 2.2 `docs/design/code-edges-by-language.md`: the sentence saying these methods do not link.

## 3. Verification

- [x] 3.1 `task verify` to the end; `go test -race -tags=integration ./processor/ast-source/...`.
- [x] 3.2 Overlay mutants (`scripts/ateam mutate`) of the new lines are each caught.
- [x] 3.3 Recount semteams' edges with the built code and compare with the proposal.

## Review round 1 (PR #764, at 04b68ca)

- [x] R1.1 A caller whose pinned version has an interface, a generic interface or a plain type where the indexed
  checkout has a generic type gets no edge to the generic method: by hand, checked, and applied again, as a call through
  a parameter, a field, another repository's field and a constructor's result, and as a value, vendored or not.
- [x] R1.2 Generic methods sit in a table only the checker's mapping reads, for a method of a generic non-interface type.
- [x] R1.3 Recount semteams with the committed code: 11 edges gained, none lost, the same set as in the proposal.

## Review round 2 (PR #764, at 9d5ad5a)

- [x] R2.1 The peer table of generic methods is unexported, and the package's exported API is the same as on main.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
