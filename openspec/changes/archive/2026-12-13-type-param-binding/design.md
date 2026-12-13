# Design

## Context

- Approved at `sha256:cdd9d86b60d9` and implemented at `e0b339d`: type-parameter names in scope give no edge in Go
  (`typeParamNames`), Java (`typeVarsAt` over `typeVarBounds`), TypeScript and Python (`typeParamsInScope`), plus a
  module-level Python `typing` TypeVar while active. Those decisions stand: no inert marker for a bound use; the
  beta.13-procedure reset at beta.18 (#674, comment 7676565739) corrects stores; TypeVar per the judge's ruling.
- Go local names: `typeNameToEntityID` (`source/ast/golang/parser.go`, local branch) takes
  `packageTypes(filePath)[name]`, the first type of that name in the directory scan. `harvest` fills `types` from
  every scanned file, whatever its package clause or build constraint (`imports.go`, `entry.types`); the scan skips
  `_test.go` files. `extractFunction` sets `Receiver` through the same call. So a method in an external test
  package (`package fix_test`) binds to production `T`, and `impl_linux.go` binds to `impl_darwin.go`'s
  `Platform` (#691 round-2 record, reproduced with `ParseDirectory`). Fields, parameters, results, embeds, aliases
  and var types share the path.
- `buildConstrained` (`buildconstraint.go`) already recognizes `//go:build`, `// +build`, `import "C"` and
  `_GOOS`/`_GOARCH` file-name suffixes; the method and field tables already refuse constrained declarations.
- Java and Python set `Receiver` to the enclosing class's own ID; TypeScript sets none. Only Go misbinds receivers.
- Read paths for these predicates (audited at `39a503e`): the engine's relations, paths and closure facets and
  incoming graph edges read `Neighbors` (SemEngine `b4def727267a` `engine_facets.go:255`, `engine_lens.go:466`,
  `engine_graph.go:139-178`); outgoing graph edges come from the hydrated seed's triples (`graphNodeFor`,
  `edgeTarget`, `engine_graph.go:264-280`), not `Neighbors`; the workbench sends `want: ["graph"]`
  (`ui/src/lib/api/graph.ts:18-22`). MCP `code_context`, `code_impact`, `code_search` and `doc_context` go through
  code-context. Ranking gives these predicates no salience weight (`source/ast/vocabulary.go:151-164`). Doc links
  read a Go method's `receiver` for its scope (`source/doclink/doclink.go:202`). MCP `graph_search` (path hint) and
  the UI profile's GraphQL are SemEngine's raw graph, which shows stored triples, these included, already on main.
- Java nested and inherited member types and Python module rebinding, class-body names and postponed annotations
  also misbind signature types (judge rulings 7677006917 and 7677087210, reproduced); the owner's "#718: option A"
  moves them to #717, so their three roles stay unwalked here.
- The code lens (`source/fusion/lens/code/code.go`, `Edges`) walks calls, containment, extends, implements,
  references, embeds and mentions. A lens only declares `EdgeSpec`s (`semengine pkg/fusion/lens.go:125-186`), so a
  binding fix must be in the stored triples. `listDependents` derives roles from the lens (`impactRoles`), so new
  specs need no gateway code. `listDependents` reads `c.graph` directly; the engines read
  `repositoryClient{linkVisibilityClient{c.graph}}` (`processor/code-context/component.go`). `linkVisibilityClient`
  (`doclinks.go`) already drops one predicate's edges in `Neighbors` before the engine sees them. PR #691 at
  `e0a951a` held all three specs, the note text and their tests; its count table (comment 7671449094) measured each
  role per language.

## Goals / Non-Goals

Goal: correct Go binding, then a Go type's methods, parameter users and returners as its dependents.

## Decisions

### D1 Go local-type rule, every edge kind (recommended)

`typeNameToEntityID`'s local branch becomes `localTypeTarget(name, filePath)`:
1. A top-level type of that name in the file being parsed: that file's ID and kind.
2. Else, only when the file's package clause equals the scan's package name, the declarations of that name in the
   package's own compiled files whose build constraint is empty or equal to the file's (D2): exactly one gives its
   ID and kind.
3. Else `""`: the caller appends no edge (`Receiver` stays empty).
Rejected: receivers only (the lens would walk the same wrong signature targets); keeping the current-file inert
fallback for step 3 (a later declaration of that name turns it into a wrong edge, as the approved D1 for type
parameters says).

### D2 Constraint compatibility (recommended)

A file's constraint key is its normalized `//go:build` expression (or `// +build` lines), its `_GOOS`/`_GOARCH`
file-name suffix and whether it imports `"C"`. Equal keys are compatible; an empty key is compatible with every key.
Rejected: refuse every constrained candidate (loses `impl_linux.go` → `types_linux.go`); evaluate for a platform.

### D3 Walk receiver and signature edges from Go sources only (recommended)

The lens declares `receiver`, `parameter` and `returns` with nil `Facets` (#691 `e0a951a`). Apply one Go-source rule
to the three predicates. Filter Neighbors for both engines and listDependents as proposed. Before returning a graph
projection, apply the same rule to its directed edges using each edge's source. Preserve other edges, evidence and
truncation. The rule: an edge of these predicates is kept only when its source (the triple's subject: the queried ID
of an outgoing `Neighbors` read, an incoming read's target, a projected `GraphEdge.Source`) is a `golang` ID, the fourth
of its six segments; no entity is read. A `goSignatureClient` wraps `c.graph` once, under the engine chain and
`listDependents`; `filterGraph` runs on the engine response in `component.go` before it is returned. Rejected: stop
the other parsers storing the three predicates (loses data #717 restores); a Go-only predicate (vocabulary change).

### D4 Note text

`goTypeUseNote`: "This index links a Go type from type declarations, package-level variable and constant types, and
function signatures and receivers in the same module, so it can omit functions that build or convert it in their
bodies, map, channel, function, generic and variadic types that use it, uses it cannot bind to one declaration
across build variants or test packages, and references from another module." `complete` keeps #711's row (false).
`goInterfaceNote` is unchanged: `extractTypeName` has no ellipsis case and reduces a map to `map`, so
`F(xs ...I)` and `F(m map[string]I)` still give no edge.

### D5 Ship together; K1 parser-side (recommended)

One PR. K1 (`marshalManifest` returns `ManifestPayload`) is asserted on the parsed
semsource tree at the inventory pin through `listDependents`, without a stack; the live inventory is #674's.

### Adopter seam

MCP clients see three new roles on Go seeds in `dependents.entries[].role` and `code_context` relations; a client
that ignores unknown roles loses nothing. Go impact counts rise. A store not reset walks its old wrong Go edges.

## Risks / Trade-offs

- Go closures grow (semengine `Client` +381 direct dependents at #691) and can hit the engine's caps sooner
  (`impact.truncated`). The Go counts are rerun with the fixed parser (task 4.3).
- Java and Python classes gain no methods until #717; the filter is the only seam that must change then.
- A new code-lens consumer that skips the rule would walk misbound Java and Python edges; code-context is the only
  one today (`component.go`). SemEngine's raw surfaces (`graph_search` paths, GraphQL) keep showing stored Java and
  Python triples, as on main, until #717 fixes them; they assign no role.
- D1 leaves an ambiguous Go method with no `receiver`: its doc-link scope falls back to `belongs_to`, as for a
  function.
- D1 step 2 drops edges a type in a sibling `_test.go` file would have given an external test package; inert today
  anyway unless names collide.
- Without the reset, the new specs walk wrong stored edges: the release note on #674 makes the reset part of the
  upgrade.

## Migration Plan

Parser and lens ship in one release; adopters keeping a store run the beta.13 procedure (#674), which clears old
type-parameter, receiver and signature triples alike. Rollback is a
revert plus the same reset. #712's checked edges later carry these roles for Go.

## Open Questions

- D1, D2, D3 and D5, each with its recommended option; one approval rules on all of them.
