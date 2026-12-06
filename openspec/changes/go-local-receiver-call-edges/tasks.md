# Go method calls on locals typed by their declaration produce caller edges — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and `design.md`. Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 `c, err := NewClient(url)` in an in-repo package, then `c.M()` directly and in a `t.Run` closure, gives
  the `Client`-scoped `M` edge from a `_test.go` caller. Premise: `methods.go:304-306` accepts only a `*Field`.
  Test: `TestGoParser_LocalFromFunctionResult`.
- [ ] 1.2 `var a T`, `&T{}`, `T{}`, `new(T)` and `e := s.field` each give the edge, same package and qualified.
  Premise: as 1.1. Test: `TestGoParser_LocalFromDeclarationOrLiteral`.
- [ ] 1.3 Guard (passes on main; fails if 2.2 over-resolves): method-result, type-assertion, `range` over a
  composite literal, `select` receive, type-switch, test-file helper, generic, build-variant and interface-result
  locals give no edge; a shadowed `new`, `T` or `F` gives no edge. Test: `TestGoParser_UntypedLocalsInert`.
- [ ] 1.4 Guard: `funcResults` marks a function declared in two build-variant files or one constrained file as
  competing, and records nothing for a generic one (design D2). Test: extend `TestPackageScan_FuncsHarvested`.

## 2. Resolution (D1, D2)

- [ ] 2.1 `harvest` (`imports.go:276-277`) records `funcResults` per own-package, unconstrained, unique,
  non-generic function, result names expanded, types bound to the declaring file's imports. Tests: 1.4.
- [ ] 2.2 `resolveMethodCall` (`methods.go:288-339`) types the base through a depth-bounded `localType` over
  `*ValueSpec` and `*AssignStmt` declarations (forms in design D1), falling back to the existing `typedParams`
  path; field hops and the final method keep their guards. Tests: 1.1-1.3.

## 3. Disclosure (D4)

- [ ] 3.1 `code_impact` description clause (`processor/mcp-gateway/component.go:101`) names the locals still
  dropped; extend `TestCodeImpactDescriptionNamesDependents`; `schema_budget_test.go` stays under budget.
- [ ] 3.2 `docs/design/code-edges-by-language.md` Go section: the supported local forms and what stays dropped.

## 4. Acceptance

- [ ] 4.1 Parse semengine `4c91ebf8` and record on the PR: `Client.SubscribeForRequests` gains the 9 callers at
  `nil_context_siblings_test.go` (5), `request_cancel_test.go`, `reviewer_nil_context_probe_test.go`,
  `subscribe_registration_test.go` and `client_close_final_test.go` (the `NewClient` sites in design Context);
  `request_handler_root_test.go` (3) and `client_close_final_test.go:777` stay absent; method edges before and
  after; 0 dangling.
- [ ] 4.2 `task lint`, `go test ./...`, `go test -race -tags=integration ./source/... ./processor/ast-source/...`,
  `task spec:check`, `ateam test-spec --base origin/main`; overlay mutants of the `Op == AND` and result-count
  checks are caught.

## 5. Archive

- [ ] 5.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
