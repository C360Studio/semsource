# Java imported member type: tasks

## 0. Approval


## 1. Tests in `source/ast/java`, each fixture compiled with javac 21 and checked with javap

- [x] 1.1 Links, exact edge sets: the issue's `Subscriber extends Listener` (`import lib.Events.Listener`) with its call
  to `changed`, beside an `app.Listener` namesake; class `extends` and `implements` through the same import; a static
  import of the member type; a deeper member (`import lib.A.B.C`); a generic outer; a receiver, field, local and
  construction typed by the imported name; a nested name written through it (`Listener.Sub`); a member import from a
  sibling source root; `import lib.Response.Error` with `class Failure extends Error` and its inherited call to
  `report`, beside a class extending plain `java.lang.Error` as the control.
- [x] 1.2 Guards, no wrong edge: an enclosing type's own or inherited member type of the same name; an enclosing type
  extending an unread type; a method type variable and a local type of that name; an on-demand import of the outer's
  members; a same-named type in the package with no import; a static import naming a field, not a type; an import
  whose member is inherited only from outside the tree (no edge, no marker); an import leaving the tree (keeps its
  marker).
- [x] 1.3 Override comparison: a bare parameter type imported as a nested type matches the outer's own spelling
  (#828's member-import case); `lib.Bus.Event` is unchanged.

## 2. Implementation

- [x] 2.1 For an explicit nested-type import, apply the shared occurrence binding before builtin classification in both
  `parentIDs` and the class resolver. An uncertain binding gives no edge. Preserve builtin behavior for other names.
- [x] 2.2 This delta; `docs/design/code-edges-by-language.md` limit line; `ROADMAP.md` line.

## 3. Verification

- [x] 3.1 Rerun the osh-core comparison against `origin/main` with the built code and post it: the four parent links,
  and every gained, lost or retargeted call inspected for a wrong link; signature IDs of no entity reported apart.
- [x] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [x] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`.

## 5. Review round 1 (REQUEST CHANGES at c016b3b)

- [x] 5.1 A static call's bare receiver binds through `resolveWritten` with the body's shadows, as typed receivers and
  constructions do (`callTargetID`).
- [x] 5.2 `paramType`: an imported nested type, alone or as the first segment, whose occurrence binding is withheld
  stays unknown in `compare`, before any binding, spelling, package, wildcard or `java.lang` reading.
- [x] 5.3 The reviewer's `Use` (normal, local, generic), `Parent`/`Child` `Event`, `PM`/`CM` `Model.Result` and
  `PE`/`CE` `Error`, plus `GParent`/`GChild` (substituted signature), with `Port2` and same-type `Solo` controls;
  javac-compiled, javap-checked; mutation; osh-core rerun; `task lint`, `task verify`, race run.

## 6. Review round 2 (REQUEST CHANGES at fe66c6e)

- [x] 6.1 `paramType`: a dotted type whose first segment binds in-tree walks every later segment by the strict member
  walk (`memberTypePath`), inherited members included; a segment it cannot prove leaves the type unknown, before any
  spelling, package or wildcard reading. This covers an imported nested or top-level outer alike.
- [x] 6.2 The reviewer's Input/Output `Model.Result` negative (`RChild`) and its `@Override` control (`RSame`), with the
  deeper (`Model.Mid.Result`), generic-outer (`GModel.Result`), unread-ancestor (`XModel.Result`) and top-level outer
  (`ta.Model`/`tb.Model`) variants; javac-compiled, javap-checked; mutation; osh-core rerun; lint, verify, race.

## 7. Review round 3 (REQUEST CHANGES at e9039f0; the judge's ruling)

- [x] 7.1 `paramType` compares the whole type's binding from the shared occurrence resolver (`bindingOf`), carried with
  its proof from the point of lookup (`typeBinding.withheld`); the signature-only first-segment probe, bare retry and
  second suffix walk are cut. `dottedBinding` tells a proved outside name from the marker it echoes on doubt.
- [x] 7.2 The judge's `Shell` negatives (explicit import and same-package `Model` beside `ext.Framework`) and their
  `@Override` `Direct` controls, a type-variable qualifier (`tv`), and an outer imported from outside the tree (`em`);
  javac-compiled, javap-checked; mutation; osh-core rerun; `task lint`, `task verify`, race run.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
