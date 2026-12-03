# Go method calls produce caller edges

Approved-by:

Track: design (adds a `code-call-graph` Requirement and corrects its per-language coverage contract).

## Why

#532, found in the SemEngine dogfood trial on beta.12 (2026-12-02): `code_impact` reports `nodes: 0` for Go methods
with six call sites (`(*KVStore).UpdateWithRetryRead`, `(*Client).RequestClassified`, and three more). Every Go
method call is inert: `x.M()` on a local value is kept as a raw name (`source/ast/golang/parser.go:513-524`), and
`a.b.M()` is looked up as a bare package function. The 2026-07-19 change deferred methods as needing type checking,
yet the coverage contract in `openspec/specs/code-call-graph/spec.md` says "Go — direct and method calls
(existing)". An agent reads "0 dependents" as "safe to change"; for a method that is the wrong answer.

A second defect rides along: `a.b.M()` and `f().M()` look `M` up among the caller's package functions
(`parser.go:515`, `:580`), so a package function that happens to share the method's name gets a wrong edge.

## What Changes

- The Go parser types a call's receiver from **declarations it can already see**, as Java does: the method
  receiver, parameters, `var x T`, `x := T{}` / `&T{}` / `new(T)`, `x := F(...)` where `F` is an in-tree function
  with a declared named result at that position, and struct-field chains (`c.natsClient.M()`), same package or
  in-repo import. The edge is emitted only when that type's package declares `M` on it, or on a type it embeds.
- Interface-typed, external, generic and otherwise untyped receivers emit no edge, never a guess.
- A selector call never falls back to a same-named package function.
- The coverage contract, `docs/design/code-edges-by-language.md` and the `code_impact` tool description say which
  Go method calls resolve and that calls through interfaces do not.
- Acceptance: the five #532 methods gain their callers when semengine at the pinned version is parsed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Go method callers come from what the code declares, not from a compiler.** Most method calls in ordinary Go gain
  callers after the next reindex; a call whose receiver type is never written down nearby stays without one.
- **A method reached through an embedded struct counts as the embedded type's method,** using Go's own rule that
  the shallowest one wins; two at the same depth give no edge.
- **Calls through an interface give no edge.** `code_impact` on the concrete method will not list callers that only
  hold the interface, and the tool's description says so.
- **The impact answer explains its Go limits in the tool description and docs,** not in a new field on each reply.

## Non-goals

- Type checking with `go/types`, method-return chains (`x.F().M()`), range and type-switch variables, generics.
- Edges to interface methods or to every implementer of an interface.
- Other languages; the fusion and MCP wire shapes.

## Consumers

SemTeams and SemDragon agents through `code_context` / `code_impact`; the scorecard's Go questions.
