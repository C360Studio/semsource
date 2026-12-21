# Java imported member type: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests in `source/ast/java`, each fixture compiled with javac 21 and checked with javap

- [ ] 1.1 Links, exact edge sets: the issue's `Subscriber extends Listener` (`import lib.Events.Listener`) with its call
  to `changed`, beside an `app.Listener` namesake; class `extends` and `implements` through the same import; a static
  import of the member type; a deeper member (`import lib.A.B.C`); a generic outer; a receiver, field, local and
  construction typed by the imported name; a nested name written through it (`Listener.Sub`); a member import from a
  sibling source root; `import lib.Response.Error` with `class Failure extends Error` and its inherited call to
  `report`, beside a class extending plain `java.lang.Error` as the control.
- [ ] 1.2 Guards, no wrong edge: an enclosing type's own or inherited member type of the same name; an enclosing type
  extending an unread type; a method type variable and a local type of that name; an on-demand import of the outer's
  members; a same-named type in the package with no import; a static import naming a field, not a type; an import
  whose member is inherited only from outside the tree (no edge, no marker); an import leaving the tree (keeps its
  marker).
- [ ] 1.3 Override comparison: a bare parameter type imported as a nested type matches the outer's own spelling
  (#828's member-import case); `lib.Bus.Event` is unchanged.

## 2. Implementation

- [ ] 2.1 For an explicit nested-type import, apply the shared occurrence binding before builtin classification in both
  `parentIDs` and the class resolver. An uncertain binding gives no edge. Preserve builtin behavior for other names.
- [ ] 2.2 This delta; `docs/design/code-edges-by-language.md` limit line; `ROADMAP.md` line.

## 3. Verification

- [ ] 3.1 Rerun the osh-core comparison against `origin/main` with the built code and post it: the four parent links,
  and every gained, lost or retargeted call inspected for a wrong link; signature IDs of no entity reported apart.
- [ ] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [ ] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
