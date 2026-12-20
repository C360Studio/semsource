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
  interface one, is not inherited. Guard: two unrelated interfaces at one distance give no link. Guard (judge): `lib.Base`
  declares package-private `reset()`, `app.Mid extends lib.Base`, `app.Item extends Mid implements Resettable` with a
  default `reset()`; `x.reset()` on an `Item` links to `Resettable.reset`. Guard (judge): `Account extends User,
  Identified`, `User extends StringKeyed`, `StringKeyed` declares `String id()` and `Identified` `Object id()`; `a.id()`
  on an `Account` gives no link. Premise: `methodCandidates` (`calls.go`).
- [ ] 1.5 Generics: a call through an override of `Repo<T>.save(T)` gives no link (#824), and so does `save(Batch)` beside
  an inherited `save(T)`.

## 2. Implementation

- [ ] 2.1 One reader of the clause for `extractInterface` and the ancestor walk; `superInterfaces`, the `interfaces` flag
  and the `extends` field lookups go.
- [ ] 2.2 `hierarchyRefID` finds the type through `resolveClass`.
- [ ] 2.3 The ancestor order of D1.
- [ ] 2.4 `ROADMAP.md`: a line for the next release. `docs/design/code-edges-by-language.md`: the order and the limits.

## 3. Verification

- [ ] 3.1 Rerun the osh-core comparison with the built code, explain every lost link and changed target, and post it.
- [ ] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [ ] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration` on the package, once the coordinator
  says the machine is free.
- [x] 3.4 File the follow-ups, for judges to place: #824 (D2) and #825 (D4).

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
