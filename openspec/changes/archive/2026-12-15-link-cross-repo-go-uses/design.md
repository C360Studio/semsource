# Design: link cross-repository Go uses that are not calls

Drafted by claude (claude-opus-5-5, medium), the implementing run. Lines are at `5f26bc6`.

## Context

- `target` (`source/ast/golang/typecheck.go`) admits package-level `Const`, `Var` and `TypeName` objects. For one
  declared outside the root it returns `outsideRef(...)`, which returns nil unless the object is a `*types.Func`.
- `peerRef` carries import path, receiver, name and whether it is a call. `Resolution.refs` keeps them so a frozen
  re-link can map them again without running the go command. `peerID` reads only `PeerPackage.Funcs` and
  `PeerType.Methods`.
- `PeerPackage` (`source/ast/golang/peers.go`) is built by `BuildView` from the declarations a pass carried.
  `declSkeleton` drops const and var declarations. `fillPeerPackage` mints each type's ID to test its admission, then
  discards it, and skips generic functions because `uniqueFunc` (`locals.go`) refuses them.
- `uniqueFunc` also types locals from call results in the hand resolver, where a generic result must stay untyped
  (`code-call-graph`, "Go locals are typed by a unique package function result").
- Admission is shared: `peerPackageFor` refuses an import that is local, under a `go.work`, or covered by a `replace`.
- `parseFingerprint` (`processor/ast-source/resolution.go`) already hashes `Uses`, so a sweep or a frozen re-link
  republishes a file whose new edges appear or move.
- The hand matcher and the checker both look for interfaces only inside the root (`implements.go`, `candidateDirs`;
  `typecheck.go`, `collectImplements`).
- Notes: `goConstNote`, `goTypeUseNote`, `goInterfaceNote` (`processor/code-context/dependents.go`) are scoped to
  hand-resolved packages, after a sentence saying the limits below apply only there. Checked uses from another
  repository can be withheld too, and only the function and method note says so.

Prototype (overlay build, nothing committed), semsource `5f26bc6` against semengine `b4def727`:

| New edges to | Count |
| --- | --- |
| structs | 1,191 |
| constants | 285 |
| named types | 146 |
| interfaces | 78 |
| variables | 13 |

Generic-function calls were counted with other calls. `RegisterOrGet` gets its 2 callers, `ErrorInvalid` 12 users in
11 files, `Discoverable` 19 users in 18 files. `NewBodyResolver`'s reverse closure is unchanged (65, 149, 160 by
depth). `Triple`, `Client` and `Discoverable` already passed the 200-node cap (`maxImpactNodes` in SemEngine's
`pkg/fusion/engine_facets.go`) by depth 2.

## Goals / Non-Goals

**Goals:** every use in #731's table that a type-checked file makes has an edge; the note names what stays missing.
**Non-Goals:** as in `proposal.md`.

## Decisions

### D1. Where a use outside the root is mapped

- **A (recommended): extend the existing view and reference.** `PeerPackage` gains `Values` (name to ID, constants and
  variables together); `PeerType` gains `ID`; `peerRef` gains the kind of object named. A value needs exactly one
  unconstrained declaration, a type today's rule (`ambiguousTypes`), and each the admitted ID from the same file.
  Cost: three source files, all of them already the cross-repository path. Admission, re-link, sweep and folding
  apply unchanged.
- B: derive the target ID from the import path and the declaring file in the checker's position data. No view change,
  but the position comes from the pinned version, so a moved declaration would get an ID nobody published.
- **Seam:** none to configure. A repository added later is linked at the next sweep or frozen re-link, as calls are.

### D2. Generic functions

- **A (recommended): put them in `Funcs` with no results.** The check and the hand resolver then both link a call to
  `pkg.F(...)`. `peerResult` needs a matching result count, so no local is ever typed from one. `uniqueFunc` stays
  as it is for every other caller.
- B: a separate map only the checker reads. Hand-resolved packages would keep an `external:` marker for a call whose
  one target is known.
- **Seam:** an explicit instantiation in hand-resolved code (`pkg.F[int](x)`) stays unlinked, as today.

### D3. What the note says

- **A (recommended): one sentence after the stale-importer sentence and before the kind's sentence,** for structs, named
  types, interfaces, constants and variables, opening "Whatever the provider", so the hand-only scoping above it does
  not cover it. Interfaces get a second sentence on implementers. Kind sentences are unchanged and stay last.
- B: reword each kind sentence. Same information in four places, and #732 is editing two of those Requirements.
- **Seam:** an agent reading only `complete` still sees `false`.

### D4. Implementers of another repository's interface

- **A (recommended): leave them out and say so.** A type that names the interface anywhere is now listed as `used_by`.
- B: match every type against every interface of every imported indexed package. It answers the question fully, but
  needs its own rules for which interfaces count and its own measurement. It stays possible after A.

## Risks / Trade-offs

- **Name matching across versions:** a name the peer kept but moved between kinds (a constant that became a variable)
  still links, to the current declaration. A type that became a function gets no edge.
- **More references held:** the semsource check held 17,499 outside references for functions and adds 7,991, mostly
  standard-library ones that map to nothing. Only frozen paths keep them after the pass.
- **Larger dependents lists:** see `proposal.md`; #732 must land before this merges.

## Migration Plan

None. IDs do not change and nothing is removed; rolling back drops the new edges at the next publish.

## Open Questions

None beyond the decisions above.
