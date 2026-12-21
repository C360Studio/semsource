# Java nested full name: tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests in `source/ast/java`, each fixture compiled with javac 21 and checked with javap

- [ ] 1.1 Links, exact edge sets: the issue's `Stream extends Bus` with `put(lib.Bus.Event)` and `forward`; the same
  through a class implementing `Bus`; the short spelling in the child against the full name in the parent; a full
  name through an inherited member type; a generic outer (`lib.Box<String>.In`); a parent and a receiver written by
  the full name; `import lib.Events.Event` against `lib.Events.Event`; `import lib.Events` with `Events.Event` against
  the full name.
- [ ] 1.2 Guards, no wrong edge: two outers each declaring `Event` (`lib.A.Event` against `lib.B.Event`); an enclosing
  type extending an unread type; a method type variable and a local type named like the first segment; a member the
  in-tree outer does not declare (no edge, no marker); a full name leaving the tree (keeps its marker); a method of the
  same name but a distinct parameter type stays an overload.

## 2. Implementation

- [ ] 2.1 `dottedBinding`: after the exact probe, a first segment that binds no type proves the full name through
  `importedType` (prefix of two segments or more) and `memberTypePath`; unproved is withheld. No other lookup.
- [ ] 2.2 This delta; `docs/design/code-edges-by-language.md` limit line; `ROADMAP.md` line; tests that pinned the old
  limit (`Full`, `Stream.fw`) updated.

## 3. Verification

- [ ] 3.1 Rerun the osh-core `235c0ea` comparison against `origin/main` with the built code and post it, inspecting
  every gained, lost or retargeted edge for a wrong link.
- [ ] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [ ] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
