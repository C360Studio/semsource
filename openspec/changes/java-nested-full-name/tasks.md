# Java nested full name: tasks

## 0. Approval


## 1. Tests in `source/ast/java`, each fixture compiled with javac 21 and checked with javap

- [x] 1.1 Links, exact edge sets: the issue's `Stream extends Bus` with `put(lib.Bus.Event)` and `forward`; the same
  through a class implementing `Bus`; the short spelling in the child against the full name in the parent; a full
  name through an inherited member type; a generic outer (`lib.Box<String>.In`); a parent and a receiver written by
  the full name; `import lib.Events.Event` against `lib.Events.Event`; `import lib.Events` with `Events.Event` against
  the full name.
- [x] 1.2 Guards, no wrong edge: two outers each declaring `Event` (`lib.A.Event` against `lib.B.Event`); an enclosing
  type extending an unread type; a method type variable and a local type named like the first segment; a member the
  in-tree outer does not declare (no edge, no marker); a full name leaving the tree (keeps its marker); a method of the
  same name but a distinct parameter type stays an overload.

## 2. Implementation

- [x] 2.1 `dottedBinding`: after the exact probe, a first segment that binds no type proves the full name through
  `importedType` (prefix of two segments or more) and `memberTypePath`; unproved is withheld. No other lookup.
- [x] 2.2 This delta; `docs/design/code-edges-by-language.md` limit line; `ROADMAP.md` line; tests that pinned the old
  limit (`Full`, `Stream.fw`) updated.

## 3. Verification

- [x] 3.1 Rerun the osh-core `235c0ea` comparison against `origin/main` with the built code and post it, inspecting
  every gained, lost or retargeted edge for a wrong link.
- [x] 3.2 `scripts/ateam mutate` on the changed lines: no unexplained survivor.
- [x] 3.3 `task lint` (exit code), `task verify`, `go test -race -tags=integration ./source/ast/java/`.

## 5. Review round 1 (REQUEST CHANGES at f355f80)

- [x] 5.1 The adapted comparison of a substituted signature (`overrides` -> `erasedMatch` -> `provenType` ->
  `provenName`) reads the shared occurrence binding for a dotted name and for a name a single-type import binds
  (`boundKey`): an in-tree type is its `classKey`, a type proved outside the tree its full name, withheld or unbound
  proves nothing. No second prefix walk; #830's rules for other simple names, bounds and type arguments are unchanged.
- [x] 5.2 The reviewer's `Bus<T>`/`Stream`, `Base<T>`/`Sink` and `Relay implements Port<Event>` with interface (`FStream`,
  `IRelay`) and full-argument (`Relay2`) variants and an outside type (`MapSink`); distinct-owner (`Mixed`) and
  unread-ancestor (`Shell`, `IShell`) negatives; javac-compiled, javap-checked; mutation; osh-core rerun; lint, verify,
  race.

## 6. Review round 2 (REQUEST CHANGES at e8ba36f)

- [x] 6.1 The shared occurrence binding (`bindWritten`) binds a single-type import of a top-level type named like a
  `java.lang` one (`import api.Error`) before builtin classification, by `dottedOuter`'s occurrence rule (nearer
  member types and type variables first, doubt withholds), in or outside the tree; `parentIDs` skips `builtin:` for it.
  An explicit `import java.lang.Error` stays builtin. No signature-only retry; an unresolved name is never read as
  `java.lang`.
- [x] 6.2 The reviewer's `ErrorHandler`, `IErrorHandler`, `ErrorBase` and `ListHandler` (`Handler<List<Error>>`), plus
  `api.String` and `api.Exception`; nested (`api.Response.Error`) and non-builtin (`api.Record`) controls;
  distinct-owner (`LangVsApi`, `OtherVsApi`), unread-ancestor (`ShellHandler`, `PShell`/`CShell`) negatives; #830's
  cross-file `Reporter` and same-file `Warn`; parents (`Failure`, `ExtFailure`, `LangFailure`, `LangImport`);
  javac-compiled, javap-checked; mutation; osh-core rerun with each change read; lint, verify, race.

## 7. Review round 3 (REQUEST CHANGES at 48ca354; the judge's ruling)

- [x] 7.1 Resolve the type where it is written. Any explicit single-type import of a builtin-named type that wins
  lookup proves the in-tree `classKey` or the canonical name outside the tree, `java.lang` included; a nearer
  declaration wins; withheld carries through. `importHidesBuiltin` gates only `parentIDs`' `builtin:` rendering, never
  `bindWritten`. One lookup for ordinary and substituted comparison.
- [x] 7.2 The reviewer's `FlagHandler` (class), `IFlagHandler` (interface), `FlagSub` (superclass) and
  `ListFlagHandler` (`Handler<List<Boolean>>`) with `model.Boolean` beside them; no-import (`NoImportHandler`),
  distinct-owner (`MixHandler`, `MixImport`) and unread-ancestor (`ShellFlag`) controls; `LangImport` marker kept;
  javac-compiled, javap-checked; mutation; osh-core rerun; lint, verify, race.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.

This change touches no gate file.
