# Java same-package lookup across source roots: tasks

## 0. Approval


## 1. Tests in `source/ast/java`, each fixture compiled with javac 21 per source set and checked with javap

- [x] 1.1 Links, exact edge sets: a test's static call and typed receiver into `main` (the issue's `ModuleUtils.expand`,
  `ConfigValidator`); a `testFixtures` subclass of a `main` class and its inherited call; a test through a
  `testFixtures` type to a `main` method; a Maven module's test against its own `a.Repo` when another module declares
  one; nested modules (`lib/ogc` and `lib/ogc/swe`, each declaring `n.Codec`).
- [x] 1.2 Guards, no wrong edge: a test class shadowing a `main` class binds the test's; `main` with a wildcard import
  never binds a test-only class of that name; one name in `main` and `testFixtures`; an `integrationTest` caller; a
  generated source outside the layout and a test calling it; a test subclass whose same-arity overload of an inherited
  package-private method stays unlinked (`origin/main` links it wrongly to the child).
  The judge's `Screen` (test root, `extends ext.Framework`, outside the tree with a public nested `Listener` declaring
  `changed()`) beside `app.Listener` in `main`: no parent edge for `static class K implements Listener` and no call
  edge for `go(Listener l) { l.changed(); }`; a proved same-type call in `Screen` keeps its link; and a control
  without `Framework` links both to `main`'s `Listener`.

## 2. Implementation

- [x] 2.1 `packageFile` behind `resolveJavaTypeIn`: own directory, then the referrer's own module's visible roots
  (bounded probes under its module path, nested modules included). For a bare name: accept a new cross-root package
  match only when the written occurrence excludes a nearer binding. Use existing scope, shadow and unread-ancestor
  evidence. Carry the complete binding through enclosing scopes (`resolveClass`/`bareClass` today drop the withheld
  bit). On doubt withhold the new match, with no edge, marker, retry or signature proof. Preserve existing direct and
  same-type links. The guard applies only to the new fallback; doubt also reaches `dottedOuter`, `provenName` and
  `isJavaLangType`. No other lookup.
- [x] 2.2 This delta; `docs/design/code-edges-by-language.md` limit line; `ROADMAP.md` line, if either names the limit.

## 3. Verification

- [x] 3.1 Rerun the osh-core `235c0ea` comparison against `origin/main` with the built code and post it, inspecting
  every lost and retargeted edge and every gain not a direct same-package use, and sampling the direct ones.
- [x] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [x] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`.

## 5. Review round 1 (REQUEST CHANGES at 42aac46)

- [x] 5.1 The one member-type lookup (`memberTypeOwner`, feeding `bareClass`, `dottedOuter`, `provenName` and
  `scopedTypeID`) decides a package-private member type's inheritance by declared package, not directory, and
  withholds it when an ancestor read on the way is outside that package, before any fallback. Fields are unchanged.
- [x] 5.2 A doubt about a dotted outer the tree declares (two visible roots, another set, an ambiguous in-tree import,
  an unproved member path, or an in-tree ancestor whose binding is withheld) carries no `external:` marker, so neither
  `parentIDs` nor `callTargetID` emits one; doubt about a nearer binding outside the index keeps its marker.
- [x] 5.3 The reviewer's `Screen extends Base` (parent, receiver, `Listener.Ev`, `SChild.take` signature) and
  two-root `Options.Builder` (parent and call), the `integrationTest` variant, the no-nested and unique-`Options`
  controls, a path through package `q` (withheld), the retained same-type call; raw `Extends`/`Calls` assertions;
  javac-compiled, javap-checked; mutation; osh-core rerun; lint, verify, race.

## 6. Review round 2 (REQUEST CHANGES at f743409)

- [x] 6.1 A package-private member type reaches a type only along its superclass chain, while every class on the way
  is in its declared package (`superclassChain`, `inherited`); interfaces beside the chain play no part. Replaces
  round 1's level-wide package flag. A superclass path that leaves the package does not inherit it, so the name binds
  as Java binds it (javap).
- [x] 6.2 `unreadAncestorIn` walks the whole bounded ancestor set and an in-tree withheld ancestor wins at any order or
  depth; with only an ancestor outside the index, `dottedOuter` also consults its file-level step, whose in-tree doubt
  wins too. A doubt from outside the index alone keeps #831's marker.
- [x] 6.3 Permutations, javac-compiled and javap-checked, raw `Extends`/`Implements`/`Calls`: superclass depth 1 and 2,
  a foreign interface on the class and on an intermediate, both interface orders, with and without the interface, a
  path leaving the package, in main and in test; the marker cases in both orders, at depth 2, a file-level doubt, a
  nested parent, an in-tree withheld sibling beside a proved outer in both orders, and the #831 control; mutation;
  osh-core rerun; lint, verify, race.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
