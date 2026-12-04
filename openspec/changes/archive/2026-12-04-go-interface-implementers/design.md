# Design

## Context

- `extractTypeSpec` (`source/ast/golang/parser.go:361`) builds struct, interface and other type entities; nothing
  sets `Implements` for Go. The fusion lens maps `code.relationship.implements` to `implemented_by`
  (`source/fusion/lens/code/code.go:88`).
- `typeNameToEntityID` (`parser.go:630`) resolves a bare type name through `packageTypes`; a qualified `pkg.T`
  always becomes `external:<import path>.T` (`:644`). `packageScan.types` keeps the first declaration of a name
  before checking package membership or build constraints, so `t_linux.go` and `t_windows.go` both declaring `T`
  leave it pointing at whichever is read first.
- #532 hardened the scan's own-package evidence (`imports.go:220-330`): `methods[type][name]` is a relPath only when
  one unconstrained file of the directory's own package declares the method (else `""`); `ambiguousTypes` marks a
  type declared twice or in a constrained file; `resolveQualifier` (`methods.go:96`) binds a qualifier by explicit
  alias or an in-repo package's declared name, or refuses; `admitsDir`/`admitsFile` keep lookups to what is published.
- The sweep republishes a file when `parseFingerprint` (`processor/ast-source/resolution.go:54`) changes; it hashes
  entity IDs and `Calls` only. `dropFoldedTargets` (`:189`) filters `Calls` only.
- Graphable at `C360Studio/semengine@779f1c1a` declares `EntityID() string` and `Triples() []message.Triple`
  directly; its three concrete implementers declare both methods directly and their packages import `graph`.

## Goals / Non-Goals

Goal: an `implements` edge only where the supported declarations prove it, and a qualified type reference upgraded
only where its target is certain; every other case is base's output. Non-goals: see the proposal.

## Decisions

### D1 Source of implementers: declared methods (A, ruled)

Compare the methods declared directly on a type with a candidate interface's methods. B, `var _ I = T{}` lines
only, finds none for Graphable; C, `go/types`, needs module sources clones lack (#532 D1 B).

### D2 Candidate interfaces: own package plus imported in-repo packages (A, ruled)

A type is checked against interfaces of its own directory and of each admitted in-repo directory that
`resolveQualifier`'s import resolution reaches from an import of a production file of its package, using the
existing per-directory scan. No repository-wide index. Candidacy limits recall only.

### D3 Supported declarations (ruled)

- **Type `T`:** non-generic, not an interface, with one unconstrained own-package declaration (the scan's existing
  ambiguity evidence); its methods are `methods[T]` entries with a non-empty relPath, value or pointer receiver.
  No promotion.
- **Interface `I`:** non-generic, one unconstrained own-package declaration in an admitted, published file, and
  every element an explicitly declared method; at least one. Any embedded interface or type-set element skips
  `I` whole: no recursive method-set assembly. (An embedded `b.Sealed` contributes `seal()` with `b`'s identity, so
  a local `seal()` cannot satisfy it.) An unexported method name matches only when `T` and `I` share a directory.
- **Edge:** on `T`'s entity, to `I`'s definition ID, when every method of `I` is in `T`'s table with a matching
  signature (D4).

### D4 Signature comparison (strict binding, ruled)

Parameter and result lists compare pairwise in each declaration's own file (names ignored; `a, b string` is two
`string`s). Each type normalizes to a canonical string, or the whole signature is unsupported and the pair gives
no edge:
- bare `N` with one unconstrained own-package declaration in its directory → `dir.N`; a name the package does not
  declare that is a predeclared type → `N`; anything else (ambiguous, constrained, unknown) → unsupported;
- `q.N` bound by `resolveQualifier` to an admitted in-repo directory where `N` has one unconstrained own-package
  declaration → `dir.N`; bound by an explicit alias to an external path → `path.N`; unbound → unsupported;
- `[]E` with `E` one of the above. Pointers, maps, arrays, channels, function and literal types, variadics and
  generic instantiations are unsupported until a named case needs them.

### D5 Qualified type references: upgrade only when certain

In `typeNameToEntityID`, a qualified `q.N` upgrades to `NewCodeEntity(kind, N, defRel)` only when
`resolveQualifier` binds `q` to an admitted in-repo directory whose own-package scan has one unconstrained
declaration of `N` in a file `admitsFile` publishes. The scan records that declaration's file and kind beside the
existing ambiguity evidence; no build-file selector is added. In every other case the existing lookup runs
verbatim, including its `external:` marker and raw-name fallback. This also serves `Embeds`, `Parameters` and
`Returns`, which share the function.

### D6 Convergence and folding

`parseFingerprint` hashes `Implements`, `References`, `Embeds`, `Parameters` and `Returns` beside `Calls`, so a
sweep republishes a file whose cross-file resolution changed (an interface that gains a method drops its stale
edges within `index_interval`, default 60s). A watch edit to the interface alone does not reparse its implementers;
that lag is a marked shortcut. `dropFoldedTargets` filters `Implements`, `References` and `Embeds` as it does
`Calls`.

### D7 Disclosure

The `code_impact` description (`processor/mcp-gateway/component.go:97`, pinned by
`TestCodeImpactDescriptionNamesDependents`) adds that Go `implemented_by` is partial (declared methods only).
`docs/design/code-edges-by-language.md` fills Go's Implements cell and names the supported and dropped forms.

## Acceptance (task 5.1)

A go/types program loads every non-test package of `C360Studio/semengine@779f1c1a` and fails on any load error or
package/type diagnostic. It records the Go version and build context (GOOS, GOARCH, CGO_ENABLED, tags) and the
revision, then lists every in-repo pair (named non-interface type, non-generic nonempty interface) where `T` or
`*T` implements `I`, keyed by both full package paths and type names, before any classification. The parser's
run maps each emitted `implements` edge to its source and target declarations; an unmappable or ambiguous endpoint
fails. Pass: emitted-minus-oracle is empty, and `ContainerEntity`, `HarnessEntity`, `StoredMessage` →
`graph.Graphable` are emitted. Recall is reported, not gated.

## Risks / Trade-offs

- Precision holds for the supported forms within the current limits: #562 (colliding file IDs can attribute a
  target to the surviving package) and #563 (a raw-string cgo import counts its file as unconstrained) apply to
  these edges as to method calls. The corpus check covers one revision and build context; focused fixtures cover
  the sealed-interface and competing-declaration cases.
- Recall is partial; the description says so.
- A stale edge lives up to one sweep after an interface-only watch edit (D6).
- New edges change Go `code_impact` answers; the scorecard's Go questions are re-run.

## Migration Plan

Additive. Edges appear on the next parse of each file; no identity change, no reseed. Rollback is a revert.

## Open Questions

- None. D1-D7 follow the judge's ruling of 2026-12-04 (PR #564, comment 7419841018).
