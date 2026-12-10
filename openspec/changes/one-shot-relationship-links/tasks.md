# One-shot sources get K's relationship links — tasks

## 0. Approval

- [x] 0.1 Judge approved `proposal.md`, `design.md` and the spec deltas as amended for D5 after review round 6
  (1(a), 2(a), option B) at sha256:44a56f63c81d.

## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 Separate frozen components whose walks both begin before either view installs, in either completion
  order: the consumer's call targets the peer's admitted ID and the seed's `external:` target is reconciled away.
  Test: `TestFrozenPathRelinksAfterPeerView`.
- [x] 1.2 Sibling frozen paths of one component, walked in sequence and overlapping, link to each other.
- [x] 1.3 Guard: a lone frozen path walks exactly once; a path's own first install marks nothing; a path whose last
  read already held the installing registration is not re-linked; installs during the seed coalesce into one walk.
  Test: `TestFrozenRelinkOnlyForMissedPeers` (walk counter, explicit synchronization, no sleeps).
- [x] 1.4 Guard: a re-link refuses, publishing nothing and keeping its view, after a `.go` edit, add or delete,
  after a `go.mod`-only change removing a covering `replace`, after a `replace` removed during the re-link walk and
  restored before it ends, and when it reads a key the seed never read; an edit inside an excluded nested checkout
  under `.worktrees/` does not refuse. Tests: `TestFrozenRelinkRefusesChangedInputs`, `TestInputRecordCoveredBy`.
- [x] 1.5 Guard: a watched or swept component ignores the notification.
- [x] 1.6 The spawned `add_source` config with `watch: false` reaches the same re-link (spawned config path).
  Test: `TestIntegration_ParallelOneShotSeedsLinkAcrossRepositories`.
- [x] 1.7 Supersession: a links-only request marks and clears nothing in a scope holding a missing path and a
  marked entity, and links a passage. Test: `TestLinksOnlyPassMarksNothing`.
- [x] 1.8 Supersession: a links-only request with a reason, `systems`, `root_path`, `absent`, `owner` or `deleted`
  is refused; identical waiting ones merge.
- [x] 1.9 Superseded by 1.12–1.18 (D5 amended after review round 6). Supersession, fake clock: an index-behind failure re-runs after 30 s without holding the gate; a success
  ends the request even when unrelated entities are written afterwards; still failing at 30 minutes logs a WARN and
  degrades health; Stop drops a waiting retry.
- [x] 1.10 A frozen ast-source and a frozen doc-source each send one links-only request only once a listing of
  their system shows every offered link-relevant statement (component path and spawned config path); a watched
  one sends none. Fake clock and a listing that withholds the passage past settlement: released before 30 minutes,
  the request follows the release and the passage links; held across 30 minutes, no request is sent, a WARN is
  logged and health stays degraded after the later release. Tests: `internal/linkvis` (`TestAQualifiedMentionWaitsForItsReceiver`,
  `TestAWriteAppliedLateIsWaitedFor`, `TestAWriteHeldAcrossTheBoundIsReported`) and the two
  `TestIntegration_Frozen*SeedAsksForLinksOnceVisible`.
- [x] 1.11 The Go function and method note ends with the D3 sentence verbatim (exact-JSON oracle in code-context
  and the MCP projection).

Each of 1.12–1.18 drives the production handler, worker and clock under explicit synchronization and `-race`, and
asserts the stored passage target and public health.

- [x] 1.12 Round 6, queued: A lags; A's retry is already queued when B's lookup fails; the lookup is restored within
  budget. The covering pass writes A's exact `NewController` link and clears the failing condition.
  Test: `TestRoundSixLostLinkHistories/queued`.
- [x] 1.13 Round 6, asleep: B is accepted 400 ms after A, and A's retry is still waiting when B fails; the lookup is
  restored within budget. Same outcome as 1.12. Test: `TestRoundSixLostLinkHistories/asleep`.
- [x] 1.14 Round 5: one lookup error warns at once; an ordinary pass writes the link and restores health; the
  scheduled links-only retry may succeed. Past the original 30-minute deadline the link remains, health stays
  running and no second WARN is logged. Test: `TestRoundFiveOrdinaryRecoveryStaysRecovered`.
- [x] 1.15 Public Stop: a real component retry is waiting on the clock when `Component.Stop` is called; Stop returns
  after joining the clock and the worker, without panic, and advancing time runs no pass and reports nothing.
  Test: `TestStopJoinsAWaitingRetry`.
- [x] 1.16 Coverage and budget: a blocked run gate or a failing pass at the oldest alarm warns then; a younger
  admission, including the 257th, keeps its time and links; an admission during a successful pass stays owed and
  links; retries stop after the newest + 30 minutes; a covered retry starts no scan; a full queue requeues 30 s
  later without a report or a later stop time. Tests: `TestTheAlarmComesAtTheOldestRequestsBound`,
  `TestTheAlarmIsRaisedOnce`, `TestAYoungerRequestKeepsItsOwn30Minutes`,
  `TestASuccessCoversRequestsAcceptedBeforeItsDequeue`, `TestRetryingStops30MinutesAfterTheNewestRequest`,
  `TestACoveredRetryStartsNoScan`, `TestARetryMeetingAFullQueueTriesAgain`, `TestATransientFailureWarnsAtOnceAndStillLinks`.
- [x] 1.17 Both #662 probes replayed against D5: expiry racing with coverage, and a retry meeting a full queue
  across a covering success; the link, public health and later admissions' eligibility are checked and the outcome
  is recorded on #662 (the owner decides its closure). Tests: `TestAnAlarmAndACoveringSuccessAreOrdered`,
  `TestARetryMeetingAFullQueueTriesAgain`.
- [x] 1.18 Guard: an ordinary lifecycle request keeps its three attempts, WARN and recovery, and the links-only
  clock never retries it. Test: `TestOrdinaryLifecycleRequestsAreUnchanged`.

## 2. Implementation

- [x] 2.1 Per-path peer read set, first-install notification, frozen re-link marks and the coalesced worker (D1).
- [x] 2.2 Per-walk record of the parser's consumed inputs; seed keeps it; re-link compares before publishing (D2).
- [x] 2.3 Note sentence (D3).
- [x] 2.4 `LinksOnly` request field, validation, links-only attempt (D4).
- [x] 2.5 Superseded by 2.7 (D5 amended after review round 6). Index-lag retry, terminal WARN and health condition,
  Stop (D5).
- [x] 2.6 Seed link digests, the visibility listing and the links-only request in ast-source and doc-source (D4).
- [x] 2.7 Replace the deadline tracker, per-admission numbers, deadline buckets, retry ownership and per-pass retry
  goroutines with D5's owed record (`owedSince`, `sincePass`, `lastAdmit`, `retryAt`) and one clock beside the
  worker; acceptance, coverage and reporting under one lock; queue, request, sources and wire unchanged.

## 3. Verification

- [x] 3.1 `task lint`, `go test ./...`, `go test -race -tags=integration ./processor/ast-source/...
  ./processor/doc-source/... ./processor/supersession/... ./processor/code-context/... ./processor/mcp-gateway/...`,
  `task spec:check`, `scripts/ateam test-spec --base origin/main`.
- [x] 3.2 Overlay mutants (`scripts/ateam mutate`) of the missed-peer check, the consumed-input comparison, the
  visibility check and the links-only scope are each caught.
- [x] 3.3 Live on the mini in an isolated compose project with the #657 one-shot `rel.json` (never the `dogfood-*`
  stack): `code_impact {"query":"NewBodyResolver","limit":100}` lists `buildBodyResolver` with `linked_by`, and
  `code_context {"query":"buildPayloadRegistry"}` has `mentioned_in`; record both on the PR.

- [x] 3.4 Overlay mutants of D5's transitions (cover from `sincePass`, alarm from `owedSince`, stop from
  `lastAdmit`, the immediate non-index signal, the full-queue requeue) are each caught.
- [ ] 3.5 Independent review of the resulting head: a fresh `reviewed-by` record, under the continuation ruling for
  the later round, replaying 1.12–1.17.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only
  commit.
