# Go method calls on locals produce caller edges

Approved-by:

Track: design (adds two `code-call-graph` Requirements and modifies two). Scope set by the owner's ruling of
2026-12-06 on PR #586 ("i would like to have them fixed and not just noted", comment 7457705283), overriding the
judge's disclosure-only ruling (comment 7457659481).

## Why

#577, found in the beta.13 dogfood trial on the mini (2026-12-05): `code_impact` on semengine's
`(*natsclient.Client).SubscribeForRequests` lists 9 callers with `complete: true`; `gopls references` lists 13
more call sites in six unit-test files of `natsclient` (all `package natsclient`, none build-constrained). In each
the receiver is a local, which the Go rule never types (go-method-call-edges D2):

- 9: `c, err := NewClient(url)`; `NewClient` is a production function returning `(*Client, error)`.
- 3: `c := connectedRequestClient(t)`, a helper declared in `request_handler_root_test.go`.
- 1: `c := tc.c`, `tc *tableClient` a parameter, `tableClient` a test-file struct with `c *Client`.

On semengine `4c91ebf8` (upper bounds): ~710 production and ~9,400 test method calls go through such locals.

## What Changes

- A local types a method call's receiver when its declaration fixes its type: `var x T`; `T{}`, `&T{}`, `new(T)`;
  a field chain `y.f` from a typed base; or the declared result, at the local's position, of the package function
  or method that initialised it. A function or method declared more than once, in a build-constrained file, or
  generic gives no type. Resolution then follows the existing rule: declared fields, a method declared on the
  final type, no promotion.
- A file of a package's own (internal) tests also sees that package's internal test files: helpers' results, test
  struct types and their fields, and methods declared there. Production files and other packages never see them,
  so every production edge stays as it is.
- Still dropped, and named in the coverage contract, the design doc and the `code_impact` description: locals from
  type assertions, `range`, channel receives and type switches; an external test package's (`p_test`) own
  declarations; promoted methods; interfaces; generics.
- `complete` keeps its read-failure meaning; no reply field changes.
- Acceptance: on semengine `4c91ebf8` all 13 call sites get a `calls` edge to `Client.SubscribeForRequests`, with 0
  dangling edges and no production edge changed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Locals get caller edges when their declaration says their type.** A value made by a constructor, a helper, a
  literal or a field read and then used to call a method lists that caller in `code_impact`. Go answers change on
  the next reindex; many methods gain test callers.
- **Anything ambiguous gives no edge.** A function or method declared twice, only under a build tag, or generic
  types nothing, so the index lists fewer callers rather than a wrong one.
- **Test helpers and test types count, but only for tests in the same package.** Production callers, and tests in
  other packages, see exactly what they see today.
- **The remaining gaps stay in the tool description.** No per-reply note; `complete` still means only that a read
  lost entries.

## Non-goals

- `go/types`; type assertions, `range`, type-switch and channel-receive variables; promotion; interfaces; generics.
- `p_test` packages typing from their own files; cross-package test files; a `dependents.note`; other languages.

## Consumers

SemTeams and SemDragon agents through `code_impact` / `code_context`; #544 DoD 3 re-checks this call.
