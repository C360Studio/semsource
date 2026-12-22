# Java same-package lookup across source roots: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests in `source/ast/java`, each fixture compiled with javac 21 per source set and checked with javap

- [ ] 1.1 Links, exact edge sets: a test's static call and typed receiver into `main` (the issue's `ModuleUtils.expand`,
  `ConfigValidator`); a `testFixtures` subclass of a `main` class and its inherited call; a test through a
  `testFixtures` type to a `main` method; a Maven module's test against its own `a.Repo` when another module declares
  one; nested modules (`lib/ogc` and `lib/ogc/swe`, each declaring `n.Codec`).
- [ ] 1.2 Guards, no wrong edge: a test class shadowing a `main` class binds the test's; `main` with a wildcard import
  never binds a test-only class of that name; one name in `main` and `testFixtures`; an `integrationTest` caller; a
  generated source outside the layout and a test calling it; a test subclass whose same-arity overload of an inherited
  package-private method stays unlinked (`origin/main` links it wrongly to the child).
  The judge's `Screen` (test root, `extends ext.Framework`, outside the tree with a public nested `Listener` declaring
  `changed()`) beside `app.Listener` in `main`: no parent edge for `static class K implements Listener` and no call
  edge for `go(Listener l) { l.changed(); }`; a proved same-type call in `Screen` keeps its link; and a control
  without `Framework` links both to `main`'s `Listener`.

## 2. Implementation

- [ ] 2.1 `packageFile` behind `resolveJavaTypeIn`: own directory, then the referrer's own module's visible roots
  (bounded probes under its module path, nested modules included). For a bare name: accept a new cross-root package
  match only when the written occurrence excludes a nearer binding. Use existing scope, shadow and unread-ancestor
  evidence. Carry the complete binding through enclosing scopes (`resolveClass`/`bareClass` today drop the withheld
  bit). On doubt withhold the new match, with no edge, marker, retry or signature proof. Preserve existing direct and
  same-type links. The guard applies only to the new fallback; doubt also reaches `dottedOuter`, `provenName` and
  `isJavaLangType`. No other lookup.
- [ ] 2.2 This delta; `docs/design/code-edges-by-language.md` limit line; `ROADMAP.md` line, if either names the limit.

## 3. Verification

- [ ] 3.1 Rerun the osh-core `235c0ea` comparison against `origin/main` with the built code and post it, inspecting
  every lost and retargeted edge and every gain not a direct same-package use, and sampling the direct ones.
- [ ] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [ ] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
