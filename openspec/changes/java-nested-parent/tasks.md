# Java nested parent: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests in `source/ast/java`, each fixture compiled with javac

- [ ] 1.1 Links, exact edge sets: `extends Outer.Inner` and `implements Outer.Inner` in the same file, across files in
  one package and across packages; an imported outer over a same-package namesake; a generic outer (`G<String>.In`)
  and a generic nested type; deeper nesting (`A.B.C`); a member type inherited from the outer's superclass; an
  interface extending `Outer.Inner`; over a same-named top-level type. Premise: `resolveClassUncached` (`calls.go`).
- [ ] 1.2 Guards: one match beside an unread JDK ancestor links; a match only past one gives no link (kills the lenient
  lookup); a member inherited from an unread JDK type gives no link; a full name through a nested type keeps its marker.
- [ ] 1.3 Calls: through a field, a local and a `new` written `Outer.Inner`, through `A.B.C`, and bare calls in a
  subclass of one to the parent's method.

## 2. Implementation

- [ ] 2.1 The dotted branch of `resolveClassUncached` binds the first segment as a type, then each member segment.
- [ ] 2.2 Spec scenario update (this delta); `docs/design/code-edges-by-language.md` limit line; `ROADMAP.md` line.

## 3. Verification

- [ ] 3.1 Rerun the osh-core comparison against `origin/main` with the built code and post it: the six parent links,
  and every gained, lost or retargeted call inspected for a wrong link.
- [ ] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [ ] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
