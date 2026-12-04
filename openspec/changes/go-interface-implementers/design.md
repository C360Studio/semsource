# Design

## Context

- `extractTypeSpec` (`source/ast/golang/parser.go:361`) builds struct, interface and other type entities; nothing
  sets `Implements` for Go (Java and TS fill it from `implements` clauses). The fusion lens maps
  `code.relationship.implements` to `implemented_by` (`source/fusion/lens/code/code.go:88`).
- `typeNameToEntityID` (`parser.go:630`) resolves a bare type name through `packageTypes`; a qualified `pkg.T`
  always becomes `external:<import path>.T` (`:644`), in-repo or not. Package-qualified function calls already
  resolve in-repo (`callNameToEntityID`, `:563-614`).
- #532 hardened the per-directory `packageScan` (`imports.go:89`): `methods[type][name]` is a relPath only when one
  unconstrained file of the directory's own package declares the method (else `""`), `ambiguousTypes` marks a type
  declared twice or in a constrained file, `resolveQualifier` (`methods.go:96`) binds a qualifier the compiler's
  way or refuses, and `admitsDir`/`admitsFile` keep lookups inside what the walk publishes.
- The sweep republishes a file when `parseFingerprint` (`processor/ast-source/resolution.go:54`) changes; it hashes
  entity IDs and `Calls` only. `dropFoldedTargets` (`:189`) filters `Calls` only.
- Oracle (go/types, `golang.org/x/tools/go/packages`) over `C360Studio/semengine@779f1c1a`, non-test packages:
  75 non-generic method-only interfaces, 158 (named non-interface type, interface) pairs where `T` or `*T`
  implements. Classified by what declarations show: 60 reachable under D1-D4; 34 need a stdlib qualifier (D4);
  45 outside candidacy (D2); 12 need promotion; 4 embed an external interface; 3 name an external module's type.

## Goals / Non-Goals

Goal: an `implements` edge only where the declarations prove it, so output can add true edges and never a false
one; in-repo cross-package type references resolve. Non-goals: see the proposal.

## Decisions

### D1 Source of implementers: declared method sets (A, recommended)

- **A. Match declared methods.** For each named type `T`, compare the methods declared directly on `T` with each
  candidate interface's method set, by name and normalized signature (D4). Reuses #532's tables; no build rule.
- **B. Compile-time assertions only** (`var _ I = (*T)(nil)`): sound by the compiler, but semengine has none for
  Graphable (`git grep`), so #533 stays at zero.
- **C. `go/types`:** repo clones lack module sources (#532 D1 B); every external type is invalid.

### D2 Candidate interfaces: own package plus imported in-repo packages (A, recommended)

`T` is checked against interfaces declared in its own directory and in each admitted in-repo directory bound by an
import of a production file of its package (the import set rides on the cached scan). B, a repo-wide interface
index, breaks this capability's "per-directory, no whole-project index" rule and rescans on every edit. Candidacy
only limits recall; correctness rests on D3-D4. Graphable's implementers' packages each import `graph`.

### D3 Method sets, read strictly

- `T`: a type declared once in an unconstrained own-package file (`!ambiguousTypes`), non-generic, not an
  interface; its methods are `methods[T]` entries with a non-empty relPath (value or pointer receiver: `T` or
  `*T` implements, and the edge is on `T`'s entity). No promotion through embedded fields.
- `I`: non-generic, declared like `T`, at least one method. Its set is its own methods plus each embedded
  interface's set, expanded recursively when that interface is in-repo and itself readable (cycle guard). A
  type-set element (`~int`, a union, an embedded non-interface), an external or unreadable embedded interface, or
  two same-named methods with different signatures make `I` unreadable: it gets no implementers.
- An unexported method name matches only within one package (`T` and `I` in the same directory).
- `T`'s method table records each method's declaration (receiver-less `FuncType` plus its file's imports) so D4
  can normalize it; the cache signature and selection rules are #532's, unchanged.

### D4 Signature identity: strict binding (A, recommended)

Two signatures match when parameter and result types match pairwise (names ignored, `a, b int` is two `int`s,
variadic only matches variadic). A type normalizes to a canonical string in its own file's context:
- bare `N`: a type of the file's package (`packageScan(dir).types`, checked first, so a package type shadowing a
  predeclared name wins) → `dir.N`; else a predeclared type (`any` canonicalized to `interface{}`); else fail;
- `q.N`: `resolveQualifier` unchanged → an admitted in-repo directory → `dir.N`, an aliased external path →
  `path.N`; an unaliased external import does not bind → fail;
- `*E`, `[]E`, `[lit]E`, `map[K]V`, `chan E` (with direction), `func(...)`, parentheses: structural; an empty
  `interface{}`; anything else (struct or non-empty interface literal, generic instantiation, a non-literal array
  length) → fail. A failed method means no edge.
- **B (not recommended here):** bind an unaliased import whose first path element has no dot to its last segment
  (not `vN`). +34 measured pairs, but a new package-name rule — the trap #532 spent rounds on. Follow-up issue,
  gated on A's measured precision.

### D5 Cross-package type references

In `typeNameToEntityID`, before base's lookup, a qualified `q.N` that `resolveQualifier` binds to an admitted
in-repo directory whose scan declares `N`, in a file `admitsFile` publishes, resolves to
`NewCodeEntity(kind, N, defRel)`, the ID the definition builds (first declaration wins, as for function calls).
Every other case falls through to base's code unchanged, so its output is base's byte for byte. This also serves
`Embeds`, `Parameters` and `Returns`, which share the function.

### D6 Convergence and folding

`parseFingerprint` hashes `Implements`, `References`, `Embeds`, `Parameters` and `Returns` beside `Calls`, so a
sweep republishes a file whose cross-file resolution changed: an interface that gains a method drops its stale
`implements` edges within `index_interval` (default 60s). A watch edit to the interface alone does not reparse
its implementers; that lag is a marked shortcut. `dropFoldedTargets` filters `Implements`, `References` and
`Embeds` as it does `Calls`; #562's ID-only holes apply to them alike and stay in #562.

### D7 Disclosure

The `code_impact` description (`processor/mcp-gateway/component.go:97`, pinned by
`TestCodeImpactDescriptionNamesDependents`) adds that Go `implemented_by` is partial (declared methods only).
`docs/design/code-edges-by-language.md` fills Go's Implements cell and names the dropped forms.

## Risks / Trade-offs

- Recall 60/158 on semengine; the description says partial. D4 B and promotion are measured follow-ups.
- Cost: per parsed type, one scan per candidate directory (already cached) and a normalization per method.
- A stale edge lives up to one sweep after an interface-only watch edit (D6).
- New edges change Go `code_impact` answers; the scorecard's Go questions are re-run.

## Migration Plan

Additive. Edges appear on the next parse of each file; no identity change, no reseed. Rollback is a revert.

## Open Questions

- D1, D2 and D4 carry recommended options above; approving accepts them.
