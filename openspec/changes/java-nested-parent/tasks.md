# Java nested parent: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests in `source/ast/java`, each fixture compiled with javac

- [ ] 1.1 Links, exact edge sets: `extends Outer.Inner` and `implements Outer.Inner` in the same file, across files in
  one package and across packages; an imported outer over a same-package namesake; a generic outer (`G<String>.In`)
  and a generic nested type; deeper nesting (`A.B.C`); a member type inherited from the outer's superclass; an
  interface extending `Outer.Inner`; over a same-named top-level type. Premise: `resolveClassUncached` (`calls.go`).
- [ ] 1.2 Guards: one match beside an unread JDK ancestor links; a match only past one gives no link (kills the lenient
  lookup); an in-tree `JdkMap.Entry` (member inherited from `java.util`) gives no edge and no marker, while an external
  `Map.Entry` keeps `external:Map.Entry`; a full name through a nested type keeps its marker. Judge's negatives,
  javac-compiled with the dependency outside the tree and checked with javap: `Screen extends lib.Framework` with
  `Custom extends Options.Builder` and `go(Options.Builder b) { b.run(); }`, beside an in-tree `app/Options.Builder`,
  give no parent or call edge; `Use<T extends Base>` with `go(T.Inner x) { x.m(); }` beside a top-level `T.Inner` gives
  no call edge. Positive control: the same `Custom` and `go` in a `Direct` with no such ancestor link to
  `app/Options.Builder` and its `run`.
- [ ] 1.3 Calls: through a field, a local and a `new` written `Outer.Inner`, through `A.B.C`, and bare calls in a
  subclass of one to the parent's method.

## 2. Implementation

- [ ] 2.1 The dotted branch of `resolveClassUncached` binds the first type at the written occurrence from existing
  scope, member and unread-ancestor evidence (`calls.go`), stops with no edge when a nearer binding cannot be excluded
  (never a package retry), keeps exact package lookup for full names, then walks members strictly. No new discovery,
  bound chasing, parallel index or marker qualification.
- [ ] 2.2 Spec scenario update (this delta); `docs/design/code-edges-by-language.md` limit line; `ROADMAP.md` line.

## 3. Verification

- [ ] 3.1 Rerun the osh-core comparison against `origin/main` with the built code and post it: the six parent links,
  and every gained, lost or retargeted call inspected for a wrong link. Report the ownerless signature IDs separately
  and verify none resolves to a wrong entity.
- [ ] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [ ] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
