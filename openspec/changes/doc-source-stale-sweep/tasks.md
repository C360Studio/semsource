# Tasks: doc-source stale sweep

## 0. Approval


## 1. Request scope (D4, #457)

- [x] 1.1 One request builder from the configured root; `rootsForPath` returns configured roots and makes the event
  path absolute. Premise: `processor/doc-source/component.go:618-652`. Check: table test with literal systems, owner
  and absolute `RootPath` for `docs`, `docs/guides`, `../shared/docs`, an absolute root and a set `project`; a delete
  event `docs/a.md` under root `docs` sends one request.

## 2. Independent roots (D3)

- [x] 2.1 A watching source indexes and watches each root on its own; an unavailable root is retried on the tick.
  Premise: `component.go:293-333`, `:380-416`. Check: with roots `docs` and a missing directory, `docs` is indexed,
  swept and watched while the phase stays `ingesting` with an error; the directory appears, is indexed and swept, and
  the error clears; the missing directory is never created and its documents stay unmarked.
- [x] 2.2 Document directory watches start on existing roots only: the recursive setup without `MkdirAll`, behind an
  internal option; regular files skip watcher setup (#739). Premise: `handler/internal/fswatcher/fswatcher.go:177-186`,
  `:218-241`; `handler/doc/watcher.go:44-60`. Check: remove the directory between its successful seed and watcher
  startup, at a test hook, not by timing: it is not recreated, no sweep is requested for it, its sibling is still
  indexed, watched and swept, and it is indexed, watched and swept after it returns. The same with a removed
  `README.md`: no directory appears in its place. A directory a later tick finds missing recovers the same way. A
  watcher without the option still creates its root. A watch failure on a root that exists leaves its sweeps running.
- [x] 2.3 A missing single-file root is recognised from its stored `.` document. Premise:
  `handler/doc/entities.go:81-88`, `:374`. Check: restart with `README.md` and `docs/a.md` removed sweeps both and
  marks both; a root the graph does not know, another root's owner, a missing parent, and a failed read each leave it
  unavailable; the file returning is indexed again.
- [x] 2.4 `watch: false` is unchanged: no sweep, and its seed still waits for every root. Check: existing link tests
  pass, plus one asserting no marking request.

## 3. Sweeps and triggers (D1, D2)

- [x] 3.1 Sweep after settling, then every 2 hours, with refusals re-sent on the next tick. Premise:
  `component.go:653-665`, `:736-742`. Check, with injected clock, ticks and sender: one sweep per root after settling;
  nothing before 2 hours; a sweep at 2 hours with no watcher and no change; a refused sweep and a refused trigger
  re-sent on the next tick; an accepted trigger does not move the 2 hours.
  Added while implementing: each sweep first asks the graph for one entity and counts no answer as a refusal. The
  end-to-end test showed a small seed settling before the graph's listing responder is up, so the accepted pass failed
  and nothing would have repeated it for 2 hours (`TestSweepWaitsForTheGraphToAnswer`).
- [x] 3.2 A create triggers a pass after its publish. Premise: `component.go:439-470`. Check: a create sends one
  request, a modify none.
- [x] 3.3 Recovery against the real decision code. Check: a file removed only while a pass runs is marked, then
  cleared by the next sweep; two failed passes are followed by a third that marks a deleted document.
- [x] 3.4 Stop joins the ticker, root retries and watchers within its context. Check: `-race` test stopping during a
  held request.

## 4. End to end

- [x] 4.1 Black-box test in `test/e2e/`: ingest `README.md` and `docs/a.md`, stop, delete both, start, and both carry
  `entity.lifecycle.stale`; recreate `docs/a.md`, and its marker is gone.

## 4a. Review round 1 (PR #738, at 6756c1a)

- [x] 4a.1 A root is checked again after the graph's listing and before any sweep is sent. Check:
  `TestDirectoryGoneDuringTheListingIsNotSwept`.
- [x] 4a.2 Each root has its own sender, so sibling work and a draining publisher cannot delay a refused request. Check:
  `TestRefusedRequestDoesNotWaitForOthers`.
- [x] 4a.3 Each tick checks what a root is now: file and directory swaps are indexed again, and a deleted file whose
  directory goes is unavailable. Check: `TestRootThatChangesKindIsIndexedAgain`,
  `TestDeletedFileWhoseDirectoryGoesIsUnavailable`.
- [x] 4a.4 Two systems on one directory each get a trigger. Check: `TestTwoSystemsOnOneDirectoryAreBothTriggered`.
- [x] 4a.5 Tests wait on signals, not on `time.Sleep`.

## 4b. Review round 2 (PR #738, at c440b56)

- [x] 4b.1 A root last seen as a directory is never taken for a deleted file. Check:
  `TestMissingDirectoryIsNotTakenForAnEarlierFile`.
- [x] 4b.2 A retry reaches the staleness service within a minute with a slow listing: senders tick every 30 s and the
  listing gets 20 s. Check: `TestRetryWithASlowListingStaysWithinAMinute`.

## 4c. Ruling on the round 2 question (option B)

- [x] 4c.1 For documents and their passages, a directory at the file path counts as missing. Premise:
  `processor/supersession/lifecycle.go:476-489`, `:517-522`, `:704-709`. Check, through the pass: a `.` document and a
  child document with its passages are marked when a directory takes the file's place, keep the marker through later
  passes, and are cleared when the file returns; a code folder at an existing directory, a media path, a config path
  and an absent-set request are judged as before. Tests: `TestDirectoryInPlaceOfADocumentCountsAsMissing`,
  `TestDirectoryRuleIsForDocumentsOnly`.
- [x] 4c.2 `TestE2E_DocStaleSweepAcrossRestart` passes on the final code.
- [x] 4c.3 The mixed file and directory history after a restart is filed as #742, not fixed here.

## 5. Finish

- [x] 5.1 `task verify` green.
- [ ] 5.2 Archive the change after the approving review record.

Gate files: none will be touched (`Taskfile.yml`, `.agents/review-policy.json`, `.agents/hosts/`,
`.github/workflows/merge-check.yml`).
