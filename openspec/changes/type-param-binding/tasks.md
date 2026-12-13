# Code graph: bind type parameters and Go receivers correctly, then walk receivers and signatures — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 Per parser, one table test over the spec delta's three scenarios, expected IDs written as literals:
  Go (`source/ast/golang`), Java (`source/ast/java`), TypeScript (`source/ast/ts`), Python (`source/ast/python`).
  Each pairs every binder kind (function, receiver or method, enclosing generic type or class, Java constructor,
  TypeScript arrow function and interface, nested class inside a generic class) with a genuine use of the name.
  Python also: `T = TypeVar("T")`, `def identity(x: T) -> T`, `class T`, `def real(x: T) -> T` in one file:
  `identity` has no edge to `T`, `real` has both to the class.
- [x] 1.2 Guard: composite forms (`[]T`, `*T`, `List<T>`, `T[]`, `list[T]`) of a bound name give no edge; a bound
  (`[T Stringer]`, `<T extends Base>`) keeps whatever edge it has on main.

## 2. Fix

- [x] 2.1 Go: collect type-parameter names from `fn.Type.TypeParams`, the receiver's index expression and
  `ts.TypeParams`; skip a field, parameter, result or alias whose base name is one of them
  (`source/ast/golang/parser.go` `extractFunction`/`extractTypeSpec`).
- [x] 2.2 Java, TypeScript, Python: check binders at the declaration and enclosing scopes, using Java's existing
  `typeVarBounds` and class context, and syntax ancestors where available in TypeScript and Python; a bound name's
  `typeRefID` / `typeNameToEntityID` use gives no edge.
- [x] 2.3 Python: in the existing source-order walk and assignment extraction, a module-level `T = TypeVar(...)`
  (`TypeVar` from `typing`, or `typing.TypeVar`) suppresses signature edges to `T` until a later `class T`.

## 3. Verify and land

- [x] 3.1 `task lint` (exit code), `go test ./source/ast/... ./processor/ast-source/...`, `task verify`.
- [x] 3.2 `ateam mutate` on each changed parser file: report detection and survivors.
- [x] 3.3 Post on #674 that beta.18 needs the beta.13 procedure (remove only `nats-data`, retained sources kept in
  the mounted config, saved handles re-resolved) for this fix to clear stored edges, and the mini moves that way.
## 4. Go local-type binding (D1, D2)

- [ ] 4.1 Repro (fails on main): a `ParseDirectory` table test over the round-2 fixture (`fix.go`, external
  `fix_test.go`, `impl_darwin.go`, `impl_linux.go`) plus `types_linux.go`, an ordinary sibling and an
  unconstrained `common.go`, per the code-reference-resolution scenarios; expected IDs from each definition's own
  emitted entity; receivers, parameters, results and fields all checked.
- [ ] 4.2 `localTypeTarget` in `source/ast/golang`: same file first; else the package's own compiled declarations
  whose constraint key (new beside `buildConstrained`) is empty or equal to the referring file's, used only when
  the referring file's package clause matches and exactly one remains; else `""`. Callers append no edge for `""`.
- [ ] 4.3 Count check, no stack: rerun #691's per-language table (comment 7671449094) with these parsers and post
  it on the PR.

## 4b. Java and Python shadowing (D6, D7)

- [ ] 4b.1 Repro (fails on main): Java `Server.Config` and `Base.Node` fixtures and Python `base.py`/`adapter.py`,
  `Other = int` and class-body `Config` fixtures, per the code-reference-resolution scenarios, through parsed IDs;
  both the right and the wrong seed checked, and the Python base edge kept.
- [ ] 4b.2 Java: in `typeRefID`'s callers, after `typeVarsAt`, walk the scope chain outward through `selfByScope`
  (and each level's same-file `supers`) before `localKinds`; build the scoped ID as the definition does. Mark the
  cross-file supertype limit `// shortcut:`.
- [ ] 4b.3 Python: the source-order walk records each module name's latest binding (import, local class, other)
  after each top-level statement, a class after its extraction; bare-name lookup consults it before the file-wide
  import map; a method's names bound in enclosing class bodies give no edge. The TypeVar tracking folds into it.

## 5. Lens and note (D3, D4, D5), reused from PR #691 `e0a951a` (63e8078 holds only receiver)

- [ ] 5.1 Repro: `TestCodeLens_ImpactWalksSignatureAndReceiverEdges` (engine closure and relations) and
  `signature_dependents_test.go` (parser to `listDependents`) from `e0a951a`, extended with the type-parameter,
  build-variant, Java nested and Python adapter scenarios (right and wrong seeds); the note test asserts D4.
- [ ] 5.2 Add the three edge specs to `source/fusion/lens/code/code.go` and D4's `goTypeUseNote`.
- [ ] 5.3 K1 parser-side: semsource's `ManifestPayload` gains `returned_by` `Component.marshalManifest` through
  `listDependents` over the parsed tree at the inventory pin.
- [ ] 5.4 Post on #674 that the beta.18 reset also clears old receiver and signature triples (adds to comment
  7676565739).
- [ ] 5.5 `ateam mutate` on `localTypeTarget`, the constraint key, the Java scope walk, the Python bindings and each
  edge spec; `task lint`, `task verify`,
  `go test -race -tags=integration ./processor/code-context/... ./source/fusion/...`.

## 6. Land

- [ ] 3.4 Archive this change after the approving review record.
