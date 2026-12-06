# Design

## Binding scope

The owner's ruling of 2026-12-06 on PR #586 (https://github.com/C360Studio/semsource/pull/586#issuecomment-7457705283,
"i would like to have them fixed and not just noted") binds this change: #577's 13 callers are recovered as call
edges; disclosure alone does not satisfy it. It overrides the judge's ruling (comment 7457659481) on D1, D2 and D3.
Within that scope a judge may still rule on the options below.

## Context

- `extractFunctionCalls` (`source/ast/golang/parser.go:508-566`) sends a selector on a same-file value to
  `resolveMethodCall` (`:542`), else keeps the raw inert `"c.M"` (`:556`). `resolveMethodCall`
  (`source/ast/golang/methods.go:288-339`) types the base only when `Obj.Decl` is a receiver or parameter `*Field`
  in `typedParams` (`:304-306`, `:236-266`); a `var` (`*ValueSpec`) or `:=` (`*AssignStmt`) local gives "".
- `paramType` (`methods.go:347-370`) checks an unqualified name against the file scope (`:363`) and the scanned
  package's name (`:366`). Field hops and the final method use `packageScan` tables with ambiguity and admission
  guards (`methods.go:316-338`).
- `packageScan` (`source/ast/golang/imports.go:87-98`, memo `:91-95`; cache by name+size+mtime signature `:138`)
  skips `_test.go` (`:115`). `harvest` (`:234-280`) records `funcs[name] = rel` first-wins (`:276-277`), with no
  signature and no competing/constrained marker. `methodDecls` (`implements.go:23-50`) already keeps each method's
  `*FuncType` and imports, valid only while `methods[T][M]` names that file (unique, unconstrained).
- The parser knows the file's package clause (`parser.go:131`); `ast.IsTestPath` (`source/ast/testpath.go:20`)
  marks `_test.go`.
- go/parser's resolver: a `:=` local's `Obj.Decl` is its `*AssignStmt`, including `if`/`switch` inits; `range`
  gets a synthetic `AssignStmt` with RHS `UnaryExpr{Op: RANGE}`; a type-switch symbol's is the `x := y.(type)`
  statement. RHS idents bind before the LHS is declared. A closure shares the outer local's `Obj`.
- #577's 13 sites at semengine `4c91ebf8`, all in unconstrained `package natsclient` test files: 9 after
  `c, err := NewClient(…)` (`natsclient/client.go:306`, `(*Client, error)`); 3 after `connectedRequestClient(t)`
  (`request_handler_root_test.go:19`, returns `*Client`); 1 after `c := tc.c` in `runTableOp(t, tc *tableClient, …)`
  (`client_close_final_test.go:634` declares `c *Client`).

## Goals / Non-Goals

Goal: a method call on a local whose declaration fixes its static type resolves as a parameter does, and all 13
sites resolve; no call gets a wrong edge and no production caller's edges change. Non-goals: see the proposal.

## Decisions

### D1 How a local is typed (recommended: A)

- **A. From its declaration**, by a depth-bounded (8) `localType`: `var x T` (explicit type); or the initializer
  for that name, paired `Lhs[i]=Rhs[i]` when counts match, else result `i` of a single call whose result count is
  `len(Lhs)`: `T{}`/`pkg.T{}`; `&T{}` (`UnaryExpr` with `Op == AND` only, so `range` never matches); `new(T)` with
  `new` unshadowed; a field chain `y.f…`; a call `F(…)`/`pkg.F(…)` (function-kind as `extractFunctionCalls`
  decides: no same-file `Obj` or `Kind == Fun`); a call `y.M(…)` on a typed base. Go fixes a local's type at its
  declaration, so later assignments cannot change it. `y` recurses through the same rule or `typedParams`.
- **B. Function results only** (no literals, fields or method results): the 9 `NewClient` sites only.

### D2 Ambiguous declarations type nothing (recommended: A)

- **A.** `harvest` adds `funcDecls[name] = {rel, *FuncType, imports}`, blanked as competing when a second file,
  or any build-constrained file, declares the name (as `harvestMethod` does); a generic function records nothing.
  Method results read `methodDecls`, which already obey the same rule. A result is used only when it is a named
  type (`declaredType`: `T`, `*T`, `pkg.T`); a result that is an interface types a receiver whose method lookup
  finds nothing, so it stays inert. Qualifiers bind against the declaring file's imports.
- **B.** Take the first declaration, as `funcs` does for function-kind calls. More edges under build variants, but
  a wrong one is possible.

### D3 Test-file declarations (owner-scoped: test view for same-package tests)

- **A. A test view for internal test callers.** When the file being parsed is `_test.go` and its package clause is
  the directory's package name, lookups in its own directory read a second scan of the production files plus the
  internal test files (same package clause; `p_test` files excluded), cached under its own key and signature.
  Every other lookup (production callers, imported packages, external test packages) reads today's scan unchanged.
  A name declared in both a production and a test file, or in a constrained test file, is competing and types
  nothing. Methods declared in internal test files become targets for these callers only, under `admitsFile`.
- **B. One scan including test files for everyone.** Simpler, but production callers would see test types; ruled
  out by the scope ("production results must not change").

### D4 Disclosure of what remains (recommended: A)

- **A.** Coverage scenario, `docs/design/code-edges-by-language.md`, and the description's clause "no callers via
  interfaces, promoted methods or locals" becomes "… or locals from type assertions, range or p_test helpers"
  (tools/list has 380 bytes free). No reply field.
- **B.** Also a `dependents.note` on Go method seeds for the remaining classes.

## Risks / Trade-offs

- Wrong edges: guarded by D2 (unique, unconstrained, non-generic, named result) and the `Op == AND` check;
  shadowed `T`, `new` or `F` give no type (`paramType`'s file-scope check; `Obj.Kind`).
- Production drift: the test view is a separate cache entry; a guard test parses a production caller with and
  without a competing test helper and asserts identical calls.
- Watch: the sweep re-resolves callers and compares targets (`processor/ast-source/resolution.go`), so a test
  helper edit moves its callers' edges; the test view's signature covers the test files.
- Scan cost: a second scan only for directories with internal test callers, once per signature.
- Go `code_impact` answers change; the scorecard's Go questions are re-run.

## Migration Plan

Additive. Edges appear on the next parse of each file; no identity change, no reseed. Rollback is a revert.

## Open Questions

- D1, D2 and D4 recommend A. D3-A follows the owner's scope; D3-B is listed only to show it was ruled out.
