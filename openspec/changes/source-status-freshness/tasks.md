## 0. Approval

- [x] 0.1 Proposal and design approved.

## 1. Report fields (D1)

- [x] 1.1 Test first: `processor/source-manifest` — a `sourcestatus.Report` with `head_commit` and `last_fetch_at` decodes strictly and `buildStatus` serves both on `SourceStatus`; a report without them omits both keys. Check: `go test -run TestStatusCarriesGitFreshness ./processor/source-manifest/`.
- [x] 1.2 Add the fields to `internal/sourcestatus.Report` and `SourceStatus`; copy them in `buildStatus`. Done: 1.1 failed first on the strict decode (`unknown field "head_commit"`), now passes; overlay mutants dropping either copy in `buildStatus` detected; `fullReport` in `internal/sourcestatus/report_test.go` carries both fields for the every-field wire guard.

## 2. Git handler freshness and poll errors (D2, D3)

- [ ] 2.1 Merge `main` once PR #554 has landed (never rebase).
- [ ] 2.2 Test first (integration tag, `handler/git`, `TestGitHandler_Freshness`): a URL-only source over a scratch upstream, seeded with `IngestSeed` and watched with `WatchSeeded`. Subtests, each asserting literal SHAs from the fixture: (a) after the seed, `head` is `Seed.Head` and `fetchedAt` is set; (b) an unchanged poll advances `fetchedAt` only; (c) an upstream commit: once the change event is received, `head` is its SHA; (d) upstream removed: three failed polls keep `head` and `fetchedAt` and set a poll error naming the fetch; restoring upstream clears it on the next unchanged-HEAD poll; (e) upstream rewound to an ancestor: the failed tip check keeps `fetchedAt` (the pull inside `resolveRepoPath` succeeded); (f) an upstream commit whose rebuild fails (package-internal seam on the rebuild): `fetchedAt` advances, `head` is kept, a poll error is set. A path source never sets `fetchedAt`. Check: `go test -race -tags=integration -run TestGitHandler_Freshness ./handler/git/`.
- [ ] 2.3 Test first: `processor/git-source` `TestBuildStatusReportFreshness` drives the observable sequence seed error, successful seed, poll failure, recovery: `last_error` is the seed's error, then absent, then `WATCH_FAILED` with the cause and its timestamp, then absent; `head_commit` and `last_fetch_at` come from the handler's snapshot. Check: `go test -run TestBuildStatusReportFreshness ./processor/git-source/`.
- [ ] 2.4 Implement D2 and D3. Check: 2.2 and 2.3 pass; `task mutate:check` on the recording points (including a `fetchedAt` write moved into `resolveRepoPath`, which 2.2(e) must detect) and the error selection.

## 3. Guidance (D5) and gates

- [ ] 3.1 `source_status` tool description ("built and handed to publication"; delivery and indexing can still be in flight) and `deploy/dogfood/README.md` "Rules for agents"; ROADMAP beta.13 bullet. Written ahead of section 2 (no #554 dependency); the `source_status` description was compacted to keep tools/list under its 8192-byte budget (8185 B). Check: `task verify`, `go test -race -tags=integration ./handler/git/ ./processor/git-source/ ./processor/source-manifest/`.

## 4. Close

- [ ] 4.1 Archive the change once the review record approves.
