# Go method calls on locals typed by their declaration produce caller edges

Approved-by:

Track: design (adds a `code-call-graph` Requirement and modifies two: the Go method rule and the coverage contract).

## Why

#577, found in the beta.13 dogfood trial on the mini (2026-12-05): `code_impact` on semengine's
`(*natsclient.Client).SubscribeForRequests` lists 9 callers with `complete: true`; `gopls references` lists 13
more in six unit-test files of `natsclient`. In all 13 the receiver is a local variable (go-method-call-edges D2
left locals out because no demonstrated site needed them):

- 9 are `c, err := NewClient(url)` then `c.SubscribeForRequests(…)`, some inside a `t.Run` closure or a table
  entry. `NewClient` is a production function returning `(*Client, error)`.
- 3 are `c := connectedRequestClient(t)`, a helper declared in a `_test.go` file.
- 1 is `c := tc.c`, a field of `tableClient`, a struct declared in a `_test.go` file.

The `code_impact` description says "no callers via … locals", but 9 dependents with `complete: true` read as all.
Measured on semengine `4c91ebf8` (upper bounds: external types not filtered): production method calls on an ident
go 2,697 through a receiver or parameter (resolved today), ~470 through a local from a function result and ~240
through `var x T`, `&T{}` or `T{}`; tests have ~9,400 through a local from a function result.

## What Changes

- A Go method call whose receiver is a local resolves when the local's declaration gives its type: `var x T`;
  `x := T{}`, `&T{}` or `new(T)`; `x := F(…)` or `x, err := F(…)` where `F` is a non-generic package function
  (same package or in-repo import) declared once and unconstrained, with a named type at that result position;
  or `x := y.f` where `y` is typed by this rule or the existing one. Resolution then follows the existing rule:
  declared fields, a method declared on the final type, no promotion. Closures that capture the local resolve too.
- Still dropped: locals from method results, type assertions, `range`, channel receives and type switches;
  constructors and types declared in `_test.go` files; promoted methods; interfaces. The coverage contract, the
  design doc and the `code_impact` description name what stays dropped.
- `complete` keeps its read-failure meaning, as #575 ruled. No new reply field.
- Acceptance: on semengine `4c91ebf8`, `Client.SubscribeForRequests` gains the 9 `NewClient` callers, 0 dangling.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Locals whose declaration says their type get caller edges.** When code builds a value with a constructor,
  a literal or a field read and calls a method on it, `code_impact` lists that caller. Go answers change on the
  next reindex, and many methods gain test callers.
- **A local's type comes only from a package function's declared result, a literal, or a field.** A local set
  from another method's return value, a type assertion or a loop variable still gives no caller.
- **Helpers and types declared in test files still type nothing.** 4 of #577's 13 callers stay unlisted, and
  test-only code never decides a production method's callers.
- **The caveat stays in the tool description, with no per-reply note.** An agent reads what Go method coverage
  leaves out in one place, and `complete` keeps meaning only that a read lost entries.

## Non-goals

- `go/types`; method-result chains (`s.Store().Get()`); type assertions, `range` and type-switch variables;
  generics; promotion; calls through interfaces.
- Scanning `_test.go` files for constructors, types or targets.
- A `dependents.note` for Go methods; other languages; the fusion and MCP wire shapes.

## Consumers

SemTeams and SemDragon agents through `code_impact` / `code_context`; #544 DoD 3 re-checks this call.
