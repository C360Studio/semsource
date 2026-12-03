# Go method calls produce caller edges — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main)

- [ ] 1.1 Receiver, parameter, `var`, composite-literal and constructor receivers each give an edge byte-matching the method definition (`source/ast/golang/parser.go:513-524` keeps the raw name today). Test: `TestGoParser_MethodCallReceiverForms`.
- [ ] 1.2 Field chains, same package and in-repo import, give the edge (`parser.go:515`). Test: `TestGoParser_MethodCallThroughField`.
- [ ] 1.3 A same-named package function is not targeted by `a.conn.Close()` or `f().Close()` (`parser.go:515`, `:580`). Test: `TestGoParser_SelectorCallNoBareNameFallback`.
- [ ] 1.4 Interface, type-parameter, external and undeclared receivers stay inert. Test: `TestGoParser_UnresolvedReceiversInert`.

## 2. Resolution (D1, D2, D3, D6)

- [ ] 2.1 `packageScan` (`source/ast/golang/imports.go:62-141`) harvests methods (type → method → file), struct field types with their import paths resolved per declaring file, embedded fields, and package-function result types; cache signature unchanged. Test: extend `TestPackageScan_FuncsHarvested`.
- [ ] 2.2 Receiver typing from `Obj.Decl` and field-chain walk in `extractFunctionCalls`; promoted-method BFS with tie drop, depth bound 8. Tests: 1.1, 1.2, `TestGoParser_PromotedMethodCall`.
- [ ] 2.3 Selector calls never reach the bare-name lookup (D6). Test: 1.3.

## 3. Disclosure (D4, D5)

- [ ] 3.1 `code_impact` description clause on Go interfaces (`processor/mcp-gateway/component.go:97`); extend `TestCodeImpactDescriptionNamesDependents`.
- [ ] 3.2 `docs/design/code-edges-by-language.md`: Go method resolution section and matrix note.

## 4. Acceptance

- [ ] 4.1 Parse semengine at the `go.mod` pin and record callers for the five #532 methods on the PR (expect ≥ 1 each; `RequestClassified` gets no interface-held callers).
- [ ] 4.2 `task lint`, `go test ./...`, `go test -tags=integration ./source/...`, `task spec:check`, `ateam test-spec`.

## 5. Archive

- [ ] 5.1 Archive the change after the approving review record.
