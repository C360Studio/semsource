# Java generic overrides: tasks

## 0. Approval


## 1. Tests in `source/ast/java`, each fixture compiled with javac

- [x] 1.1 Links through an override of a generic parent's method: interface and class parents, a two-level interface
  chain, a superclass chain through a child's own variable past a private intermediate method, a private nested class,
  nested generics, a wildcard inside a parameter type, arrays and varargs of `T`, an array argument, a bounded variable,
  an enclosing type's variable, a method's own type parameter, a start type's own bound (`OgcPropertyImpl<T extends
  Serializable>`). Exact edge sets. Premise: `methodCandidates`, `paramTypes` (`calls.go`).
- [x] 1.2 Guards, no link: a raw supertype and a raw intermediate; a same-arity overload beside an inherited generic
  method (class and interface); an argument naming another package's namesake; a method-level generic beside a
  concrete one; two same-arity methods where one is the child's own generic. Beside the nested and bounded positives
  of 1.1, the judge's three equal-erasure overloads: `Batch extends Repo<List<String>>` declaring
  `save(List<Integer>)`; `Split<A extends Number, B extends Number> extends Repo<A>` declaring `save(B)`; `Store<T>`
  declaring `save(T, Class<?>)` and `Users extends Store<User>` declaring `<U extends User> void save(U x, Class<U>
  type)`. Each gives no link.

## 2. Implementation

- [x] 2.1 Record each supertype's type arguments and each type's own parameters; carry bindings on the ancestor walk.
- [x] 2.2 Record which parameters are an enclosing type variable; substitute bound arguments before comparing.
- [x] 2.3 Spec scenario update (this delta); `docs/design/code-edges-by-language.md` limit line; `ROADMAP.md` line.

## 3. Verification

- [x] 3.1 Rerun the osh-core comparison with the built code and post it. It must recover all four links #813 gave up
  (`IDataStreamStore.add`, `ICommandStreamStore.add`, two `AbstractModule.init`), and every gained, lost or retargeted
  link is inspected for a wrong link.
- [x] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [x] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`.

## 5. Review round 1 (REQUEST CHANGES at 48b5d6e)

- [x] 5.1 "Same" needs proof on a substituted signature; anything else keeps both: names proved only with no possible
  member-type (unread supertypes included, JDK member types listed), file, import, package or java.lang shadowing;
  type arguments proved name by name; a qualifying type with arguments and a generic child method prove nothing.
- [x] 5.2 The four review cases as tests on class and interface paths (`TestGenericOverrideNeedsProof`), plus guards for
  the JDK table, a package namesake, a full name and positive member and file types; every fixture compiled with javac.
- [x] 5.3 Mutation on the new branches; osh-core rerun accounting for every change; `task lint`, `task verify`, race run.
- [x] 5.4 The spec delta's trailing blank line is dropped in the archive commit: editing it now invalidates the judged
  digest sha256:30a742ef58c5.

## 6. Review round 2 (REQUEST CHANGES at 51a185b)

- [x] 6.1 One answer for a type name on a substituted signature (`erasedMatch`: proved same, proved distinct, unknown).
  A type variable's bound resolves in its declaring header, also through an enclosing or forwarded variable, or is
  unproved; type-argument names are read by syntax node kind and any other leaf is unproved; dotted names prove only
  as a full name in the tree; java.lang is assumed only when no file of the package in any indexed source root declares
  the name, and a failed read, an unread file or a package not mirroring its directory is unknown.
- [x] 6.2 `TestGenericOverrideProofScopes` in a Maven layout: the three review shapes on class and interface chains, plus
  enclosing, forwarded and later-variable bounds, a non-ASCII parameter type, a non-mirroring package, and two positive
  controls (an erasure override, a java.lang match in the test root); javac-compiled and javap-checked.
- [x] 6.3 Mutation on the new branches; osh-core rerun; `task lint`, `task verify`, race run.

## 7. Review round 3 (REQUEST CHANGES at cf7470f; judge's ruling, review-rounds-continue: 3)

- [x] 7.1 The judge's replacement: a name proves its type only from a binding established at the occurrence, or by the
  same spelling where lookup is demonstrably equivalent (one file, no member-type or type-parameter shadowing);
  `packageMayDeclare`, its memo and the source-root discovery are deleted, and no java.lang identity is assumed across
  files; a bound proves its erasure only as a direct concrete bound in its declaring header, and a variable or
  annotated bound is unknown, with no scope chased through earlier, enclosing or later variables.
- [x] 7.2 Both reported negatives (a nested Maven module; an annotated forwarded bound) on class and interface paths
  where Java allows, javac-compiled and javap-checked; earlier regressions and the Warn and Plain controls kept.
- [x] 7.3 Mutation on the new branches; osh-core rerun against b8547c7 with every change inspected; `task lint`,
  `task verify`, race run.

## 4. Archive

- [x] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
