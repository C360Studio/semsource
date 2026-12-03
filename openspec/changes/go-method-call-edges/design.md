# Design

## Context

- Calls are walked in `extractFunctionCalls` (`source/ast/golang/parser.go:484-534`). A bare ident callee resolves
  through `callNameToEntityID` to a package function (`:580`). `x.M()` where the parser resolved `x` in-file
  (`x.Obj != nil`, `:513`) is appended as the raw `"x.M"` (`:524`), which matches no entity and is dropped. `x.M()`
  with `x` unresolved goes to the import map and, when `x` is no import, returns the raw name (`:568`).
- `a.b.M()` and `f().M()` take `name = fn.Sel.Name` (`:515`) and then the bare-name package-function lookup
  (`:580`): a package function named `M` in the caller's package becomes a wrong edge.
- A method's entity ID is `NewScopedCodeEntity(..., TypeMethod, [receiverType], name, methodFile)`
  (`parser.go:284-295`): scoped by the receiver's bare type name and built against the file declaring the method,
  which may differ from the file declaring the type.
- `packageScan` (`source/ast/golang/imports.go:62-141`) parses each package directory once, cached behind a
  name+size+mtime signature, and harvests types and `Recv == nil` functions (`:127-133`); methods are skipped.
  `inRepoImportDir` (`gomod.go:81`) maps an import path to an in-root package directory.
- The go/ast object resolution `ParseFile` already runs gives each in-file local ident an `Obj` whose `Decl` is the
  declaring `*Field` (receiver, parameter), `*ValueSpec` (`var`) or `*AssignStmt` (`:=`).
- The #532 call sites: `kv.UpdateWithRetryRead` (receiver), `c.setupJetStreamConsumer` (receiver),
  `c.entityBucket.UpdateWithRetryRead` and `s.index.UpdateWithRetryRead` (fields typed `*natsclient.KVStore`),
  `c.natsClient.RequestClassified` (field typed `*natsclient.Client`); `r.requester.RequestClassified` is an
  interface field. Checked at the semengine pin in `go.mod`.

## Goals / Non-Goals

Goals: a Go method call whose receiver type is declared in reach emits an edge byte-matching the method's ID; no
call ever gets a wrong edge. Non-goals: see the proposal.

## Decisions

### D1 Where the receiver's type comes from: declarations (option A, recommended)

- **A. Declarations, as Java does.** Read the receiver ident's `Obj.Decl`; extend `packageScan` with method tables
  (type → method → file), struct field types (with each field's import path resolved in its own file), embedded
  fields, and named result types of package functions. About 300 lines in `source/ast/golang/`; per-file parsing and
  the cache stay as they are. Misses untyped forms (D2 lists them); forecloses nothing, B can replace it later.
- **B. `go/types` per package** with an importer that type-checks in-repo packages from source and stubs external
  ones. Most precise for typed expressions, but every expression touching an external type is invalid without
  module sources, which repo clones in the container lack; a watch edit re-checks the package and its importers.
  A different cost tier, as the 2026-07-19 design said.
- **C. Disclose only.** Correct the contract and the tool text, emit nothing new. Cheapest; leaves #532's methods
  at zero callers.

Adopter seam: none beyond reindexing; edges use `code.relationship.calls`. Doing nothing keeps the false contract.

### D2 Which declarations type a receiver (recommended: the list below)

Receiver and parameters; `var x T`; `x := T{}`, `&T{}`, `new(T)`, `pkg.T{}`; `x := F(...)` and `x, err := F(...)`
where `F` is an in-tree package function (same package or in-repo import) whose result at that index is a named
type; then any chain of struct fields from such a value (`c.natsClient.M()`). Pointers are stripped. The smaller
option, receiver and parameters and fields only, misses the constructor pattern (`kv, err := natsclient.New(...)`),
common in Go; the larger one, method-return chains and range variables, needs result tables for methods and
element types, deferred until a measured miss asks for it.

### D3 Promoted methods: walk embedded fields (recommended) or own type only

Go selects the shallowest embedded declaration and rejects ties at one depth, so a breadth-first walk over embedded
struct fields, dropping a tie, is exact, with a depth bound of 8 and a visited set. The walk gives no edge when, at or
above the winning depth, it meets an embedded type it cannot see (external or undeclared, which may declare `M`) or
a field named `M`. Own-type-only drops every call to a promoted method, which mixin-style structs use heavily.

### D4 Interface and external receivers: no edge (recommended)

A receiver whose declared type is an interface, an external type, a type parameter, or a type not found emits
nothing. An edge to the interface type, or to every implementer, would be a guess (rule: fewer edges, more
determinism, `2026-08-12-call-graph-completeness`). The cost: callers that hold only an interface are absent from
the concrete method's impact; D5 discloses it.

### D5 Disclosure: description and docs (recommended), or a per-reply field

Recommended: the coverage contract names the Go forms; `docs/design/code-edges-by-language.md` gets a Go section;
the `code_impact` description adds one clause that Go calls through interfaces are not resolved
(`processor/mcp-gateway/component.go:97`, pinned by `TestCodeImpactDescriptionNamesDependents`). A per-node
`coverage` field changes the fusion wire shape and SemEngine-side facets; out of proportion here.

### D6 Selector calls never fall back to package functions

`a.b.M()` and `f().M()` resolve through D1-D3 or emit nothing; the bare-name lookup at `:580` serves only bare
ident callees. A fix, not a choice.

## Risks / Trade-offs

- A shadowed receiver (`c := other; c.M()`) is handled by `Obj`, which tracks scope; a sibling-file package `var`
  has no `Obj` and stays inert. Dot imports and cgo stay inert.
- Scan cost: method and field tables add to the per-directory scan, still once per directory per signature.
- New edges change `code_impact` answers for Go; the scorecard's Go questions are re-run in tasks.

## Migration Plan

Additive. Edges appear on the next parse of each file; no identity change, no reseed. Rollback is a revert.

## Open Questions

- None blocking beyond D1-D5. Recommendation for each is marked above.
