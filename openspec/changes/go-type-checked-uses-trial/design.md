# Design

Drafted by the developer run for #712 at `8cf9331` (`claude`, `claude-opus-5-5`, `medium`). #709 D2 B and D3 A are
approved; this settles how the trial is built and reported. `go/packages` claims come from its public documentation.

## Context

- **Where Go is parsed.** ast-source walks a watch path (`processor/ast-source/component.go:1126` `walkPass`) and
  parses one file at a time with the hand parser (`parseFile`, `:1208-1268`), under a per-path lock (`:1240-1249`);
  each `ParseResult` is published per file (`publishParseResult`, `:1274`). A seed is `seedPath` (`:612`); a watch
  edit is `handleWatchEvent` (`:751`). A republish whose content changed reconciles dropped predicates (`:1263-1272`).
- **What the hand resolver drops.** Bodies yield calls only where the symbol is the callee
  (`source/ast/golang/parser.go:566-578`); an implementer links only when every method type has a key, and an
  unaliased external type (`source/ast/golang/implements.go:382-384`) or a channel (`:386-403`, no case) has none.
  Edges target IDs the parser builds from file path, scope and name (`source/ast/entities.go:163-184`); a call into
  another indexed repository maps through the peer's admitted declaration (`source/ast/golang/peers.go:630-645`).
- **Predicates and the lens.** `calls`, `references`, `implements`, `embeds`, `receiver`, `parameter`, `returns`
  (`source/ast/predicates.go:48-55`); the lens walks `calls`, `extends`, `implements`, `references`, `embeds` for
  impact (`source/fusion/lens/code/code.go:99-118`). PR #691 (#655, open) would add the three signature roles.
- **Completeness.** A seed is `complete: true` only when its coverage row records every use; no row does
  (`processor/code-context/dependents.go:244-261`, #711).
- **Runtime image.** `alpine:3.21` plus `ca-certificates git tzdata` (`Dockerfile:27-29`); no `go` command.
  `golang.org/x/tools` is not a dependency today (`go.mod`).
- **The 13 entries.** K1-K3 and K5 (`results/rel-v1/inventory-key.json`): a payload built, returned and registered
  in bodies; K5 is semteams' own copy of the payload, so a semsource-only checker may not link it. H1-H7
  (`inventory-key-I02.json`): implementers of `handler/handler.go`'s `SourceHandler`. E8, E11
  (`inventory-key-I04.json`): a constant used in a constructor body.

## Goals / Non-Goals

Goal: a checked Go index on the entities SemSource already mints, hand resolver as fallback, and a pass/fail report.
Non-goals: other languages, fields, string literals, #715, any row saying "whole", a second image, SemEngine changes.

## Decisions

### D1 Where the checker runs
- **A (recommended).** In ast-source, after the hand pass of a seed or reindex has parsed a Go path: load every
  module under it (`go/packages`, `./...`, syntax and type info for its packages, dependencies from export data),
  then fold the checked edges into the same pass's `ParseResult`s before they publish. One writer per entity; a
  republish carries the edges, so reconcile never drops them. Cost: the pass waits for the load.
- **B.** A separate component that reads entities back and adds edges. Second writer racing every republish and
  reconcile (`component.go:1263-1272`). Adopter seam (both): no new port, payload or setting.

### D2 The shape of checked edges
- **A (recommended).** For each identifier the checker resolves (`types.Info.Uses`, origin of an instantiation) to a
  package-level declaration or method that maps to an entity, an edge from the innermost enclosing entity: `calls`
  when it is the callee of a call, otherwise a new `code.relationship.uses`. `implements` from `types.Implements`
  (value and pointer method sets) for every named type against every interface in the loaded packages. No edge to
  locals, parameters, fields (#705), builtins, or declarations outside indexed modules; another indexed repository
  maps through the peer as today. A pair already linked by `references` or `embeds` gets no `uses` duplicate.
- **B.** Put every use in `references`. One predicate, but it mixes "type reference" across languages and hides
  which provider answered. **C.** Only widen `calls` and `references`. A function used as a value fits neither.
- Lens: `uses` joins impact with incoming role `used_by`. If #655 lands, a function that returns a type and also
  builds it in its body is listed once per role; both are true.

### D3 When the two providers disagree
- **A (recommended).** In a package that loaded and checked without errors, the checker is authoritative for
  `calls`, `references`, `embeds` and `implements` whose source is in that package: a hand edge it does not confirm
  is dropped; confirmed hand edges stay. A package with load or type errors keeps every hand edge and gains none.
- **B.** Union both providers. Never drops a correct hand edge, but keeps the hand resolver's wrong ones, and the
  "zero edges gopls does not report" check then measures both.
- `receiver`, `parameter`, `returns` stay hand-built: they are syntactic and the checker adds nothing.
- The report lists the hand baseline beside the checked result for the corpus, so a correct hand edge the checker
  dropped is visible next to the 13 entries and the gopls comparison (judge ruling 7675672925).

### D4 What `complete` and the notes say during the trial
- **A (recommended).** No row gains completeness: every seed keeps `complete: false`. Each Go entity carries a
  provider predicate from the ingest result, `checked` when its package type-checked in the pass that last published
  it and `hand` otherwise; code-context reads the seed's provider in the dependents hydration batch it already makes
  (`processor/code-context/dependents.go:351-359`) and picks the row's note for that provider. A `hand` seed keeps
  today's note. A `checked` seed's note says its uses were type-checked in packages that checked, and that
  dependents in packages that did not check, in importers not re-checked since the seed changed, or in another
  repository may still be missing; the callable note no longer claims only calls are linked. Both answers tested.
  A checked seed can still have unchecked dependents, so no stamp claims module-wide coverage.
- **B.** Keep the notes as they are. Cheapest, but the callable note would contradict D2's value uses and nothing
  would say which provider answered, as #712 requires.

### D5 Toolchain, network and failure
- **A (recommended).** One image: the runtime stage starts from the builder's `golang:1.26.11-alpine` (toolchain plus
  `git`), with `GOTOOLCHAIN=local` and `GOFLAGS=-mod=readonly`; `GOPROXY`, `GOPRIVATE`, `GONOSUMDB` and `GOMODCACHE`
  pass through from the environment and are documented, with an optional module-cache volume. Each module load runs
  under a deadline (`// shortcut:` fixed at 10 minutes until a measured corpus needs a setting). No `go` on the path,
  a failed or timed-out load: the packages it could not check keep hand edges, logged once per pass with the reason;
  the pass succeeds. An empty cache alone does not force a failure: a module with no uncached external dependency
  checks offline and follows D3; one that needs an uncached dependency falls back.
- **B.** A second `-go` image beside the small one. Keeps the default small; doubles release and digest work.
  Adopter seam: an offline deployment gets today's edges where it cannot load; private modules need the Go variables.

### D6 Switch and watch edits
- **No switch (recommended)**: the checker runs wherever `go` is on the path; before/after is measured against
  `main`'s image. Alternative: a per-path `type_check` field, a new setting to carry after the trial.
- **Watch edit (recommended)**: re-check the touched package and reconcile every entity of that package whose
  edges changed through the existing publisher, unchanged sibling files included: with `type Client = A` changed to
  `type Client = B` in one file, `use(c Client) { c.Run() }` in the untouched file loses its edge to `A.Run` and
  gains `B.Run`. When the re-check fails, every file of the package is republished with its hand edges and provider
  `hand`, so no sibling keeps checked edges from an earlier check. Importers outside the package are not re-checked
  (`// shortcut:` no reverse-dependency scheduler until the report or a question needs one), so an importer can keep
  a wrong live target until its next edit or reindex; the `checked` note discloses it (D4). Alternative: re-check
  reverse dependencies in the module on every edit, at a cost the report would have to measure.

## Risks / Trade-offs

- Seed time grows by the load (dependencies compile once per build cache) and the image by the toolchain (hundreds
  of MB); the report measures both, and a fail resumes D2 A.
- A position-to-entity mapping error would mint a wrong edge; mapping uses the hand pass's own declarations
  (file, start line, name), never a rebuilt ID, and the gopls comparison checks every emitted edge.

## Migration Plan

Reseed, no ID change. Report: the 13 entries, hand versus checked, edges gopls v0.20.0 does not report at the
`corpus-rel.sh` pins, seed time, image size, offline. Pass closes #671, #702, #703 into the index; fail resumes them.

## Judge round 1 (No at `sha256:0daa8bae0327`)

Ruling PR #716 comment 7675672925 kept D1-D5 and no switch; its amendments are folded into D3, D4, D5 and D6.

## Open Questions

Each of D1-D6 needs the owner's ruling. Recommended: D1 A, D2 A, D3 A, D4 A, D5 A, D6 no switch and package-only
re-check.
