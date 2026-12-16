# Tasks: seed sweep boot race

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. The service waits for the graph (D1)

- [ ] 1.1 The worker runs no pass until a one-entity listing is answered. Premise:
  `processor/supersession/component.go:218`. Check, with a fake graph that refuses the first listings: a request
  accepted meanwhile runs once after the first answer and marks its missing file; requests keep their order; a
  `response_too_large` reply ends the wait.
- [ ] 1.2 A minute without an answer enters the failing condition once, and the next successful pass clears it. Check:
  fake clock test on the health report.
- [ ] 1.3 Stop during the wait returns within its context. Check: `-race` test.

## 2. Refused seed sweeps (D2)

- [ ] 2.1 One helper sends again every 30 seconds until accepted; `Roots.Sweep` and cfgfile use it. Premise:
  `internal/rootlifecycle/roots.go:102-107`, `processor/cfgfile-source/component.go:495-497`. Check: a sender refusing
  twice gets three requests per root and then no more; a cancelled context ends it; a `watch: false` source sends none.

## 2a. Transient seed sweep failures (D3, judge's ruling)

- [ ] 2a.1 The optional request field, set by `Roots.Sweep` and cfgfile's seed sweep only; a links-only request carrying
  it is refused. Premise: `graph/lifecycle.go` `LifecycleRunRequest`; `lifecycle.go` `validateLinksOnly`. Check: seed
  requests carry it, watch triggers do not, and an unmarked request is encoded as before.
- [ ] 2a.2 The existing loop retries a marked request on transient listing or marker failures. Premise:
  `processor/supersession/lifecycle.go:154-189`. Check: the readiness probe succeeds, the first listing fails, the next
  succeeds, and with no further source event the missing file is marked and the restored file cleared. Also: the same
  for a failed marker write; three transient failures stop and report once; truncation, and a transient failure joined
  with a permanent one, run once; cancellation stops it; an unmarked request runs once
  (`TestOrdinaryLifecycleRequestsAreUnchanged` still passes); a later queued request runs after the retries.

## 3. End to end

- [x] 3.1 `TestE2E_ConfigAndMediaSweepAcrossRestart` shows whether the sweep is lost. It is: fails at PR #743's test
  commit for both sources.
- [ ] 3.2 The same test passes, with the marker set after a delete while down and cleared after a recreate while down.

## 4. Close

- [ ] 4.1 `task verify`, the integration tests of the touched packages, and `-race` on them.
- [ ] 4.2 Archive this change after the approving review record.
