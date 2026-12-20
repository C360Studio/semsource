# Java interface extends: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval.

## 1. Tests that fail on main unless marked a guard, in `source/ast/java`

- [ ] 1.1 Links: an interface extending one and two interfaces, generic and plain, in the same file, a sibling file and by
  import, each target compared with the definition's own ID. Guard: an external parent stays external.
  Premise: `extractInterface` (`parser.go:402`).
- [ ] 1.2 Nested names: `extends` and `implements` on a class and `extends` on an interface bind to a type nested beside
  them, inherited from another file, and over a sibling file's namesake; a nested type out of scope is not bound; a name
  inherited twice gives no link; `Outer.Inner` gives none; a full name in the tree links. Premise: `hierarchyRefID` (`imports.go`).
- [ ] 1.3 Calls: a method of a parent interface, one and two levels up, through a parameter, a bare call in a class and in
  a default method. Premise: `nextAncestors` (`calls.go`).
- [ ] 1.4 Order: a superclass's method wins over an interface's at the same and at a shorter distance; an interface that
  overrides wins when the overridden one is also named directly; a private superclass method, and a static or private
  interface one, is not inherited. Guard: two unrelated interfaces at one distance give no link. Premise:
  `methodCandidates` (`calls.go`).
- [ ] 1.5 Generics: an override of `Repo<T>.save(T)` links to the override, through two generic levels and a generic
  superclass; `save(Batch)` beside an inherited `save(User)` gives no link; a raw parent uses the bound.

## 2. Implementation

- [ ] 2.1 One reader of the clause for `extractInterface` and the ancestor walk; `superInterfaces`, the `interfaces` flag
  and the `extends` field lookups go.
- [ ] 2.2 `hierarchyRefID` finds the type through `resolveClass`.
- [ ] 2.3 The ancestor order of D1 and the type arguments of D2.
- [ ] 2.4 `ROADMAP.md`: a line for the next release. `docs/design/code-edges-by-language.md`: the order and the limits.

## 3. Verification

- [ ] 3.1 Rerun the osh-core comparison with the built code, explain every lost link and changed target, and post it.
- [ ] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [ ] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration` on the package, once the coordinator
  says the machine is free.
- [ ] 3.4 File the issue D4 names, for the judge to place.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
