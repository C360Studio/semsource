# Java names spelled like java.lang types bind through the shared binding: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests in `source/ast/java`, each fixture compiled with javac 21 per source set and checked with javap

- [ ] 1.1 Links, exact edge sets: same-package `Error`, `String`, `Record` overrides in `main` (`SubBase`); a `Boolean`
  receiver, an `Error` receiver and construction of the package's types (`Use`); a parent `extends Error` binding the
  package's `Error` with no `builtin:` marker, and a control keeping `builtin:Error`; an explicit `import java.lang.Boolean`
  override of a `java.lang`-typed parent (`Flags2`); a `test` subclass of a `main` class over `main`'s `model.Error`
  (`BaseTest`); `main`'s `Integer` beside a test-only `app.Integer` stays `java.lang` (`SubCounter`).
- [ ] 1.2 Guards, no wrong edge: the issue's `Child`; `Error`/`String` in `model` and `Object` in `obj` against their
  `java.lang` namesakes from another package (`Logger`, `Keeper`), with `Record` as control; an explicit
  `java.lang.Boolean` import beside the package's `Boolean` (`Flags`); a nested `Error` (`Nest`); an unread ancestor
  supplying `Error` (`Screen.Kid`); a class type variable named `Error` (`Box`); another module's same package
  (`Hub2`, and `Hub`'s only candidate keeps its link). Each wrong edge reproduced on `origin/main` first.
- [ ] 1.3 Existing expectations that change, each read against Java: `type_scope_test` (the package's `Error` and an
  enclosing member `Exception` are read; `Merge`'s `Comparable` under an unread ancestor is unproved, decision 1); the
  #835 `rv7` control moves its unread ancestor from `Serializable` (now listed) to `java.util.RandomAccess`.

## 2. Implementation

- [ ] 2.1 `bindWritten`: a capitalized built-in name binds through `bareClass`; with no match, `provesJavaLang` proves
  `java.lang.<name>` only when every nearer binding is excluded (enclosing members, type variables and unread
  ancestors via `nearerMayBind`; file; single-type import; `packageFile`; another module by `fqnToRelPath`), else
  withheld. Method shadows withhold. `paramType`, `isJavaLangType` and `parentIDs` read that proof; `importHidesBuiltin`
  goes; `bindingOf` withholds a binding that needs itself. `jdkMemberTypes` gains the seven listed JDK interfaces.
- [ ] 2.2 This delta; `docs/design/code-edges-by-language.md` and `ROADMAP.md` lines, if either names the limit.

## 3. Verification

- [ ] 3.1 Rerun the osh-core `235c0ea` comparison against `origin/main` with the built code and post it, inspecting
  every gained, lost and retargeted edge against source.
- [ ] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [ ] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
