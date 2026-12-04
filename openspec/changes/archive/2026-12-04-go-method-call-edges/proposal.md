# Go method calls produce caller edges

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:512b3ae8c3a7

Track: design (adds `code-call-graph` Requirements and corrects its per-language coverage contract). Revised to the
judge's ruling of 2026-12-03 on PR #546 (comment 7379684527).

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

- The Go parser starts from the enclosing method's receiver or an explicitly typed parameter, follows explicitly
  declared struct fields in the same package or an in-repo import, and uses the existing package scan and import
  resolution to find the file declaring the method, emitting the method's definition ID. Only a field or method
  declared directly on the current type resolves; a selector that needs promotion is dropped.
- An interface, external, generic, ambiguous or otherwise unsupported receiver yields no method edge.
- Package-qualified function calls keep resolving. An unresolved method selector never reaches a same-named package
  function. Resolved calls are deduplicated by target, so two receivers spelled alike can reach distinct methods.
- The coverage contract and `docs/design/code-edges-by-language.md` name the supported forms; the `code_impact`
  description tells agents Go method coverage is partial, including calls through interfaces and promoted methods.
- Acceptance: parsing `C360Studio/semengine@779f1c1a`, #532's measured revision, gives the five caller sites in
  `tasks.md` 4.1.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Go method callers come from what the code declares, not from a compiler,** and only from a method's own
  receiver, its parameters, and the fields they declare. A call on a local variable stays without a caller edge.
- **Only methods declared on the receiver's own type count.** A method reached through an embedded struct gives no
  edge.
- **Calls through an interface give no edge.** `code_impact` on the concrete method will not list callers that only
  hold the interface.
- **The impact tool's description says Go method coverage is partial,** naming interfaces and promoted methods; the
  reply shape does not change.

## Non-goals

- Type checking with `go/types`; local-variable receivers (initializers, `new`, function results); promoted methods;
  method-return chains; range and type-switch variables; generics.
- Edges to interface methods or to every implementer of an interface.
- Other languages; the fusion and MCP wire shapes.

## Consumers

SemTeams and SemDragon agents through `code_context` / `code_impact`; the scorecard's Go questions.
