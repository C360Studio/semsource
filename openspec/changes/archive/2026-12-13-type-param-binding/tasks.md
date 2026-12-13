# Type parameters (four languages) and Go receivers bind correctly; Go receivers and signatures walked — tasks

## 0. Approval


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

- [x] 4.1 Repro (fails on main): a `ParseDirectory` table test over the round-2 fixture (`fix.go`, external
  `fix_test.go`, `impl_darwin.go`, `impl_linux.go`) plus `types_linux.go`, an ordinary sibling and an
  unconstrained `common.go`, per the code-reference-resolution scenarios; expected IDs from each definition's own
  emitted entity; receivers, parameters, results and fields all checked.
- [x] 4.2 `localTypeTarget` in `source/ast/golang`: same file first; else the package's own compiled declarations
  whose constraint key (new beside `buildConstrained`) is empty or equal to the referring file's, used only when
  the referring file's package clause matches and exactly one remains; else `""`. Callers append no edge for `""`.
- [x] 4.3 Count check, no stack: rerun #691's Go rows (comment 7671449094) with the fixed parser and post them on
  the PR.

## 5. Lens, Go-only filter and note (D3, D4, D5), reused from PR #691 `e0a951a` (63e8078 holds only receiver)

- [x] 5.1 Repro: `TestCodeLens_ImpactWalksSignatureAndReceiverEdges` (engine closure and relations) and
  `signature_dependents_test.go` (parser to `listDependents`) from `e0a951a`, extended with the type-parameter
  and build-variant scenarios (both seeds) and a guard that Java, TypeScript and Python receiver, parameter and
  return edges give no entry through the engine facets or `listDependents`; graph requests (`want: ["graph"]`) on
  both ends of the Java `Server.copy` fixture, a Python and a TypeScript pair, and a Go positive control `F`/`T`,
  asserting other edges, evidence and `truncated` unchanged; the note test asserts D4.
- [x] 5.2 Add the three edge specs to `source/fusion/lens/code/code.go` and D4's `goTypeUseNote`; add
  `goSignatureClient` in `processor/code-context`, wrapping `c.graph` under the engine chain and `listDependents`,
  and `filterGraph` over the response's graph edges by each edge's source, before it is returned.
- [x] 5.3 K1 parser-side: semsource's `ManifestPayload` gains `returned_by` `Component.marshalManifest` through
  `listDependents` over the parsed tree at the inventory pin.
- [x] 5.4 Post on #674 that the beta.18 reset also clears old receiver and signature triples (adds to comment
  7676565739).
- [x] 5.5 `ateam mutate` on `localTypeTarget`, the constraint key, `goSignatureClient` (both directions),
  `filterGraph` and each edge spec; `task lint`, `task verify`,
  `go test -race -tags=integration ./processor/code-context/... ./source/fusion/...`.

## R1. Review round 1 (REQUEST CHANGES at f0e617b)

- [x] R1.1 Go receiver binders read through parentheses (`(Box[T])`, `*(Box[T])`, `Box[(T)]`, multi-index
  `*(Pair[(T), V])`): `goast.Unparen` on the receiver, its star operand and each index; parser and impact fixtures.
- [x] R1.2 Python: an annotated module variable under an active `typing` TypeVar gives no edge; a statement is read
  under the bindings before it and rebinds after, so a class's own body still sees the TypeVar.
- [x] R1.3 Go: a declared predeclared spelling (`type error struct{}`) binds receiver, parameter, result and field
  uses, same file or eligible sibling; an unpickable declaration gives no edge; undeclared names stay builtins.
- [x] R1.4 Mutants for each (7 detection); `task lint`, `task verify`.

## R2. Review round 2 (REQUEST CHANGES at 79fe886)

- [x] R2.1 Python: an annotation-only statement (`T: TypeVar`) leaves an active TypeVar bound.
- [x] R2.2 Python: a TypeVar binds through grouping parentheses around the target, call, callee or module (comments
  inside skipped) and a spaced attribute (`typing . TypeVar`); the typing import check and foreign control stay.
- [x] R2.3 Mutants for each (6 detection); `task lint`, `task verify`.

## 6. Land

- [x] 3.4 Archive this change after the approving review record.
