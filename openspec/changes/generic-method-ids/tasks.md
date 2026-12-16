# Name the type in a generic type's method ID: tasks

## 0. Approval


## 1. Tests that fail on main

- [x] 1.1 `source/ast/testdata/idcollisions/golang`: two generic types, one with two type parameters, each with the same
  method. Premise: `parser.go:659` returns `""` for an index expression.
- [x] 1.2 `source/ast/golang`: literal expected IDs and receiver edges for `*A[T]`, `B[T]`, `Pair[K, V]`, `A[_]` and the
  parenthesised forms, beside a plain type whose ID is unchanged; renaming a type parameter keeps the ID.
- [x] 1.3 Type-checked: each of two clashing methods has only its own caller and its own callee.
- [x] 1.4 `processor/code-context`: `code_impact` on a generic type lists its methods under `receiver_of`, and a struct
  `T` beside `Box[T]` still lists none of them.

## 2. Implementation

- [x] 2.1 `source/ast/golang/parser.go`: the receiver-name helper (D1, D2).
- [x] 2.2 `TestFunctionParity`: map the one moved key; the golden file is not edited.
- [x] 2.3 `docs/migration/ast-entity-identity.md`: what changes, how to reset, what an in-place upgrade shows.

## 3. Verification

- [ ] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration` on `processor/ast-source` and
  `processor/code-context`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`) of the helper are each caught.
- [ ] 3.3 Recount the design's table with the built code.
- [x] 3.4 Upgrade a small store in place once, watched and not watched, including a document's link to
  such a method, and correct 2.3 and the PR if what it shows
  differs from the proposal. One NATS container, removed afterwards. Result: as the proposal says, except that in a
  source indexed once an existing link from a plain method name stays on the old copy instead of disappearing; only a
  document added later gets no link. The decision stands, so the approved text is left as it is.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
