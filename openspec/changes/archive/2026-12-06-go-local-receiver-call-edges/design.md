# Design

## Binding scope

Three owner rulings on PR #586 bind this change:

- 2026-12-06, comment 7457705283: "i would like to have them fixed and not just noted". #577's 13 callers are
  recovered as call edges; disclosure alone does not satisfy it (overrides the judge's comment 7457659481).
- 2026-12-06, comment 7457800711: "Production too". The same conservative rule (a unique, non-generic package
  function result, otherwise no edge) also types production locals. "Production results unchanged" becomes
  "production gains only edges this rule admits; no existing production edge changes".
- 2026-12-06, comment 7457858940: "Include imported" (answering O1). Rule (a) also types a local initialised by an
  imported package's function, under the same conservative rule, with its own before/after production diff.

Within that scope, D1-D4 take the judge's narrowed wording (comment 7457771945), with rule (a) widened to
production and to imported functions.

## Context

- `extractFunctionCalls` (`source/ast/golang/parser.go:508-566`) sends a selector on a same-file value to
  `resolveMethodCall` (`:542`), else keeps the raw inert `"c.M"` (`:556`). `resolveMethodCall`
  (`source/ast/golang/methods.go:288-339`) types the base only when `Obj.Decl` is a receiver or parameter `*Field`
  in `typedParams` (`:304-306`, `:236-266`); a `:=` local (`*AssignStmt`) gives "".
- `resolveQualifier` (`methods.go:96-117`) skips blank and dot imports and binds an unaliased in-repo import by its
  declared package name, which must be unique, but returns on the first matching explicit alias (`:110-112`), so
  duplicate aliases or an alias colliding with an unaliased package name can bind the wrong package;
  `methodImportDir` (`gomod.go:114`) and `admitsDir` map it to an admitted in-repo directory of this module.
  Function-kind calls use the looser `importMap` (`parser.go:584`) and keep doing so.
- `paramType` (`methods.go:347-370`) checks an unqualified name against the file scope (`:363`) and the scanned
  package's name (`:366`). Field hops and the final method use `packageScan` tables with ambiguity and admission
  guards (`methods.go:316-338`).
- `packageScan` (`source/ast/golang/imports.go:87-98`; signature cache `:138`) skips `_test.go` (`:115`).
  `harvest` (`:234-280`) records `funcs[name] = rel` first-wins (`:276-277`): it cannot establish uniqueness.
- `buildConstrained` (`source/ast/golang/buildconstraint.go:19-47`) judges the last `_` segment of the name before
  its first dot, so `helper_linux_test.go` reads as unconstrained; go/build drops a trailing `_test` first.
- go/parser's resolver gives a `:=` local `Obj.Decl` = its `*AssignStmt` (also `range`'s synthetic one, with RHS
  `UnaryExpr{RANGE}`); RHS idents bind before the LHS; a closure shares the outer local's `Obj`.
- #577's sites at semengine `4c91ebf8`, all unconstrained `package natsclient` test files: 9 after
  `c, err := NewClient(…)` (`natsclient/client.go:306`, `(*Client, error)`); 3 after `connectedRequestClient(t)`
  (`request_handler_root_test.go:19`, `*Client`); 1 after `c := tc.c` in `runTableOp(t, tc *tableClient, …)`
  (`client_close_final_test.go:634`, field `c *Client`).

## Goals / Non-Goals

Goal: the 13 sites resolve; production gains only rule (a)'s edges; no existing edge changes; no wrong edge.
Non-goals: see the proposal.

## Decisions

### D1 Which locals are typed (judge's wording, rule (a) widened by the owner twice)

"In production files and in a same-package internal test, resolve a method on a short-declared local initialized by
(a) a call to a same-package function, or to an imported package's function resolved through the declaring file's
import binding to an indexed package, with a concrete declared result at that local's position. In a same-package
internal test, also resolve one initialized by (b) a directly declared field of an explicitly typed parameter. Use
the bound local declaration, including inside a closure." A single call with matching result arity suffices (`x :=
F()`, `x, err := F()`). Reuse the parameter, field and method lookup. An imported callee `pkg.F` needs `pkg` to have
no same-file `Obj`. "For an imported initializer, require exactly one matching import binding in the caller's file.
Count explicit aliases and matching declared package names of unaliased imports together. Ignore blank and dot
imports. Resolve the unique binding through the existing module and directory admission checks, then apply D2 in
that package's production declarations." (judge, comment 7457910085). Out: general RHS pairing, recursive local
inference, literal and `new` typing, method-result typing, external-module functions. Rejected: the earlier D1-A
(all declaration forms), which adds production edges no ruling admits.

### D2 Uniqueness (judge's wording, unchanged)

"Use a result only when the called name binds uniquely to an unconstrained, non-generic package function, the
assignment arity and result position match, and the written result identifies a supported concrete receiver. At any
ambiguous or unsupported step, emit no edge." `harvest` counts every declaration of the name before filtering for a
usable signature, so a generic or constrained competitor invalidates a usable candidate in either scan order.
Lexical shadowing (the callee ident's `Obj` must be absent or `Kind == Fun`), declaring-file import binding of the
result type (`declaredType`), and the final-target admission check stay as they are.

### D3 Isolation of test declarations (judge's wording)

"Only the new lookup in an internal test may consult that directory's same-package test helpers and struct
fields. Resolve the final method against the existing production method table. Changes to test declarations must
leave every production caller's targets identical." The same scan harvests internal test files (package clause =
the directory's package; `p_test` excluded) into separate test-function and test-field tables; the production
tables are built from production files alone, as today. The signature covers test files so an edit refreshes the
tables. `buildConstrained` drops a trailing `_test` before judging GOOS/GOARCH. An internal test caller's
uniqueness count spans production and test declarations. An imported package's test declarations are never consulted
(Go cannot import them). Rejected: test-file methods as targets, and widening parameter lookup.

### D4 Disclosure (judge's wording, updated for production)

The `code_impact` clause becomes: "Go omits interface and promoted method calls and most local-receiver calls;
locals from an in-repo function's result resolve, and in same-package tests also from typed parameter fields."
The coverage spec and `docs/design/code-edges-by-language.md` name the forms. Reply and `complete` unchanged.

## Risks / Trade-offs

- Production edges are added: the before/after diff on semengine lists each one for review, imported-form edges
  separately (the larger share: ~381 candidate sites against ~92 same-package, both upper bounds).
- Production drift from test code: tested with a real production declaration plus a competing test declaration in
  both parse orders, against literal expected targets, not against a second parse under the new rule.
- Watch: the sweep re-resolves callers and compares targets (`processor/ast-source/resolution.go`).

## Migration Plan

Additive. Edges appear on the next parse of each file; no identity change, no reseed. Rollback is a revert.

## Open Questions

- O1 closed: the owner ruled "Include imported" (comment 7457858940); rule (a) covers imported in-repo functions
  (D1). No open questions remain.
