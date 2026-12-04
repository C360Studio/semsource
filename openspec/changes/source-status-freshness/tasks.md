## 0. Approval

- [x] 0.1 Proposal and design approved.

## 1. Report fields (D1)

- [x] 1.1 Test first: `processor/source-manifest` — a `sourcestatus.Report` with `head_commit` and `last_fetch_at` decodes strictly and `buildStatus` serves both on `SourceStatus`; a report without them omits both keys. Check: `go test -run TestStatusCarriesGitFreshness ./processor/source-manifest/`.
- [x] 1.2 Add the fields to `internal/sourcestatus.Report` and `SourceStatus`; copy them in `buildStatus`. Done: 1.1 failed first on the strict decode (`unknown field "head_commit"`), now passes; overlay mutants dropping either copy in `buildStatus` detected; `fullReport` in `internal/sourcestatus/report_test.go` carries both fields for the every-field wire guard.

## 2. Git handler freshness and poll errors (D2, D3)

- [x] 2.1 Merge `main` once PR #554 has landed (never rebase). Done: merged `origin/main` at `a27194f` (ROADMAP conflict kept both bullets).
- [x] 2.2 Test first (integration tag, `handler/git`, `TestGitHandler_Freshness`): a URL-only source over a scratch upstream, seeded with `IngestSeed` and watched with `WatchSeeded`. Subtests, each asserting literal SHAs from the fixture: (a) after the seed, `head` is `Seed.Head` and `fetchedAt` is set; (b) an unchanged poll advances `fetchedAt` only; (c) an upstream commit: once the change event is received, `head` is its SHA; (d) upstream removed: three failed polls keep `head` and `fetchedAt` and set a poll error naming the fetch; restoring upstream clears it on the next unchanged-HEAD poll; (e) upstream rewound to an ancestor: the failed tip check keeps `fetchedAt` (the pull inside `resolveRepoPath` succeeded); (f) an upstream commit whose rebuild fails (package-internal seam on the rebuild): `fetchedAt` advances, `head` is kept, a poll error is set. A path source never sets `fetchedAt`. Check: `go test -race -tags=integration -run TestGitHandler_Freshness ./handler/git/`. Done in `handler/git/freshness_integration_test.go`; the rebuild seam is `SetRebuildHook` in `handler/git/export_test.go` over an atomic hook field that is nil in production.
- [x] 2.3 Test first: `processor/git-source` `TestBuildStatusReportFreshness` drives the observable sequence seed error, successful seed, poll failure, recovery: `last_error` is the seed's error, then absent, then `WATCH_FAILED` with the cause and its timestamp, then absent; `head_commit` and `last_fetch_at` come from the handler's snapshot. Check: `go test -run TestBuildStatusReportFreshness ./processor/git-source/`. Done in `processor/git-source/status_freshness_test.go` with the real handler over a scratch upstream; the seed steps call `RecordAttempt` as `runSeed` does.
- [x] 2.4 Implement D2 and D3. Check: 2.2 and 2.3 pass; `task mutate:check` on the recording points (including a `fetchedAt` write moved into `resolveRepoPath`, which 2.2(e) must detect) and the error selection. Done: overlay mutants detected: fetch time written in `resolveRepoPath` (caught by 2.2(e)), no fetch time after `followRemote`, no Head at hand-off, no seed Head, path source given a fetch time, poll error unrecorded on fetch or rebuild failure, not cleared on an unchanged poll, not cleared at hand-off (detected 3/3 once 2.2 asserts the first snapshot naming the new Head), seed error always or poll error only, and either report field dropped. 2.2 passed 3 runs with `-race`.

## 3. Guidance (D5) and gates

- [x] 3.1 `source_status` tool description ("built and handed to publication"; delivery and indexing can still be in flight) and `deploy/dogfood/README.md` "Rules for agents"; ROADMAP beta.13 bullet. Written ahead of section 2 (no #554 dependency); the `source_status` description gains one freshness sentence (tools/list 9377 of 10240 bytes after merging `main` at `780dcf0`, whose budget rose from 8192). Check: `task verify`, `go test -race -tags=integration ./handler/git/ ./processor/git-source/ ./processor/source-manifest/`. Done: `task verify` exit 0; `go test -race -tags=integration ./handler/git/ ./processor/git-source/ ./processor/source-manifest/ ./internal/sourcestatus/ ./processor/mcp-gateway/` ok.

## 4. Review round 1 (REQUEST CHANGES at `377d847`, https://github.com/C360Studio/semsource/pull/558#issuecomment-7424146389)

- [x] 4.1 (High) One revision per build. Premise: a changed poll recorded the SHA it sampled, but both rebuilds read HEAD again and `listCommits` walked implicit HEAD, so the event and status could name different commits. Fix: `ingestRaw` and `ingestStates` take a revision (HEAD read once when empty); `listCommits`/`gitLog` walk from it; a poll rebuilds both at `currentSHA`, which is the handed-off revision, the next baseline and `Head`. Check: `go test -race -tags=integration -run 'TestGitHandler_Freshness/checkout_moving' ./handler/git/` (the hook commits C after the poll sampled B and holds the next poll, so the first event and its status are compared before any repair; 3 runs). Overlay mutants detected: typed rebuild unpinned, raw rebuild unpinned, `git log` from implicit HEAD.
- [x] 4.2 (Medium) A seed whose build fails after a successful clone or pull keeps its fetch time; Head waits for a build. Check: `go test -race -tags=integration -run 'TestGitHandler_Freshness/seed_build' ./handler/git/` (upstream with no commit: the clone succeeds, the branch read fails). Overlay mutants detected: fetch time only on success, resolution time dropped on the branch error, fetch time written after a failed clone (subtest `seed_whose_clone_fails`). Writing Head on failure survives as equivalent: a failed build returns an empty Seed and a source never re-seeds after a success.
- [x] 4.3 (Medium) The failed-rebuild subtest makes its commit and lower bound before `WatchSeeded`, so the bound precedes any fetch.
- [x] 4.4 (Non-blocking) `TestBuildStatusReportFreshness` stops its publisher in cleanup (Start detaches from its context); 5 race runs.

## 5. Close

- [ ] 5.1 Archive the change once the review record approves.
