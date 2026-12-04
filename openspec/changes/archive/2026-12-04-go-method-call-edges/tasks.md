# Go method calls produce caller edges — tasks

## 0. Approval

- [x] 0.1 Judge approved `proposal.md` and `design.md` at `sha256:512b3ae8c3a7`.

## 1. Repro (each fails on main)

- [x] 1.1 Receiver and typed-parameter calls give an edge byte-matching the method definition, sibling file included (`source/ast/golang/parser.go:513-524` keeps the raw name today). Test: `TestGoParser_MethodCallOnReceiverAndParam`.
- [x] 1.2 Field chains, same package and in-repo import, give the edge (`parser.go:515`). Test: `TestGoParser_MethodCallThroughField`.
- [x] 1.3 A same-named package function is not targeted by `a.conn.Close()` or `f().Close()`; package-qualified function calls still resolve (`parser.go:515`, `:580`). Test: `TestGoParser_SelectorCallNoBareNameFallback`.
- [x] 1.4 Interface, generic, external, local-variable and promoted-method receivers give no method edge. Test: `TestGoParser_UnsupportedReceiversInert` (a guard: it passes on main too, where every method call is inert, and fails if 2.2 over-resolves).
- [x] 1.5 Shadowed receivers spelled alike reach distinct methods (`parser.go:518-519` dedupes by spelling). Test: `TestGoParser_MethodCallDedupByTarget`.

## 2. Resolution (D1, D2, D3, D6)

- [x] 2.1 `packageScan` (`source/ast/golang/imports.go:62-141`) harvests methods (type → method → file) and struct field types with their import paths resolved per declaring file; cache signature unchanged. Test: extend `TestPackageScan_FuncsHarvested`.
- [x] 2.2 In `extractFunctionCalls`, type the base ident from `Obj.Decl` only when it is the enclosing receiver or a parameter field with an explicit type; follow fields declared directly on each type; emit only for a method declared directly on the final type. Tests: 1.1, 1.2, 1.4.
- [x] 2.3 Selector calls never reach the bare-name lookup; dedupe resolved calls by target ID (D6). Tests: 1.3, 1.5.

## 3. Disclosure (D4, D5)

- [x] 3.1 `code_impact` description says Go method coverage is partial, naming interfaces and promoted methods (`processor/mcp-gateway/component.go:97`); extend `TestCodeImpactDescriptionNamesDependents`.
- [x] 3.2 `docs/design/code-edges-by-language.md`: Go method resolution section naming supported and dropped forms.

## 4. Acceptance

- [x] 4.1 Parse `C360Studio/semengine@779f1c1a` and assert the caller relations include these sites; record the result on the PR:
  `KVStore.UpdateWithRetryRead` ← `graph/embedding/storage.go:264` (`s.index.UpdateWithRetryRead`);
  `Client.RequestClassified` ← `gateway/graph-gateway/resolve.go:72` (`c.natsClient.RequestClassified`);
  `actionExecutor.armDeadline` ← `processor/rule/evaluation.go:144` (`e.armDeadline`);
  `Manager.Started` ← `service/component_manager.go:198` (`deps.Manager.Started`, `deps` a parameter);
  `Component.setupJetStreamConsumer` ← `processor/graph-ingest/consume.go:33` (`c.setupJetStreamConsumer`).
  Result (2026-12-03, recorded on PR #546): all five present; 1,404 files, 2,365 method edges, 0 dangling.
- [x] 4.2 `task lint`, `go test ./...`, `go test -tags=integration ./source/...`, `task spec:check`, `ateam test-spec`.

## 5. Review round 1 (https://github.com/C360Studio/semsource/pull/546#issuecomment-7380617984)

- [x] 5.1 Build variants: a method declared in competing files, or a struct declared twice, gives no edge (`source/ast/golang/imports.go` harvest). Test: `TestGoParser_BuildVariantsGiveNoEdge`.
- [x] 5.2 Type identity: an unqualified receiver type must be the file-scope object of the scanned package; method and field tables come only from files of the directory's package. Test: `TestGoParser_ShadowedTypeNamesGiveNoEdge`.
- [x] 5.3 Qualifiers bind like the compiler (no blank or dot import; unaliased in-repo imports by declared package name), for methods, fields and in-repo function calls. Test: `TestGoParser_QualifierBindsLikeTheCompiler`.
- [x] 5.4 The sweep compares content hash plus resolved call targets, so an unchanged caller whose targets moved is republished and reconciled (`processor/ast-source/resolution.go`). Test: `TestReindex_DependencyEditReconcilesUnchangedCaller`.
- [x] 5.5 The source hands the parser its walk admission (excludes, hidden, nested git roots), applied to method, field and in-repo function lookups. Tests: `TestPathWatcher_AdmitsDirMatchesTheWalk`, `TestGoParser_AdmissionGatesLookups`.

## 6. Review round 2 (https://github.com/C360Studio/semsource/pull/546#issuecomment-7385606023)

- [x] 6.1 Build variants at the receiver: the terminal hop checks type ambiguity; a declaration in a build-constrained file (`//go:build`, `// +build`, GOOS/GOARCH name) never resolves; `_`/`.` files are not the package (`source/ast/golang/buildconstraint.go`, `imports.go`). Test: `TestGoParser_BuildVariantsAtTheReceiver` (compiles for linux and darwin).
- [x] 6.2 Package and module identity: the package name comes from files every build compiles; a target directory in another module is declined (`gomod.go` `inRepoImportDir`). Tests: `TestGoParser_GeneratorBesideLibraryKeepsBinding`, `TestGoParser_NestedModuleIsNotThisModule` (checked against `go list`).
- [x] 6.3 Stale callers: `publishAndRecord` enqueues and records per path for seed, watch and sweep; a refused changed publication stays pending with reconcile; the scan signs a file link's target. Tests: `TestWatchThenSweep_EditRevertHistoryEndsOnTheCurrentTarget`, `TestSweep_RefusedEnqueueIsRetriedWithReconcile`, `TestGoParser_LinkedFileEditRebuildsScan`.
- [x] 6.4 Admission agrees with the walk and retained symbols: linked directory segments are declined; the source's file rule applies the symbol cap and asset guard; without a source rule the parser uses its own ParseDirectory rule (standalone `handler/ast`). Tests: `TestGoParser_LinkedDirectoriesSupplyNoTarget`, `TestGoParser_FileAdmissionGatesMethodTargets`, `TestSeed_SymbolCapRemovesMethodTargets`, `TestGoParser_DirectoryParseHasNoDanglingMethodTargets`.

## 7. Review round 3 (https://github.com/C360Studio/semsource/pull/546#issuecomment-7386264251; ruling https://github.com/C360Studio/semsource/pull/546#issuecomment-7386331930)

- [x] 7.1 Build selection: a GOOS/GOARCH file name is judged before its first dot, and a file importing "C" is conditional (`buildconstraint.go`). Test: `TestGoParser_FirstDotAndCgoOverridesAreConditional`, with the `go list` file lists for linux/cgo-off, darwin/cgo-off and darwin/cgo-on as its oracle and an unconditional direct method as the positive control.
- [x] 7.2 Package name fallback: when every library file is conditional, a `//go:build ignore` generator does not vote (`imports.go`). Test: `TestGoParser_LinuxOnlyLibraryKeepsItsName` (`GOOS=linux go list`: lib [lib_linux.go], ignored [gen.go]).
- [x] 7.3 Reconciliation obligation: a publication that enqueued part of a file, or that skipped a requested reconcile for a body-offload fault, stays pending until a healthy publication reconciles (`resolution.go` `publishAndRecord`). Tests: `TestSeed_PartialEnqueueKeepsTheReconcileOwed`, `TestSweep_BodyFaultKeepsTheReconcileOwed`.
- [x] 7.4 Surviving definitions: seed and sweep withhold, as call targets, the IDs the collision fold does not publish, for watch events too, and restore them when a sweep releases the folded file (`resolution.go` `withholdFoldedTargets`); `Handler.Watch` gives its parser the watcher's exclusions (`Watcher.AdmitsDir`). Tests: `TestFold_CallerTargetsOnlySurvivingDefinitions`, `TestASTHandler_WatchEventTargetsOnlyWatchedPackages`.

## 8. Review round 4 (https://github.com/C360Studio/semsource/pull/546#issuecomment-7388701695; ruling https://github.com/C360Studio/semsource/pull/546#issuecomment-7388771683)

- [x] 8.1 Generator classification: a file is an ignored generator only when its constraint requires the `ignore` tag (unsatisfiable with it unset); `!ignore` and `linux || ignore` library files keep their vote (`buildconstraint.go` `requiresIgnore`). Test: `TestGoParser_LibraryMentioningIgnoreKeepsItsName` (`GOOS=linux go list`: both select `f.go`, ignore `gen.go`); the `//go:build ignore` fixtures stay.
- [x] 8.2 Standalone watch: lookup and event delivery share the exclusion rule (`Watcher.deliveryExcludes`, used by the event filter and `AdmitsDir`). Test: `TestASTHandler_WatchCallerAndDefinitionAgree` (real `Handler.Watch` events for `vendor`, `myvendor` and an ordinary package; caller and definition checked together).
- [x] 8.3 Follow-ups filed, no milestone: #562 (collision fold: seed-time attribution to the surviving package; a new method in a folded file during watch) and #563 (raw-string cgo import).

## 9. Review round 5 (https://github.com/C360Studio/semsource/pull/546#issuecomment-7389453077; owner: one narrow round for finding 3)

- [x] 9.1 Generator past the tag cap: `requiresIgnore` folds in what ignore=false forces before enumerating, so a constraint requiring `ignore` is a generator however many other tags it names; only undecided tags are enumerated, under the same 12-tag cap (`buildconstraint.go` `foldIgnoreUnset`). Test: `TestGoParser_GeneratorPastTheTagCapIsIgnored` (12 tags, 13 tags, and a negated 13-tag form; `GOOS=linux CGO_ENABLED=0 go list` selects `f.go` and ignores `gen.go` in each).

## 10. Review round 6 (https://github.com/C360Studio/semsource/pull/546#issuecomment-7391033011; owner: change the approach)

- [x] 10.1 No constraint solving: the generator classifier and its 12-tag enumeration are removed. In the package-name vote (`imports.go` `packageName`) a generator-shaped file (`package main` whose constraint mentions `ignore`, `buildconstraint.go` `generatorSignal`) only breaks a tie, by dropping its vote. Test: `TestGoParser_GeneratorThroughTwoConjunctsKeepsTheLibraryName` (reviewer's `(ignore || windows) && !windows` generator at 12 and 13 OS tags; `go list` oracle); every earlier generator, `!ignore`, `linux || ignore` and tag-cap control is kept.

## 11. Review round 7 (https://github.com/C360Studio/semsource/pull/546#issuecomment-7391600575; design consult https://github.com/C360Studio/semsource/pull/546#issuecomment-7392504095)

- [x] 11.1 Unanimous inference: `packageName` sets a name only when every candidate file agrees, else ""; the vote, the tie-break and `generatorSignal` are deleted; the scan records `multiName` (more than one declared name, no constraint consulted). `harvest` and `paramType` keep using the inferred name.
- [x] 11.2 Base fallback on the function path only: `callNameToEntityID` binds by base's last-unaliased-import-by-segment rule (`segmentFallback`; never blank or dot) when `resolveQualifier` binds nothing and the directory is in-repo, admitted and `multiName`; `resolveQualifier` is unchanged.
- [x] 11.3 Fixtures (`method_call_review7_test.go`, `go list` oracle): doc.go beside a Linux-only library; a/yaml vs b/yaml in both import orders; blank import on the fallback; admission on the fallback; the one-name veto; twogen, library-majority and 2-2 generators; an ambiguous directory whose name differs from its segment stays unbound as on base.

## 12. Review round 8 (https://github.com/C360Studio/semsource/pull/546#issuecomment-7393098710; owner: one more round)

- [x] 12.1 The scan keeps the package names its files declare (`names`) and each function's declaring package (`pkgFuncs`).
- [x] 12.2 Fallback candidates: unaliased imports only, in-repo, `multiName`, and declaring the qualifier; one candidate binds, several keep base's pick only when it is one of them, otherwise inert (`parser.go` `segmentFallback`). Tests: `TestGoParser_FallbackSkipsADirectoryNotDeclaringTheQualifier` (a/q vs b/q in both orders, with a dot import and with a blank registration import), `TestGoParser_FallbackKeepsOnlyAnAuthorizedBasePick`.
- [x] 12.3 Lookup by confirmed package: a strict binding reads the directory's unanimous package, the fallback the qualifier's (`boundFunc`); only an alias into a directory without a unanimous name keeps the first-wins table. Test: `TestGoParser_ConfirmedBindingNeverReachesAGenerator` (generator sorting first, unaliased and aliased); round-1 `TestGoParser_QualifierBindsLikeTheCompiler` kept.

## 13. Review round 9 (https://github.com/C360Studio/semsource/pull/546#issuecomment-7413229111; owner: split by call kind; consult https://github.com/C360Studio/semsource/pull/546#issuecomment-7413718913)

- [x] 13.1 Function-kind calls take base 8bb2e46's path unchanged: `callNameToEntityID` and `inRepoImportDir` restored; a selector on an identifier with no same-file declaration goes straight to `callNameToEntityID` before `resolveMethodCall`. `segmentFallback`, `boundFunc`, `names`, `multiName` and `pkgFuncs` deleted.
- [x] 13.2 Methods keep the strict binding; the nested-module decline moves to `methodImportDir`; `packageName` skips `package documentation`. Tests: `TestGoParser_DocumentationFileNeverNamesThePackage`, `TestGoParser_IgnoredDefinitionIsNeverAMethodTarget`, `TestGoParser_MixedNameDirectoriesGiveNoMethodEdge`, `TestGoParser_BlankImportNeverSuppliesAMethod`.
- [x] 13.3 Walker differences from base, declared on the PR: D6, and dedup by target. Test: `TestGoParser_DedupByTargetIsTheWalkersSecondDifference`.
- [x] 13.4 Base's function answers recorded from base: `TestFunctionParity` over every round's trees (`function_parity_trees_test.go`, `testdata/function_parity.golden`); function assertions dropped from method tests; function-only tests removed. Pre-existing false function edges noted on #562.

## 14. Archive

- [x] 14.1 Archive the change after the approving review record.
