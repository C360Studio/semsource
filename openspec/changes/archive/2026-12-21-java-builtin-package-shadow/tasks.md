# Java names spelled like java.lang types bind through the shared binding: tasks

## 0. Approval


## 1. Tests in `source/ast/java`, each fixture compiled with javac 21 per source set and checked with javap

- [x] 1.1 Links, exact edge sets: same-package `Error`, `String`, `Record` overrides in `main` (`SubBase`); a `Boolean`
  receiver (an interface) and an `Error` receiver and construction (concrete) of the package's types (`Use`); a parent
  `extends Error` binding the package's `Error` with no `builtin:` marker, and a control keeping `builtin:Error`; an
  explicit `import java.lang.Boolean` override of a `java.lang`-typed parent (`Flags2`); a `test` subclass over `main`'s
  `model.Error` (`BaseTest`); `main`'s `Integer` beside a test-only `app.Integer` (`SubCounter`); `Hub`'s unique call;
  #830's `Warn`; the judge's `Screen` without `Framework`, linking `e.report()` to `app.Error.report`; a proved
  same-type call in `Screen`.
- [x] 1.2 Guards, no wrong edge: the issue's `Child`; `Error`/`String` in `model` and `Object` in `obj` against their
  `java.lang` namesakes from another package (`Logger`, `Keeper`), with `Record` as control; an explicit
  `java.lang.Boolean` import beside the package's `Boolean` (`Flags`); a nested `Error` (`Nest`); an unread ancestor
  supplying `Error` on a miss (`Screen.Kid`) and over a same-directory `app/Error.java` (`Screen.go(Error e) {
  e.report(); }`, javac calls `Framework.Error.report`); a class type variable `Error` (`Box`); `Hub2` with `core` at
  `core/` and at `services/billing/core/`; an explicit `java.lang.Error` against a bare `Error` in another package
  (`couldOnlyBe` proves nothing), in ordinary and adapted comparisons and type arguments; the judge's split-package
  exception hierarchy (core `model.Exception extends java.lang.Exception` with a public nested `Error` declaring
  `report()`; other `model.Error` with `report()` and `model.ServiceException extends Exception` whose `go(Error e) {
  e.report(); }` javac sends to `model/Exception$Error.report`): no edge to `model.Error.report`, with a control
  extending `java.lang.Exception` that links to `model.Error.report` and a proved same-type call surviving both. Each
  wrong edge reproduced on `origin/main` or the first design first.
- [x] 1.3 Existing expectations that change, each read against Java: `type_scope_test` (the package's `Error` and an
  enclosing member `Exception` are read; `Merge` keeps its link: `Source` is not a builtin spelling, and task 2.1 leaves
  those lookups as they were); the #835 `rv7` control moves its unread ancestor from `Serializable` (now listed) to
  `java.util.RandomAccess`; cross-package overrides of bare built-in parameters that now give no link (decision 2):
  `Via.note`, `arr/Same.go`, a record's own bare `equals(Object)` (`Point`), and `Flags2`. Record and enum implicit
  members take `java.lang` types written in full, so a qualified `equals(java.lang.Object)` (`Full`) keeps its link.

## 2. Implementation

- [x] 2.1 `bindWritten`: a capitalized built-in name binds through the shared lookup. At each scope accept a proved
  nearer binding first; for a builtin spelling, withhold a farther match whenever a nearer type variable or unread
  ancestor could supply the name, including in the same directory (existing scope checks: `memberTypeOwner`,
  `nearerMayBind`); carry that result through every consumer without retry. Use `packageFile` for positive package
  matches under #835; remove the cross-module FQN probe and `provesJavaLang`'s inference from a miss. Only a winning
  explicit import or qualified binding establishes `java.lang` identity; an unresolved bare spelling does not across
  lookup contexts; equality holds where lookup is demonstrably equivalent after excluding nearer shadows (#830's
  `Warn`); doubt keeps both candidates. `paramType` (ordinary, adapted, type arguments) and `couldOnlyBe` never recover
  discarded proof. Keep the unresolved builtin parent marker for display only. When resolving a builtin spelling, an
  unresolved bare ancestor remains unread even if its spelling is on the builtin list. Only a proved ancestor can
  exclude a nearer member. Apply this in both member lookup and `nearerMayBind`. Preserve existing behavior for
  unrelated non-builtin lookups. `importHidesBuiltin` goes; `bindingOf` withholds a binding that needs itself;
  `jdkMemberTypes` gains the seven listed JDK interfaces. #835's lookup stays bounded and order-independent.
- [x] 2.2 This delta; `docs/design/code-edges-by-language.md` and `ROADMAP.md` lines, if either names the limit.

## 3. Verification

- [x] 3.1 Rerun the osh-core `235c0ea` comparison against `origin/main` with the built code and post it, inspecting
  every gained, lost and retargeted edge against source, and reporting the same-type links decision 2 withholds.
- [x] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [x] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`.

## 5. Review round 1 (REQUEST CHANGES at cd1d312)

- [x] 5.1 Two misses of a builtin spelling compare equal only with the same package, wildcard imports and source root
  (`paramType.root`); `couldOnlyBe` proves nothing for a builtin spelling (no `java.lang`, package or wildcard proof).
  Fixtures: the reviewer's `lib.*` wildcard `Kid` and three-module `tri` `Child` (no edge), `Kid2` (one root, links),
  with `SubCounter`, `Warn` and the same-type controls kept.
- [x] 5.2 A parameter typed by a type variable compares by its bound where written, the overload key unchanged: an
  implicit bound is `java.lang.Object` (`boundText`, `implicitBounds`), a class variable's written bound binds in its
  header (`boundScope`), a method variable's in its class, and a bound of unknown scope (an enclosing type's variable,
  a bound that is a variable or annotated) is withheld, in ordinary (`paramTypes`) and adapted (`boundArg`)
  comparison. Fixtures: the reviewer's generic method, raw generic class, `Forward<T>` and `Base<T extends Error>`
  (no edge), each beside a linking override; `Holder`/`HChild`/`HChild2` (a method bound read in its class); `FB`,
  `EB` and `Fwd` (forwarded bounds, no link); #830's `ErasedBox` keeps its link with `java.lang.Object` written in
  full, and a bare-`Object` `BareBox` gives none (decision 2).
- [x] 5.3 javac 21 and javap for every new fixture; mutation on the new lines; osh-core rerun; lint, verify, race.

## 4. Archive

- [x] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
