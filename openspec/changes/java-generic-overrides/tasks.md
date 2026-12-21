# Java generic overrides: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests in `source/ast/java`, each fixture compiled with javac

- [ ] 1.1 Links through an override of a generic parent's method: interface and class parents, a two-level interface
  chain, a superclass chain through a child's own variable past a private intermediate method, a private nested class,
  nested generics, a wildcard inside a parameter type, arrays and varargs of `T`, an array argument, a bounded variable,
  an enclosing type's variable, a method's own type parameter, a start type's own bound (`OgcPropertyImpl<T extends
  Serializable>`). Exact edge sets. Premise: `methodCandidates`, `paramTypes` (`calls.go`).
- [ ] 1.2 Guards, no link: a raw supertype and a raw intermediate; a same-arity overload beside an inherited generic
  method (class and interface); an argument naming another package's namesake; a method-level generic beside a
  concrete one; two same-arity methods where one is the child's own generic. Beside the nested and bounded positives
  of 1.1, the judge's three equal-erasure overloads: `Batch extends Repo<List<String>>` declaring
  `save(List<Integer>)`; `Split<A extends Number, B extends Number> extends Repo<A>` declaring `save(B)`; `Store<T>`
  declaring `save(T, Class<?>)` and `Users extends Store<User>` declaring `<U extends User> void save(U x, Class<U>
  type)`. Each gives no link.

## 2. Implementation

- [ ] 2.1 Record each supertype's type arguments and each type's own parameters; carry bindings on the ancestor walk.
- [ ] 2.2 Record which parameters are an enclosing type variable; substitute bound arguments before comparing.
- [ ] 2.3 Spec scenario update (this delta); `docs/design/code-edges-by-language.md` limit line; `ROADMAP.md` line.

## 3. Verification

- [ ] 3.1 Rerun the osh-core comparison with the built code and post it. It must recover all four links #813 gave up
  (`IDataStreamStore.add`, `ICommandStreamStore.add`, two `AbstractModule.init`), and every gained, lost or retargeted
  link is inspected for a wrong link.
- [ ] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [ ] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
