# Code graph: a type-parameter name never binds to another declaration — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 Per parser, one table test over the spec delta's three scenarios, expected IDs written as literals:
  Go (`source/ast/golang`), Java (`source/ast/java`), TypeScript (`source/ast/ts`), Python (`source/ast/python`).
  Each pairs every binder kind (function, receiver or method, enclosing generic type or class, Java constructor,
  TypeScript arrow function and interface, nested class inside a generic class) with a genuine use of the name.
  Python also: `T = TypeVar("T")`, `def identity(x: T) -> T`, `class T`, `def real(x: T) -> T` in one file:
  `identity` has no edge to `T`, `real` has both to the class.
- [ ] 1.2 Guard: composite forms (`[]T`, `*T`, `List<T>`, `T[]`, `list[T]`) of a bound name give no edge; a bound
  (`[T Stringer]`, `<T extends Base>`) keeps whatever edge it has on main.

## 2. Fix

- [ ] 2.1 Go: collect type-parameter names from `fn.Type.TypeParams`, the receiver's index expression and
  `ts.TypeParams`; skip a field, parameter, result or alias whose base name is one of them
  (`source/ast/golang/parser.go` `extractFunction`/`extractTypeSpec`).
- [ ] 2.2 Java, TypeScript, Python: check binders at the declaration and enclosing scopes, using Java's existing
  `typeVarBounds` and class context, and syntax ancestors where available in TypeScript and Python; a bound name's
  `typeRefID` / `typeNameToEntityID` use gives no edge.
- [ ] 2.3 Python: in the existing source-order walk and assignment extraction, a module-level `T = TypeVar(...)`
  (`TypeVar` from `typing`, or `typing.TypeVar`) suppresses signature edges to `T` until a later `class T`.

## 3. Verify and land

- [ ] 3.1 `task lint` (exit code), `go test ./source/ast/... ./processor/ast-source/...`, `task verify`.
- [ ] 3.2 `ateam mutate` on each changed parser file: report detection and survivors.
- [ ] 3.3 Post on #674 that beta.18 needs the beta.13 procedure (remove only `nats-data`, retained sources kept in
  the mounted config, saved handles re-resolved) for this fix to clear stored edges, and the mini moves that way.
- [ ] 3.4 Archive this change after the approving review record.
