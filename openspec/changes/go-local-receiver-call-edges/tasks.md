# Go method calls on locals produce caller edges — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge, within the owner's scope on PR #586) approves `proposal.md` and `design.md`. Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 `c, err := NewClient(url)` (production function, sibling file) then `c.M()`, directly and in a `t.Run`
  closure, gives the `Client`-scoped `M` edge from an internal test caller; also `pkg.NewClient` from another
  package. Premise: `methods.go:304-306` accepts only a `*Field`. Test: `TestGoParser_LocalFromFunctionResult`.
- [ ] 1.2 `var a T`, `&T{}`, `T{}`, `new(T)`, `e := s.field` and `f := s.Method()` each give the edge, same package
  and qualified. Premise: as 1.1. Test: `TestGoParser_LocalFromLiteralFieldOrMethodResult`.
- [ ] 1.3 An internal test helper's result and an internal test struct's field type a test caller
  (`connectedRequestClient`, `tc.c` shapes). Premise: `imports.go:115` skips `_test.go`.
  Test: `TestGoParser_TestDeclarationsTypeSamePackageTests`.
- [ ] 1.4 Guard (passes on main; fails if 2.3 leaks): a production caller's calls are identical with and without an
  internal test file declaring a competing or test-only helper; an external `p_test` caller gets no edge through an
  internal test helper. Test: `TestGoParser_ProductionCallersIgnoreTestDeclarations`.
- [ ] 1.5 Guard (fails if 2.2 over-resolves): build-variant, constrained-only, generic, interface-result and
  slice-result initialisers; type assertion; `range` over a composite literal; `select` receive; type-switch symbol;
  shadowed `new`, `T` or `F`; a name in both a production and a test file. Test: `TestGoParser_UntypedLocalsInert`.

## 2. Resolution (D1-D3)

- [ ] 2.1 `harvest` (`imports.go:276-277`) records `funcDecls` (rel, `*FuncType`, imports), blanked as competing on
  a second or constrained declaration, none for a generic function (D2). Test: extend
  `TestPackageScan_FuncsHarvested`.
- [ ] 2.2 `resolveMethodCall` (`methods.go:288-339`) types the base through a depth-bounded `localType` over
  `*ValueSpec`/`*AssignStmt` (D1 forms), falling back to `typedParams`; result types via `funcDecls` and
  `methodDecls` (`implements.go:23-50`). Tests: 1.1, 1.2, 1.5.
- [ ] 2.3 Test view: for an internal `_test.go` caller, lookups in its own directory read a separate scan of
  production plus internal test files, own cache key and signature; all other lookups unchanged (D3).
  `paramType`'s package check (`methods.go:366`) reads the same view. Tests: 1.3, 1.4.

## 3. Disclosure (D4)

- [ ] 3.1 `code_impact` description (`processor/mcp-gateway/component.go:101`) names the locals still dropped;
  extend `TestCodeImpactDescriptionNamesDependents`; `schema_budget_test.go` stays under budget.
- [ ] 3.2 `docs/design/code-edges-by-language.md` Go section: supported local forms, the test view, what stays
  dropped.

## 4. Acceptance

- [ ] 4.1 Parse semengine `4c91ebf8` before and after; record on the PR: all 13 call sites (design Context) have a
  `calls` edge from their enclosing function to `Client.SubscribeForRequests`, with the distinct caller count;
  production callers' calls identical before and after; method edges before and after; 0 dangling.
- [ ] 4.2 `task lint`, `go test ./...`, `go test -race -tags=integration ./source/... ./processor/ast-source/...`,
  `task spec:check`, `ateam test-spec --base origin/main`; overlay mutants of the `Op == AND` check, the result-count
  check, the competing marker and the test-view package check are each caught.

## 5. Archive

- [ ] 5.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
