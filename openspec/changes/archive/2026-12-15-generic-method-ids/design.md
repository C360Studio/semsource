# Design: name the type in a generic type's method ID

Drafted by claude (claude-opus-5-5, medium), the implementing run. Lines are at `8231ca4`.

## Context

- `extractFunction` (`source/ast/golang/parser.go:355`) scopes a method by `extractTypeName` of its receiver, and sets
  `Receiver` from the same string. `extractTypeName` (`:659`) has no case for `IndexExpr`, `IndexListExpr` or
  `ParenExpr` and returns `""`, so the method gets neither scope nor receiver.
- `dropDuplicateIDs` (`processor/ast-source/idguard.go`) keeps the first declaration of an ID.
- The type checker maps an object to an ID by file, line and name (`typecheck.go`, `target`), so its edges follow the
  ID without change. For another repository, `outsideRef` already records the generic type's bare name.
- `harvestMethod` (`imports.go:530`) skips generic receivers. The hand resolver and the published view read its table.
- `fillPeerPackage` (`peers.go`) mints a method's target ID as scope `[type name]` plus method name.
- `corrKey` (`processor/supersession/correspondence.go:51`) pairs versions by path, name, kind and package, not by
  receiver, so `code_changes` already mixes same-named methods of plain types. Separated generic methods join that
  fault. It reads no ID, so fixing it needs no identity change; that is #761.
- Receiver edges are read by the code lens (`receiver_of`) and by `source/doclink/doclink.go` (`scopesOf`).
- `typeNameToEntityID` gives no receiver edge where a name cannot be bound to one declaration (build variants, test
  packages). Such methods keep the type name in the ID.

Counts from a scratch test running the Go parser (not committed); the trial is a receiver-name helper:

| Corpus | Files | Methods on generic types | Shared IDs | With the trial |
| --- | --- | --- | --- | --- |
| semsource | 918 | 0 | 0 | 0 |
| semengine `b4def727` | 1,295 | 83 | 0 | 0 |
| Go 1.26.11 `src` | 5,612 | 134 | 3 | 0 |
| 171 module-cache roots (some modules at several versions) | 26,260 | 564 | 27 | 0 |

In all of them, every method on a generic type gained its receiver edge. Parenthesised receivers: 0.

A probe of generic classes in Java, TypeScript, Python and C++ gave distinct scoped IDs. C++ gives a template method's
in-class declaration and its out-of-class definition two IDs. That is the opposite fault, in a language outside v1,
and is left alone.

## Goals / Non-Goals

Goals: one ID per method of a generic type, its receiver edge, and one identity break. Non-goals: see the proposal.

## Decisions

**D1. ID form.**
- **A (recommended): the bare type name**, as for plain types. About 15 lines. Cannot clash: a package declares a type
  name once, and build variants are in other files.
- B: the name with its type parameters. Renaming a parameter would change the ID, and #755's lookup would need them.
- C: name the type only where two clash. The requirement forbids it: adding a type would change another's IDs.

**D2. Where the name is read.**
- **A (recommended): a receiver-only helper** that unwraps parentheses, the pointer and the type arguments.
- B: teach `extractTypeName` about generics. It would also add parameter, result, field and embedding edges in
  hand-resolved code: useful, but a separate change of edges with its own wrong-edge review.

**D3. Old stores.**
- **A (recommended): document the reset.** The same recipe as beta.13 and beta.18.
- B: refuse a store written before the change. It needs a stored marker and a boot check, for one event.
- C: rely on the staleness pass. It needs a watched or periodically indexed source (`frozen`, `component.go:1387`), and
  engine relations and impact counts still return a marked entity (`processor/code-context/dependents.go:584`). An
  unmarked old copy also makes a bare `Run` or `pkg.Run` in a document match twice, which gives no link. Rule 1
  requires the clean break in any case.

**Adopter seam.** A developer who never reads this sees methods of generic types under the same ID form as any other.
An operator who does nothing at the upgrade gets the mixed store the proposal describes, with no error.

## Risks / Trade-offs

- `code_impact` on a generic type grows by its methods, as for a plain type.
- The hand resolver still links no call to a method of a generic type. `harvestMethod` is not touched, so its
  wrong-edge guards stay as they are.
- `TestFunctionParity` keys recorded answers by entity ID, so one key (`p-p-go-OnGeneric`) moves. The recording stays as
  base wrote it; the test maps that one key, with the reason beside it.

## Migration Plan

Ship in the next release, marked "clean reseed, not in place". The beta.13 adoption note's reset recipe applies as is.
`docs/migration/ast-entity-identity.md` gets the section for this change. `ROADMAP.md` is being edited by #467's run, so
its release entry is left to the release issue and named in the PR.

## Open Questions

None beyond the decisions above.
