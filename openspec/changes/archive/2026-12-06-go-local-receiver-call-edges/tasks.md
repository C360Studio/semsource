# Go method calls on locals produce caller edges — tasks

## 0. Approval

- [x] 0.1 Owner (or judge, within the owner's rulings on PR #586) approves `proposal.md` and `design.md`.

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 Rule (a) in an internal test: `c, err := NewClient(url)` (production function, sibling file) then
  `c.M()`, directly and in a `t.Run` closure, gives the `Client`-scoped `M` edge. Premise: `methods.go:304-306`
  accepts only a `*Field`. Test: `TestGoParser_LocalFromSamePackageFunctionResult/test`.
- [x] 1.2 Rule (a) in production: the same shape in a production caller gives the edge, and the caller's other
  targets equal a literal list. Test: `.../production`.
- [x] 1.3 Rule (a) through an imported in-repo function (`c, err := natsclient.NewClient(url)` in another
  package, aliased and unaliased imports) gives the edge; an external-module, blank, dot, excluded or
  nested-module import gives none. Exactly one matching import binding in the caller's file is required, explicit
  aliases and matching declared package names of unaliased imports counted together, blank and dot imports
  ignored: duplicate aliases, and an alias colliding with an unaliased package name, each in both import orders,
  give no method edge. Premise: `resolveQualifier` returns on the first matching alias (`methods.go:110-112`) and
  types no local today. Test: `.../imported`.
- [x] 1.4 Rule (a) through a test helper, and rule (b) through a test struct's field, in an internal test
  (`connectedRequestClient`, `tc.c` shapes). Premise: `imports.go:115` skips `_test.go`.
  Test: `TestGoParser_TestDeclarationsTypeInternalTests`.
- [x] 1.5 Guard: a production declaration plus a competing internal test declaration, and a `helper_linux_test.go`
  declaration, in both parse orders: the production caller's targets equal literal expected values (not a second
  parse under the new rule); the internal test caller gets no edge; a `p_test` caller gets none from test
  declarations. Premise: `buildconstraint.go:35-47` misses the `_test` suffix.
  Test: `TestGoParser_TestDeclarationsNeverReachProduction`.
- [x] 1.6 Guard (fails if 2.2 over-resolves): two-file, constrained-competitor (either order), generic, interface,
  slice and type-parameter results; arity mismatch; method-call, literal, `new`, type-assertion
  and `range` initialisers; shadowed callee. Test: `TestGoParser_UnsupportedLocalInitialisersInert`.

## 2. Resolution (D1-D3)

- [x] 2.1 `harvest` (`imports.go:276-277`) counts every declaration per name before filtering, recording a
  function's declaring file, `*FuncType` and imports only when it is the sole, unconstrained, non-generic one;
  internal test files go to separate test tables (functions, struct fields); production tables unchanged.
  `buildConstrained` drops a trailing `_test` (D2, D3). Test: extend `TestPackageScan_FuncsHarvested`.
- [x] 2.2 `resolveMethodCall` (`methods.go:288-339`) types a base whose `Obj.Decl` is an `*AssignStmt` with
  `Tok == DEFINE` and one call RHS per rule (a), or one selector RHS per rule (b) in an internal test, then reuses
  the field hops and the production method lookup. Tests: 1.1-1.4, 1.6.

## 3. Disclosure (D4)

- [x] 3.1 `code_impact` description (`processor/mcp-gateway/component.go:101`) carries D4's clause; extend
  `TestCodeImpactDescriptionNamesDependents`; `schema_budget_test.go` stays under budget.
- [x] 3.2 `docs/design/code-edges-by-language.md` Go section names the two forms and what stays dropped.

## 4. Acceptance

- [x] 4.1 Parse semengine `4c91ebf8` on `origin/main` and on this branch; record on the PR: each of the 13 sites
  (design Context) has a `calls` edge from its enclosing function to the production `Client.SubscribeForRequests`,
  with the distinct caller entities listed separately and each `test: true`; 0 dangling. Production gains only
  edges rule (a) admits and every existing production edge is unchanged, verified as a before/after diff listing
  each added production edge, with imported-form edges (rule (a) through an imported function) reported separately
  from same-package ones.
- [x] 4.2 `task lint`, `go test ./...`, `go test -race -tags=integration ./source/... ./processor/ast-source/...`,
  `task spec:check`, `ateam test-spec --base origin/main`; overlay mutants of the uniqueness count, the arity check,
  the internal-test gate and the `_test` suffix strip are each caught.

## 5. Review round 1 (REQUEST CHANGES at 30cb8d7, https://github.com/C360Studio/semsource/pull/586#issuecomment-7458332913)

- [x] 5.1 A raw-string or escaped `import "C"` is cgo-conditional: `buildConstrained` decodes the path
  (`buildconstraint.go:22`; the classifier half of #563). Test: `TestGoParser_CgoRawImportConstrainsInitializers`
  (production constructor and internal test helper; plain constructor as positive control).
- [x] 5.2 Every qualifier on a typed local's path binds through exactly one import of the file that wrote the type:
  constructor result, field hop, rule (b) parameter, final receiver (`uniqueTypeDir`). Test:
  `TestGoParser_LocalPathBindsQualifiersUniquely` (duplicate aliases both orders, alias vs unaliased both orders).
- [x] 5.3 An external test package types no local, gated before the initializer form (`localType`). Test:
  `TestGoParser_ExternalTestPackageTypesNoLocal` (production and internal-test callers positive).
- [x] 5.4 Each same-package field hop on an internal test's local path reads the combined unambiguous field
  declarations (`declaredFields`); the final method stays production-only. Test:
  `TestGoParser_InternalTestFieldHopsSeeTestFields`.
- [x] 5.5 Re-run the semengine `4c91ebf8` acceptance and record it on the PR.

## 6. Review round 2 (REQUEST CHANGES at 2cf7b28, https://github.com/C360Studio/semsource/pull/586#issuecomment-7458583378)

- [x] 6.1 `docs/design/code-edges-by-language.md`: the constructor rule applies in production and same-package
  internal tests, not `package x_test` (checked against `TestGoParser_ExternalTestPackageTypesNoLocal`); internal
  test declarations also serve the field steps that follow (`TestGoParser_InternalTestFieldHopsSeeTestFields`);
  the obsolete raw-string cgo (#563) limitation is removed from the method and implementer sections (checked by
  `TestGoParser_FirstDotAndCgoOverridesAreConditional` with the cgo import as a raw string, in an overlay).

## 7. Archive

- [x] 7.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
