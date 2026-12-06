# Design

## Context

- `extractFunctionCalls` (`source/ast/golang/parser.go:508-566`) sends every selector on a same-file value to
  `resolveMethodCall` (`:542`). `resolveMethodCall` (`source/ast/golang/methods.go:288-339`) accepts a base ident
  only when `base.Obj.Decl` is a `*goast.Field` in `typedParams(fn)` (`:304-306`): the enclosing receiver, a
  parameter, or a function literal's parameter (`methods.go:236-266`). A local's `Obj.Decl` is a `*ValueSpec`
  (`var`) or an `*AssignStmt` (`:=`), so it returns "" and the call keeps the raw inert `"c.M"` (`parser.go:556`).
- `paramType` (`methods.go:347-370`) checks an unqualified type name against the file scope and the scanned
  package's name. `declaredType` (`methods.go:75-90`) reads `T`, `*T`, `pkg.T`, `*pkg.T`. Field hops and the final
  method use `packageScan` tables with build-variant and admission guards (`methods.go:316-338`).
- `packageScan` (`source/ast/golang/imports.go:85-170`) skips `_test.go` files (`:115`). `harvest`
  (`imports.go:234-280`) records `funcs[name] = rel` first-wins (`:276-277`) with no result types and no
  constrained or competing marker. Methods and fields carry both (`harvestMethod`, `harvestFields`).
- go/parser's resolver gives a `:=` local `Obj.Decl` = the `*AssignStmt`, also for `if`/`switch` init statements
  and for `range` (a synthetic `AssignStmt` whose RHS is `UnaryExpr{Op: RANGE}`). A type-switch symbol and a
  `select` receive also land on an `AssignStmt`. RHS idents resolve before the LHS is declared, so `c := c.next`
  binds the RHS to the outer `c`. A closure's reference to an outer local shares that local's `Obj`.
- #577's sites at semengine `4c91ebf8`: `NewClient` is `func NewClient(urls string, opts ...ClientOption)
  (*Client, error)` (`natsclient/client.go:306`). 9 calls follow `c, err := NewClient(…)` in
  `nil_context_siblings_test.go` (22, 109, 138, 163, 190 → 5 calls), `request_cancel_test.go:24`,
  `reviewer_nil_context_probe_test.go:12`, `subscribe_registration_test.go:248` and `client_close_final_test.go:201`.
  `request_handler_root_test.go:31,90,105` use `connectedRequestClient(t)` (declared at `:19`, a test file);
  `client_close_final_test.go:777` reads `c := tc.c` from `*tableClient`, declared in that test file.
- The `code_impact` description (`processor/mcp-gateway/component.go:101`) says "no callers via interfaces,
  promoted methods or locals"; tools/list is 9,860 of 10,240 bytes (`schema_budget_test.go:29`).

## Goals / Non-Goals

Goals: a method call on a local whose declaration fixes its static type resolves exactly as a parameter does;
no call gets a wrong edge. Non-goals: see the proposal.

## Decisions

### D1 Where a local's type comes from (recommended: A)

- **A. Its declaration.** Type a base ident whose `Obj.Decl` is a `*ValueSpec` with an explicit type (`var x T`),
  or a `*ValueSpec`/`*AssignStmt` whose initializer for that name is: a composite literal `T{}`/`pkg.T{}`, its
  address `&T{}` (`UnaryExpr` with `Op == AND` only), `new(T)` with `new` unshadowed, a call to a package function
  `F`/`pkg.F`, or a selector chain `y.f…` from a base typed by this rule or by `typedParams`. Pairs are
  `Lhs[i] = Rhs[i]` when the counts match, or result `i` of a single call when the result count equals `len(Lhs)`.
  Go fixes a local's type at its declaration, so later assignments cannot change it. Cost: a result table and a
  bounded recursive typer (depth 8) in `methods.go`. Forecloses nothing.
- **B. Disclose only:** a `dependents.note` on Go method seeds, as #575 did for interfaces. Small, but the 9
  callers and the common idiom stay unlisted.
- **C. `go/types`:** rejected by go-method-call-edges D1 (external packages are absent in repo clones).

Adopter seam: none beyond reindexing; edges use `code.relationship.calls`. Doing nothing keeps most test callers
of every Go method invisible.

### D2 Function results: declared, unique, unconstrained (recommended: A)

- **A.** `harvest` adds `funcResults[name] = []goDeclType` (result types written in the declaring file, names
  expanded, imports bound per file), cleared to "competing" when a second or build-constrained file declares the
  name, as `harvestMethod` does. Only own-package files of an admitted directory count. A generic `F` records
  nothing. The callee must be function-kind as `extractFunctionCalls` already decides (`Obj == nil` or
  `Kind == Fun`; a qualifier ident with no same-file `Obj`), so a shadowing func-typed local is never read.
- **B.** Also type locals from method results (`x := s.Store()`, about 290 production sites), via `methodDecls`.
  More recall; a second result table and method-chain cases. Can follow on measured demand.

### D3 Test-file declarations (recommended: A)

- **A. Production scan only.** Constructors, types and fields come from the existing scan, which skips
  `_test.go` (`imports.go:115`). #577 gets 9 of 13; `connectedRequestClient` (3) and `tc.c` (1) stay dropped.
- **B. Test callers also see their package's test-file declarations.** All 13. Needs a second per-directory scan
  that splits the internal package from an external `p_test`, which the current guards exist to keep apart
  (`paramType`, `methods.go:364-368`); #575's judge declined a test-inclusive scan for the same reason.

### D4 Disclosure (recommended: A)

- **A.** Spec coverage scenario, `docs/design/code-edges-by-language.md`, and the description's clause becomes
  "no callers via interfaces, promoted methods, or locals from a method call, type assertion, range or test
  helper" (about 60 bytes; 380 free). `complete` is unchanged.
- **B.** Also a per-reply `dependents.note` on Go method seeds. Fixed text on every method reply, the larger
  share of Go seeds.

## Risks / Trade-offs

- Wrong edges: `range` over a composite literal (`for _, x := range []T{…}`) must not type `x` as the slice; only
  `Op == AND` unary initializers count. A type-switch symbol or `select` receive has no matching initializer form.
- Shadowing: `T` in `T{}` goes through `paramType`'s file-scope check; `new` and `F` must not be shadowed.
- Recursion: `x := y.f` with `y` a local typed the same way; depth-bounded, and the resolver binds RHS before LHS.
- New edges change Go `code_impact` answers; the scorecard's Go questions are re-run in tasks.
- Scan cost: one more per-function table in the same cached scan.

## Migration Plan

Additive. Edges appear on the next parse of each file; no identity change, no reseed. Rollback is a revert.

## Open Questions

- D1-D4 each need a ruling; the recommended option of each is A. D3 decides whether #577's 4 test-helper callers
  are listed (B) or stay disclosed (A).
