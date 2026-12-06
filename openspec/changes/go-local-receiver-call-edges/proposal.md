# Go method calls on locals produce caller edges

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:39d082fea36d

Track: design (adds two `code-call-graph` Requirements and modifies two). Scope set by the owner's rulings on PR
#586 of 2026-12-06: "i would like to have them fixed and not just noted" (7457705283), "Production too"
(7457800711) and "Include imported" (7457858940), within the judge's narrowed design (7457771945).

## Why

#577, found in the beta.13 dogfood trial on the mini (2026-12-05): `code_impact` on semengine's
`(*natsclient.Client).SubscribeForRequests` lists 9 callers with `complete: true`; `gopls references` lists 13
more call sites in six unit-test files of `natsclient` (all `package natsclient`, none build-constrained). In each
the receiver is a local, which the Go rule never types (go-method-call-edges D2):

- 9: `c, err := NewClient(url)`; `NewClient` is a production function returning `(*Client, error)`.
- 3: `c := connectedRequestClient(t)`, a helper declared in `request_handler_root_test.go`.
- 1: `c := tc.c`, `tc *tableClient` a parameter, `tableClient` a test-file struct with `c *Client`.

## What Changes

- **Rule (a), production and same-package internal tests:** a method call on a short-declared local resolves when
  the local is initialised by a call to a same-package function, or to an imported in-repo package's function
  (`natsclient.NewClient(url)`), with a concrete declared result at the local's position, including in a closure.
- **Rule (b), same-package internal tests only:** the same when the local is initialised by a directly declared
  field of an explicitly typed parameter.
- A result counts only when the name binds uniquely to an unconstrained, non-generic package function, the arity
  and position match, and the result names a supported concrete type. Anything ambiguous gives no edge.
- Test helpers and test struct fields are consulted only by that lookup in internal tests. The final method is
  always found in the production method table, so test declarations never change a production caller's targets.
- Still dropped: other locals (literals, `new`, method results, external-module functions, type assertions,
  `range`), promoted methods, interfaces. The description and coverage contract say so.
- `complete` keeps its read-failure meaning; no reply field changes.
- Acceptance on semengine `4c91ebf8`: the 13 sites resolve, with distinct caller entities reported, `test: true`
  and 0 dangling. Production gains only edges rule (a) admits: every existing production edge is unchanged, and a
  before/after diff lists each added production edge, imported-form edges reported separately.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Constructor-made locals get caller edges, in production and tests.** When code builds a value with a function
  from its own package or another package in the index and calls a method on it, `code_impact` lists that caller.
  Go answers gain callers on the next reindex; no existing caller disappears.
- **Anything ambiguous gives no edge.** A function declared twice, only under a build tag, or generic types
  nothing, so the index lists fewer callers rather than a wrong one.
- **Test helpers count only for tests in the same package.** Production callers never read test code, and editing
  a test helper can't change a production caller's list.
- **Constructors from other indexed packages count too** (the owner's "Include imported"). They are the more
  common production form, so production callers grow most here; external modules still give no edge.

## Non-goals

- `go/types`; literals, `new`, method results, external-module functions, recursion through other locals.
- Methods declared in test files as targets; `p_test` packages; a `dependents.note`; other languages.

## Consumers

SemTeams and SemDragon agents through `code_impact` / `code_context`; #544 DoD 3 re-checks this call.
