# Code graph: a type-parameter name never binds to another declaration — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 Per parser, one table test over the spec delta's three scenarios, expected IDs written as literals:
  Go (`source/ast/golang`), Java (`source/ast/java`), TypeScript (`source/ast/ts`), Python (`source/ast/python`).
  Each pairs every binder kind (function, receiver or method, enclosing generic type or class, Java constructor,
  TypeScript arrow function and interface, nested class inside a generic class) with a genuine use of the name.
- [ ] 1.2 Guard: composite forms (`[]T`, `*T`, `List<T>`, `T[]`, `list[T]`) of a bound name give no edge; a bound
  (`[T Stringer]`, `<T extends Base>`) keeps whatever edge it has on main.

## 2. Fix

- [ ] 2.1 Go: collect type-parameter names from `fn.Type.TypeParams`, the receiver's index expression and
  `ts.TypeParams`; skip a field, parameter, result or alias whose base name is one of them
  (`source/ast/golang/parser.go` `extractFunction`/`extractTypeSpec`).
- [ ] 2.2 Java: a type-parameter scope stack pushed per class, interface, record, method and constructor
  (reuse `typeVarBounds`' reading of `type_parameters`); `typeRefID` callers skip a bound name.
- [ ] 2.3 TypeScript: the same stack for functions, methods, arrow functions, classes and interfaces; `typeRefID`
  callers skip a bound name.
- [ ] 2.4 Python: the same stack for PEP 695 `def` and `class`; `typeNameToEntityID` callers skip a bound name.

## 3. Verify and land

- [ ] 3.1 `task lint` (exit code), `go test ./source/ast/... ./processor/ast-source/...`, `task verify`.
- [ ] 3.2 `ateam mutate` on each changed parser file: report detection and survivors.
- [ ] 3.3 Post on #674 that beta.18 needs the beta.13-style reset (remove only `nats-data`) for this fix to clear
  stored edges, and the mini moves that way.
- [ ] 3.4 Archive this change after the approving review record.
