# A symbol removed from a file that still exists goes stale — tasks

## 0. Approval

- [x] 0.1 Owner (or judge, within the owner's ruling on #458) approves `proposal.md` and `design.md`.

## 1. Repro and guards (each fails on main unless marked a guard)

- [x] 1.1 Pass, pure core: a symbol whose file entity no longer lists it is marked `symbol_removed`; its sibling
  still listed is untouched. Premise: `lifecycle.go:550` clears and never marks a present-path code
  entity. Test: `TestDecideLifecycleActions_SymbolRemoved` (expected marks are literal IDs and reasons).
- [x] 1.2 Pass: a class removed with its method marks both; a restored symbol clears; a symbol whose parent (file
  or class) is absent from the judged set, or whose chain has a cycle, is neither marked nor cleared (marked and
  unmarked cases); a symbol of a deleted file takes the path reason; `source_removed` is kept. Two-pass
  histories, each pass fed the previous pass's marker writes: (a) the judge's case on PR #594 (pass 1 sees file
  and class, not the method, and marks the class; pass 2 sees all three): the method is marked on pass 2 and
  stays marked on a pass 3; (b) a new function before its file's new `contains`: marked on pass 1, cleared on
  pass 2; (c) the reason follows the file: `path_missing` after deletion, `symbol_removed` after recreation
  without the symbol, `path_missing` after a second deletion, each written only when it differs.
  Test: same file, table cases with literal expected marks; (c) `TestDecideLifecycleActions_ReasonFollowsTheFile`.
- [x] 1.3 Guard: a file entity whose `belongs` names a folder that does not list it, a folder, and a C++ member
  with no `belongs`, each with a present path, keep today's path-only result (a marked one clears, an unmarked
  one stays). Premise: `hierarchy.go:32,158-162`. Test: `TestDecideLifecycleActions_FilesKeepPathRule`.
- [x] 1.4 Guard (D1 seam): for each parser (Go, Java, Python, TS, Svelte, C), every entity's `ContainedBy` is in
  the result and lists it in `Contains`, on a fixture with nested members; C++ asserted as the known exception
  (namespace/class members have no `ContainedBy`). Test: `TestParsers_DeclaredParentListsChild` in `source/ast` (C++
  exception tracked as #595).
- [x] 1.5 Readers: a `symbol_removed` dependent is left out of entries and `total`; a `symbol_removed` exact seed
  is dropped, an all-removed match is a miss, a live match beside a removed one is kept; a `path_missing` exact
  seed and dependent are kept (Tier 0 `deleted_query_visibility`); a handle query still resolves a marked entity.
  Premise: `dependents.go:290-306`, `exact_seed.go:48-63`. Tests: `TestImpactDependentsLeaveOutStaleCallers`,
  `TestExactSeedsLeaveOutStaleSymbols`.

## 2. Implementation

- [x] 2.1 `graph.LifecycleReasonSymbolRemoved` and the vocabulary description (`graph/lifecycle.go:30-42`,
  `source/vocabulary/lifecycle.go:39`).
- [x] 2.2 Containment verdict in `decideLifecycleActions` (D1, D2), from the judged states' edges only
  (`processor/supersession/containment.go`), with both reason transitions (D1).
- [x] 2.3 Reader filters in `dependents.go` `page` and `exact_seed.go` (D4): `symbol_removed` only.

## 3. Upstream and follow-ups

- [x] 3.1 File the semengine issue (D5): relations and impact closure count marked entities, no lens exclusion
  hook; mechanism, file:line, reproduction, this workaround. Filed as C360Studio/semengine#899.
- [x] 3.2 File the semsource follow-up (D6): C++ namespace/class members carry no `belongs`/`contains`. Filed as #595.

## 4. Verification

- [x] 4.1 Integration: a watched Go root, delete a function from a file that stays, wait for the pass, and read
  the marker through graph query; restore it and read the clear.
  Test: `TestIntegration_SymbolRemovedFromLiveFile` in `internal/governance`.
- [x] 4.4 Acceptance (D1): for one retained handle, exact lookup through code-context hits after its file is
  deleted, misses after the file is recreated without it, and hits after a second deletion.
  Test: `TestIntegration_SymbolReasonFollowsTheFile` in `internal/governance`.
- 4.2 After release (no checkbox: done after merge, recorded on #458): on the mini, `code_impact
  SubscribeForRequests` on semengine lists no `subscribeQueries` dependent, and the three ghosts carry
  `symbol_removed`.

- [x] 4.3 `task verify`, `task spec:check`, `go test -race -tags=integration ./processor/supersession/...
  ./processor/code-context/...`.

## 5. Review round 1 (PR #594 comment 7484995586, REQUEST CHANGES at 54a999d)

- [x] 5.1 Finding 1: exact symbol seeds filter (title, `symbol_removed`) before the caller's limit, hydrating in
  batches of 50, so 40 removed matches cannot hide a live 41st. Premise: `exact_seed.go:35` passed the engine's
  limit through; `repository.go:172` cuts scoped resolves. Test: `TestExactSeedsKeepALiveMatchPastTheCandidateWindow`
  (context, callers, callees, impact; with and without repository; `limitedGraph`).
- [x] 5.2 Finding 2 (judge's ruling, comment 7485166680): after publishing a watched create or modify, wait for
  the publisher to settle and trigger the staleness pass for that watch path; while watching, schedule a
  recovery pass at `lifecycleResyncInterval` independent of `index_interval`. Premise: `component.go:525,674,
  781-782`. Tests: `TestWatchEdit_TriggersLifecyclePassAfterSettle`, `TestLifecycleRecovery_RunsAPassEveryTick`;
  both `internal/governance` #458 integration tests now run with `index_interval: ""` and no injected pass.
- [x] 5.3 Finding 3: a request with no liveness oracle may not carry `symbol_removed`. Premise:
  `lifecycle.go:72` admitted it and `:476` stamps the request reason on every unmarked entity. Test:
  `TestInvalidLifecycleRequestIsRefusedAndNotQueued/symbol_removed_without_an_oracle`.
- [x] 5.4 Finding 4 (same ruling): the reason is named by the deleting trigger; the watch integration test
  asserts `file_deleted → symbol_removed → file_deleted`, `TestDecideLifecycleActions_ReasonFollowsTheFile` the
  `path_missing` transitions.
- [x] 5.5 Finding 5: both integration tests wait for a watcher-delivered probe before their first one-shot
  operation (`awaitRootWatching`). Checked with a 3 s delay before watcher registration (overlay): both pass.

## 6. Review round 2 (PR #594 comment 7485801224, REQUEST CHANGES at bfdea45)

- [x] 6.1 Finding 1: exact symbol seeds hydrate in resolve order in batches of 50 until the answer is full;
  a failed batch larger than the remaining need is read again cut to that need, so a fault past a full answer
  cannot fail it and reads stay full batches. Tests: `TestExactSeedsStopReadingOnceTheAnswerIsFull` (51 live,
  46th read fails; fails on `bfdea45`), `TestExactSeedsReadFullBatchesPastLookalikes` (39 exact + 300
  lookalikes in at most 8 reads; 301 on `9ec6a43`), `TestExactSeedsKeepALiveMatchPastTheCandidateWindow` (40
  and 60 removed).
- [x] 6.2 Finding 2: the edit pass waits for the publisher to settle for as long as publication takes, on the
  watch context, through one waiter per path that takes edits arriving meanwhile, and sends nothing once the
  watch has ended. Tests: `TestWatchEdit_PassWaitsForPublicationToSettle`,
  `TestWatchEdit_EditDuringASendGetsItsOwnPass` (fails with the retake removed),
  `TestWatchEdit_PendingPassEndsWithTheWatch`, `TestWatchEdit_CancelledWatchWithIdlePublisherSendsNothing`.
- [x] 6.3 Finding 3: watch deletes name their paths (`LifecycleRunRequest.Deleted`, a set merged into a pending
  request that differs only there); the pass relabels those paths' `path_missing` entities `file_deleted`, and
  no other path. Tests: `TestDecideRequest_ObservedDeleteNamesTheReasonInEitherOrder` (two files, both orders,
  a previously missing unrelated file, merged paths, a directory), `TestWatchDeleteBurstStaysOnePendingPass`
  (400 deletes queue one pass), the three `deleted` refusals, `Deleted` on the ast-source request; on the real
  stack the delete request delayed 2 s fails with the relabel removed. `awaitRootWatching` checks before it
  writes again.

## 7. Review round 3 (comment 7486777283 at 3538941; judge 7486857014 rules all four blocking)

- [x] 7.1 Finding 1: each exact-seed step waits only on a read of at most the remaining slots; the rest of a
  batch is read ahead and used only once it has succeeded or wins the race against the needed read it covers.
  Tests: `TestExactSeedsDoNotWaitOnASlowCandidatePastTheAnswer` (46th slow until the deadline; resolver and the
  four verbs, scoped and not; times out on `3538941`), `TestExactSeedsReadFullBatchesPastLookalikes` (exactly
  15 reads with reads run in order), `TestExactSeedsSecondStepRacesTheReadAhead` (needed read wins, read-ahead
  wins, needed read fails beside a pending read-ahead; each fails under its mutant),
  `TestExactSeedsReadAgainWhatAFailedReadAheadHeld`, the immediate-error and later-live-match tests kept.
- [x] 7.2 Finding 2: a request naming observed deletes chooses each missing path's reason in the grouped
  decision: `file_deleted` at or under a named path, `path_missing` otherwise; without `Deleted`, the request's
  reason as before; `source_removed` untouched. Named paths are cleaned (`./q.go` is `q.go`), the root is
  refused, and media and absolute config paths compare root-relative. Tests:
  `TestDecideRequest_ObservedDeleteNamesTheReasonInEitherOrder` (unrelated file unmarked, `symbol_removed` or
  `path_missing`; both orders; both spellings), `TestDecideRequest_ObservedDeleteMatchesMediaAndConfigPaths`,
  the `deleted root` refusal.
- [x] 7.3 Finding 3: the second traversal is gone; one stat per path, at most one action per entity. Test:
  `TestDecideRequest_OneObservationPerPath` (flipping oracle: one call per path, disjoint mark and clear).
- [x] 7.4 Finding 4: a delete merges only into the newest pending request, and only one that already names
  deletes, so it never moves past another request and never changes a legacy one. Tests:
  `TestWatchDeleteDoesNotJumpAnOlderSnapshot` (delete a, `Absent` snapshot, delete b stay in order; a later
  delete joins b), `TestWatchDeleteJoinsOnlyTheNewestNamingRequest` (overlapping-systems snapshot; legacy
  request first); the 400-delete burst still queues one pass.

## 8. Review round 4 (comment 7488205476 at b36a4bb; judge 7488275716 rules all three blocking)

- [x] 8.1 Finding 1 (judge's fix): the read-ahead, race and `spawn` seam are removed; exact seeds are read in
  resolve order, each read capped at the remaining slots and the batch size, refilling after exclusions, so a
  surplus candidate never reaches graph-ingest's one batch subscription. Tests:
  `TestExactSeedsDoNotWaitOnASlowCandidatePastTheAnswer` (serialized responder, slow 46th; resolver and the four
  verbs, scoped and not; times out on `b36a4bb`), later-live-match and immediate-error tests kept,
  `TestExactSeedsLookalikeRunCost` pins the known cost (301 reads) behind a `// shortcut:` on the resolver.
- [x] 8.2 Finding 2: the root is made absolute before an absolute stored path is compared with a named delete.
  Test: `TestNamedConfigDeleteUnderARelativeRoot` (absolute and `.` roots, through admission and the pass;
  `.` fails on `b36a4bb`).
- [x] 8.3 Finding 3 (judge's fix): the queue code stays; the delta modifies the queue requirement: the
  identical-request merge covers requests with neither an absent set nor deleted paths, named deletes coalesce
  only at the tail, every other request keeps arrival order. Test: `TestRepeatedDeleteStaysBehindASnapshot`
  (same-path repeat across a snapshot through the handler: three passes in order, `q.go` ends `file_deleted`;
  fails when deletes may merge anywhere). The digest stays `b40b15380311`.

## 9. Archive

- [x] 9.1 Archive this change after the approving review record (PR #594 comment 7488876186, APPROVE at 6c52c21).
