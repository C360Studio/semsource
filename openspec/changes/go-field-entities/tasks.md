# Go struct fields become code entities whose uses the type checker supplies — tasks

## 0. Approval


## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 `source/ast/golang` parser test: the spec's config fixture yields field entities `SourceRoots` and `Inner`
  only, with the literal ID, title, signature, comment, line and container; `secret`, `Base`, `_` and `X` yield none
  (D1, D2).
- [x] 1.2 Guard: for that fixture, every non-field entity's ID and edges equal a hand-listed literal set taken from
  main before the change (D5); `type T struct{ T int }` yields the struct `T` and the field `T.T` with distinct IDs,
  and the one-line `type Outer struct{ X int; Inner struct{ X int } }` yields `Outer.X` and `Outer.Inner` only.
- [x] 1.3 `source/ast/golang` checker test: selector, composite-literal key, promoted selector and generic-instance
  reads give `uses` edges to the field entities, hand-listed; an unexported field and a field of a package with a
  type error get none; `read(x T)` keeps its edge to the type `T` and gains one to the field `T.T`, and `o.Inner.X`
  links nothing while `o.X` links `Outer.X` (D3).
- [x] 1.4 `processor/code-context` test: a `golang/field` seed lists its users as `used_by`, `complete: false`, with
  the literal note for `checked` and `hand` providers (D4).
- [x] 1.5 Guard: removing a field from a live file marks its entity `symbol_removed` through the existing containment
  path (`processor/supersession`), with no new code.

## 2. Implementation

- [x] 2.1 `ast.TypeField` in `source/ast/predicates.go`; content indexing profile (`source/ast/entities.go`);
  ontology class (`source/ontology/ontology.go`).
- [x] 2.2 Field entities in `extractTypeSpec` (`source/ast/golang/parser.go`), returned beside the struct.
- [x] 2.3 Keep existing declaration lookups (`declKey`, `byDecl`) unchanged, with no field in them. For fields only,
  `checker.target` matches the origin identifier's exact file, line and column to an admitted named field entity
  (`source/ast/golang/typecheck.go`); an unmatched field yields no edge; `outsideRef` stays functions and methods only.
- [x] 2.4 Coverage row and note for `golang/field` (`processor/code-context/dependents.go`).

## 3. Verification

- [x] 3.1 `task lint` (exit code checked), `go test ./...`, `go test -race ./source/ast/... ./processor/code-context/...`,
  `go test -tags=integration ./processor/ast-source/...`, `task spec:check`, `scripts/ateam test-spec --base origin/main`.
  The integration tests ran in CI's `test-integration` at effcf97 (not locally); `-race` ran locally on the unit tests.
- [x] 3.2 Overlay mutants (`scripts/ateam mutate`) of the field filter and the field branch of `target` are caught.
- [x] 3.3 Without a stack: the checker over the `corpus-rel.sh` semsource tree gives `mcpGatewayComponentConfig` and
  `ingestHandlerConfig` a `uses` edge to `SourceRoots`; report field counts per repository. Run on the semsource pin
  alone (`go-uses-trial -entries`); semengine and semteams were not cloned, so their field counts are not reported.
- [x] 3.4 On the coordinator's message (stack slot): seed time against `main`, the set-2002 inventory regraded; I03
  C1-C3 found, no wrong assertion, no other entry lost. Built images removed afterwards. Done, on set 2003 (the coordinator's message: main's set moved to 2003 in #713): 30/52
  against main's 27/52, 0 wrong (`results/SUMMARY-705-field-entities.md`).
## 4. Review round 1 (REQUEST CHANGES at 1c71bd8)

- [x] 4.1 Finding 1: a field matches only when its package was type-checked from source in the load
  (`checker.fromSyntax`); a watch re-check loads every same-module package declaring a field entity beside the
  edited one (`recheckLoad`). Tests: `TestCheckFieldUsesMatchOnlyOwnersLoadedFromSource`,
  `TestRecheckLoadReadsFieldOwnersFromSource`.
- [x] 4.2 Finding 2: field matching uses physical positions (`PositionFor(pos, false)`) on both sides, carried
  through `DeclIndex`. Test: `TestCheckFieldUsesIgnoreLineDirectives` (whole pass and DeclIndex path).
- [x] 4.3 Finding 3: the scan's `symbolCount` counts field entities through the same `entityFields` list the parser
  mints from. Test: `TestGoParser_FileAdmissionGatesMethodTargets` (a field crossing the cap).
- [x] 4.4 Findings 4 and 5: fields through parentheses; the signature keeps go/printer's output unchanged. Test:
  `TestFieldEntitiesThroughParenthesesKeepLiteralSignatures`.
- [x] 4.5 Each fix reverted as an overlay mutant (`scripts/ateam mutate`) is caught by its test.

## 5. Review round 2 (REQUEST CHANGES at 002273d)

- [x] 5.1 Finding 2: a field matches only when its file type-checked in every package holding it (`c.checked`),
  test variants included. Test: `TestCheckFieldOfAFailedPackageHasNoIncomingEdge` (no edge on a seed or a re-check,
  restored once the error is fixed).
- [x] 5.2 Finding 1, as the judge ruled on review 3 (PR #722): Match an admitted field by its exact physical origin
  when its owner was loaded from source and its file checked successfully. Give seed and sweep the same admitted
  same-module field owners as watch through the existing CheckLoad.Also mechanism. Keep watch-relative identity.
  (`moduleLoads` names every same-module directory holding a field entity beside `./...`, deduplicated per load;
  round 2's directory veto is removed.) Tests: `TestCheckFieldUsesAgreeBetweenSeedAndRecheck` (skipped-child owners:
  an edge on seed, edit and sweep when loaded and checked, none when export-only),
  `TestCheckFieldUsesInAModuleBelowASkippedLookingDirectory` (`_services/api` with its own go.mod and an ordinary
  control: the exact field ID on seed, edit and sweep), `TestModuleLoadsReadFieldOwnersBesideTheWildcard`.
- [x] 5.3 Each guard reverted as an overlay mutant is caught by its test.

## 6. Review round 4 (REQUEST CHANGES at 0bb83b0; owner: "#722: allow the extra correct links")

- [x] 6.1 The code-call-graph delta's preservation clause is narrowed: parsed edges stay unchanged, and a package
  loaded only to find field owners gets normal checked edges (new scenario). Test:
  `TestFieldOwnerLoadedBesideTheWildcardGetsCheckedEdges` (the reviewer's fixture: `Impl` implements `Doer`, `Read`
  checked with uses `K`, `Roots` uses `SourceRoots`).
- [x] 6.2 A judge re-approves the changed digest against the owner's words (sha256:e6278839857b, after a wording-only cut
  of the Requirement to 500 characters).

- [ ] 3.5 Archive this change.
