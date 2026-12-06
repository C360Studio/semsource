# Design

## Context

- Binding scope: the owner's ruling of 2026-12-06 on PR #587
  (https://github.com/C360Studio/semsource/pull/587#issuecomment-7457712927) — "#576 cross-repo linking": link
  callers in another indexed repository, not only disclose them; #581's body is the problem statement and its
  acceptance (semsource's `component.go:283` among `SubscribeForRequests` dependents on the mini) stands.
- Each `repo` source spawns its own `ast-source` component (`internal/sourcespawn/sourcespawn.go:426`); the mini
  runs six (`deploy/dogfood/sem.json`). Each watch path builds one parser per language with the deployment
  authority, its scoped system slug and its root (`processor/ast-source/component.go:350-384`), and installs that
  path's admission rules (`resolution.go:150-157`: excluded/hidden dirs, nested git roots, per-file symbol cap,
  asset guard). `parseMu` serializes a path's parsers (`component.go:70-75`); `foldedIDs` under `foldMu` holds the
  IDs its last pass minted but did not publish (`component.go:78-81`, `resolution.go:165-210`).
- Go function calls: `callNameToEntityID` (`source/ast/golang/parser.go:571`) maps `pkg.Func` through
  `inRepoImportDir` (`gomod.go:97`, the caller's nearest module only) and `packageFuncs`; anything else becomes
  `external:<import path>.<name>` (`parser.go:597`), which matches no entity.
- Go method calls: `resolveMethodCall` (`methods.go:288-345`) walks a typed receiver/parameter through declared
  fields; each hop's package comes from `typeDir` → `resolveQualifier` → `methodImportDir` (`methods.go:96-136`,
  `gomod.go:113`), which refuse anything outside the caller's module, so `c.client.SubscribeForRequests` (field
  `client *natsclient.Client`, `processor/code-context/component.go:90`) emits nothing. The target ID is
  `ast.NewScopedCodeEntity(authority, "golang", project, TypeMethod, [type], name, defFile)`.
- Fingerprints include call targets, and every full reindex reparses and republishes a file whose targets changed
  (`resolution.go:81-120`, `component.go:741-760`, `index_interval` default 60 s, `config.go:112`).

## Goals / Non-Goals

Goal: the dogfood call, and every Go call shape the resolver confirms in-repo, links to the other indexed
repository's entity. Non-goals: see the proposal.

## Decisions

### D1 Parse-time resolution against the other checkout (recommended)

A package location becomes (lookup parser, repo-relative dir) instead of a dir in the caller's root. When
`inRepoImportDir`/`methodImportDir` decline an import path, the resolver asks the peer table (D2) for the one
repository whose root `go.mod` module path equals or prefixes it; the remainder maps to a dir in that root,
which must lie in that root module (no nested `go.mod` between, as `methodImportDir` requires in-repo). Package
scans, qualifier binding (an unaliased import binds the package name the peer's scan reads, never a guess from the
path), field hops and method lookup then run on the peer's lookup parser, and the edge target is minted with the
peer's authority, scoped system and defining file — the same call the peer's own parser makes, so the ID
byte-matches the published definition. Nothing is aliased or rewritten; an ID the peer would not mint gives no edge.
Rejected: query-time matching (method calls on another module's type leave no marker to match, and the graph
indexes incoming edges by entity ID, not by literal); a post-ingest linker (a second writer of edges for entities
it does not own, with its own retraction lifecycle).

### D2 Peers from the running AST sources (recommended)

`processor/ast-source` keeps one in-process peer table keyed by deployment authority. A watch path whose
languages include Go registers at `Start` (root, scoped system, root module path, its `admitsDir`, file admission
and a read of `foldedIDs` under `foldMu`) and deregisters at `Stop`. Each consumer path builds its own lookup-only
Go parser per peer (`CreateParser("go", …)` plus the peer's admission closures, which read only config and disk),
used under the consumer's `parseMu`, so no parser instance is shared across goroutines. A peer whose module path
is claimed by two registered paths, or equals the consumer's own, is not used. Rejected: a boot-time peer list
from the composition root (misses sources added while running, the flaw the first judge ruling named for #576).

### D3 Scope: Go function and method calls (recommended)

`pkg.Func` calls and the method chains `resolveMethodCall` confirms. Whatever receiver typing #577 adds (PR #586,
locals typed by declarations) composes through the same package-location seam: a local typed from a peer
function's declared result resolves its method on the peer. Neither change needs the other for its acceptance.
References, implements, embeds and extends, and other languages, are a follow-up issue.

### D4 Version and absent symbols (recommended)

Links are by import path and symbol name against the peer's checkout; the caller's `go.mod` require/replace is
not read. `code_impact` marks every dependent whose `repository` differs from its seed's with
`"linked_by": "import_path_and_symbol"` (computed at page time from the two system segments; only this mechanism
mints cross-system edges). A symbol absent from the checkout, in a dir or file the peer does not publish, in
competing build-variant files, or in the peer's `foldedIDs`, gives no edge. After the peer changes, the caller's
edges converge at its next full reindex (60 s for a watched source, `sourcespawn/components.go:114-117`); a
one-shot snapshot source keeps the links its single pass found.

## Risks / Trade-offs

- Staleness: between a peer change and the caller's next reindex an edge can point at a symbol the peer removed
  (inert: no such entity) or miss one it added.
- A pinned older API is linked to today's symbol of the same name; `linked_by` is the only signal.
- Reindex cost grows by the peer packages a caller imports (scans are memoized per pass).
- Overlap with PR #586 in `source/ast/golang/methods.go`: whichever lands second rebases onto the seam.

## Migration Plan

New edges only; no identity change and no reseed. Existing deployments gain links at the first reindex after
upgrade. Rollback is a revert (the next reindex republishes callers without the edges).

## Open Questions

- D1-D4 above, each with its recommended option. Approving accepts all four.
