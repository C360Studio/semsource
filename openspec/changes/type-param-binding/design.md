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
- Java `typeRefID` (`java/imports.go`) looks only at the file's top-level kinds (`localKinds`), though nested types
  are emitted with scoped IDs and `collectTypeMembers` records them per scope (`selfByScope`, with `supers`). So in
  `class Server { static class Config {} Config copy(Config c) }` beside a top-level `Config`, the field, both
  signature types and a nested class's use all bind to the top-level one; `Sub extends Base` loses `Base.Node` to a
  top-level `Node` the same way (judge No 2, reproduced).
- Python `typeNameToEntityID` consults the file-wide import map before the local class (`python/parser.go`,
  `imports.go` `lookupBinding`), whatever the source order: after `from .base import Client` and
  `class Client(Client)`, `wrap(x: Client) -> Client` binds to `base.Client`; after `Other = int`, `Other` still
  binds to the import. Nested classes are not entities, so a method's `Config` naming `Server.Config` binds to a
  module-level `Config` (judge No 2, reproduced with the last two cases added).
- The code lens (`source/fusion/lens/code/code.go`, `Edges`) walks calls, containment, extends, implements,
  references, embeds and mentions. A lens only declares `EdgeSpec`s (`semengine pkg/fusion/lens.go:125-186`), so a
  binding fix must be in the stored triples. `listDependents` derives roles from the lens (`impactRoles`), so new
  specs need no gateway code. PR #691 at `e0a951a` held all three specs, the note text and their tests; its count
  table (comment 7671449094) measured each role per language.

## Goals / Non-Goals

Goal: no shadowed or cross-variant binding, then methods, parameter users and returners as dependents.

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

### D3 Walk receiver and signature edges, every facet (recommended)

Walk the three predicates for all facets together with the parser fixes (D1, D2, D6, D7): `receiver`, `parameter`
and `returns` specs with nil `Facets`, as #691 `e0a951a` did. Rejected: relations only (keeps them out of
`code_impact`); Go only (an `EdgeSpec` has no language filter).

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

### D6 Java: nearest enclosing member type first (recommended)

For a bare field, parameter or return type, after excluding type variables: the scope chain from the declaring
type outward (`Server.Inner.Config`, then `Server.Config`), at each level also the member types of that type's
same-file supertypes (from `supers`), via the existing `selfByScope` lookup; the first match gives the scoped ID
built as the definition's. Else the current top-level fallback. Rejected: a second index (the member tables hold it).

### D7 Python: source-order module bindings; class-body names (recommended)

Honor a module class rebinding in the existing source-order walk after extracting the class, preserving the
imported base and resolving later signatures to the local class. The walk keeps each module name's latest binding:
an import gives the import's resolution, a class its local ID, a `typing` TypeVar, `def` or other assignment no
edge. A name not yet bound keeps today's lookup (a forward reference). In a method, a name bound in an enclosing
class body (nested class, assignment, def) gives no edge. Rejected: file-wide precedence either way (loses the base
edge or the local class).

### Adopter seam

MCP clients see three new roles in `dependents.entries[].role` and `code_context` relations; a client that ignores
unknown roles loses nothing. Impact counts rise. A store not reset keeps old wrong edges and now walks them.

## Risks / Trade-offs

- Counts grow most for Java and Python classes (methods); closures can hit the engine's caps sooner
  (`impact.truncated`). The count check is rerun with the fixed parsers (task 4.3).
- A Java member type inherited from another file's supertype is not seen: a same-file top-level type of that name
  still wins (`// shortcut:` in code). Python `from __future__ import annotations` code that uses a name before a
  later rebinding is read in source order, as at runtime without the import.
- D1 step 2 drops edges a type in a sibling `_test.go` file would have given an external test package; inert today
  anyway unless names collide.
- Without the reset, the new specs walk wrong stored edges: the release note on #674 makes the reset part of the
  upgrade.

## Migration Plan

Parser and lens ship in one release; adopters keeping a store run the beta.13 procedure (#674), which clears old
type-parameter, receiver and signature triples alike. Rollback is a
revert plus the same reset. #712's checked edges later carry these roles for Go.

## Open Questions

- D1, D2, D3, D5, D6 and D7, each with its recommended option; one approval rules on all of them.
