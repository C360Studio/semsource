# Design

## Context

- `callNameToEntityID` (`source/ast/golang/parser.go:618`) tries a peer first (`:635`), then refuses a withheld
  import (`:645`), then maps the import to a directory from its path alone (`inRepoImportDir`, `gomod.go:99`) and
  mints the ID of the function that directory declares (`parser.go:655-660`).
- `importUnresolved` (`peers.go:445`) is withheld (`importWithheld`, `:405`: a `go.work` at or above the caller,
  or a `replace` in the caller's `go.mod` covering the import's module path or a parent) and not a package directly
  in the caller's own module (`ownModulePackage`, `:458`). It returns false at once when no peer lookup is
  registered (`:446`), so the guess at `parser.go:659` stands with an empty registry.
- `methodImportDir` (`gomod.go:119`) calls `importUnresolved` first and already declines a directory of another
  module (`:129-131`), so method and constructor targets never enter a nested module; only function calls change.
- The dependents note: `seedNote` (`processor/code-context/dependents.go:186`) gives every Go function and method
  `goCrossRepoNote` (`:181`), set before the neighbors read (`:253`, `:265`), so empty and failed pages carry it.
- PR #644 (#605, ahead of this change) composes the same note as its value-use sentence, one space, then
  `goCrossRepoNote`; its delta quotes #587's sentence.

## Goals / Non-Goals

Goal: no Go call names a directory the go command does not build against, at any point of the peer lifecycle,
and a reader of an impact page is told when a same-repository caller may be missing. Non-goals: see the proposal.

## Decisions

### D1 Ownership independent of peer registration (A, recommended; the judge's ruling)

A: drop the `p.peers == nil` gate in `importUnresolved`. One answer per caller whatever the registry holds; no
replace target is read. Cost: a function call into a nested module the caller replaces with its own directory, or
reaches through a `go.work`, is `external:` in single-source deployments too (as it already is with a peer).
B: resolve a local replace target without peers. Keeps those edges, but reads which directory a replace selects
(round 6 declined to decide that), and the answer still changes when a peer registers. B is refused.

Adopter seam: none; the reply shape is unchanged. A caller that relied on the decoy edge loses a wrong edge.

### D2 The note widens to other modules (A, recommended)

A: replace `goCrossRepoNote`'s text, keeping the constant and its one-sentence position after #644's sentence:
"Go callers in another module, including a module in the same repository, may be missing when the caller is in a
Go workspace or its module has a replacement covering the import. Cross-repository callers may also be missing
when the caller's local package could not be inspected." B: add a separate same-repository sentence. B lengthens
every Go function and method reply and repeats the workspace and replace conditions. `complete` and `linked_by`
are unchanged under both; a per-seed signal is out of scope (it would need the skipped call sites tracked).

Adopter seam: a consumer comparing the note to a literal must take the new text; one that ignores it sees no change.

### D3 Parity exception (A, accepted by the judge)

`TestFunctionParity` allows exactly one difference: for `NestedModuleIsNotThisModule`'s `Use`, base's
`sub-sub-go-F` ID may be missing and `external:example.org/probe/sub.F` present. Re-recording is impossible: the
golden is base's answer by construction.

## Risks / Trade-offs

- Unmeasured edge loss: no checkout on this machine has a nested module under its own path with a replace or a
  `go.work`; the note is static and does not say whether a given seed lost a caller.
- Merge order: #644 landed first (`6080b08`); its note is the value-use sentence, one space, then
  `goCrossRepoNote`, and its requirement names the second part "the cross-repository sentence". This change keeps
  that join and renames the second part in that requirement, since it is now two sentences.

## Migration Plan

No identity change, no reseed. A wrong decoy edge disappears on the caller's next parse. Rollback is a revert.

## Open Questions

None beyond the proposal's decisions.
