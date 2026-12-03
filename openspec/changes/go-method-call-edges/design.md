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
- Calls are deduplicated by the callee's spelling (`seen[name]`, `parser.go:518-519`), so two receivers spelled alike
  in one body, shadowing each other, would collapse to one target.
- The #532 caller sites at `C360Studio/semengine@779f1c1a` (the measured revision; the `go.mod` pin `b4def727267a`
  declares neither `armDeadline` nor `Manager.Started`): `graph/embedding/storage.go:264` `s.index.UpdateWithRetryRead`
  (receiver → field `*natsclient.KVStore`); `gateway/graph-gateway/resolve.go:72` `c.natsClient.RequestClassified`
  (receiver → field `*natsclient.Client`); `processor/rule/evaluation.go:144` `e.armDeadline` (receiver);
  `service/component_manager.go:198` `deps.Manager.Started` (parameter `*Dependencies` → field `*config.Manager`);
  `processor/graph-ingest/consume.go:33` `c.setupJetStreamConsumer` (receiver). All five need only a receiver or a
  parameter, declared fields, and no promotion.

## Goals / Non-Goals

Goals: a Go method call on a receiver or parameter, through declared fields, emits an edge byte-matching the
method's ID; no call ever gets a wrong edge. Non-goals: see the proposal.

## Decisions

### D1 Where the receiver's type comes from: declarations (option A, ruled)

- **A. Declarations, as Java does.** Read the receiver ident's `Obj.Decl`; extend `packageScan` with method tables
  (type → method → file) and struct field types (each field's import path resolved in its own file). Use the existing
  package scan and import resolution to locate the method's declaring file and emit its definition ID. Per-file
  parsing and the cache stay as they are; forecloses nothing.
- **B. `go/types` per package.** Most precise, but every expression touching an external type is invalid without
  module sources, which repo clones lack; a watch edit re-checks the package and its importers.
- **C. Disclose only.** Leaves #532's methods at zero callers.

Adopter seam: none beyond reindexing; edges use `code.relationship.calls`. Doing nothing keeps the false contract.

### D2 Which declarations type a receiver (smaller option, ruled)

Start from the enclosing method receiver or an explicitly typed parameter. Follow explicitly declared struct fields
in the same package or an in-repo import. Pointers are stripped. These forms cover the five examples. Local-variable
receivers (`var`, composite literals, `new`, function results) stay outside this change: no demonstrated site needs
them, and they need initializer inference and a package-function result table.

### D3 Promoted methods: own type only (ruled)

Only resolve a field or method directly declared on the current type. Drop a selector that requires promotion: no
embedded-field traversal. None of the five examples requires promotion.

### D4 Unsupported receivers: no edge

An interface, external, generic, ambiguous or otherwise unsupported receiver yields no method edge. An edge to the
interface type, or to every implementer, would be a guess (`2026-08-12-call-graph-completeness`: fewer edges, more
determinism). Callers that hold only an interface are absent from the concrete method's impact; D5 discloses it.

### D5 Disclosure: description and docs, not a reply field

Document supported forms in the coverage spec and `docs/design/code-edges-by-language.md`. Tell agents in the
existing `code_impact` description (`processor/mcp-gateway/component.go:97`, pinned by
`TestCodeImpactDescriptionNamesDependents`) that Go method coverage is partial, including calls through interfaces
and promoted methods. Empty impact answers stay interpretable with the existing reply shape.

### D6 Selector calls never fall back to package functions; dedupe by target

Package-qualified function calls keep resolving. An unresolved method selector (`a.conn.Close()`, `f().Close()`)
emits no edge to a same-named package function; the bare-name lookup at `:580` serves only bare ident callees.
Resolved calls are deduplicated by target identity, not spelling, so shadowed receivers spelled alike can reach
distinct methods.

## Risks / Trade-offs

- Recall: calls on local variables and promoted methods stay without edges; the description says so.
- A shadowed receiver is handled by `Obj`, which tracks scope; a sibling-file package `var` has no `Obj` and stays
  inert. Dot imports and cgo stay inert.
- Scan cost: method and field tables add to the per-directory scan, still once per directory per signature.
- New edges change `code_impact` answers for Go; the scorecard's Go questions are re-run in tasks.

## Migration Plan

Additive. Edges appear on the next parse of each file; no identity change, no reseed. Rollback is a revert.

## Open Questions

- None. D1-D6 follow the judge's ruling of 2026-12-03 (PR #546, comment 7379684527).
