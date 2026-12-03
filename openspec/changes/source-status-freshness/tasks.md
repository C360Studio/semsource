## 0. Approval

- [ ] 0.1 Proposal and design approved. Hold: OPEN-Q proposal awaits owner approval

## 1. Report fields (D1)

- [ ] 1.1 Test first: `processor/source-manifest` — a `sourcestatus.Report` with `head_commit` and `last_fetch_at` decodes strictly and `buildStatus` serves both on `SourceStatus`; a report without them omits both keys. Check: `go test -run TestStatusCarriesGitFreshness ./processor/source-manifest/`.
- [ ] 1.2 Add the fields to `internal/sourcestatus.Report` and `SourceStatus`; copy them in `buildStatus`.

## 2. Git handler freshness and poll errors (D2, D3)

- [ ] 2.1 Merge `main` once PR #554 has landed (never rebase).
- [ ] 2.2 Test first (integration tag, `handler/git`): a URL-only source watched over a scratch upstream. After the seed, `Freshness()` names the seed HEAD (literal SHA from the fixture) and a non-zero fetch time; after an upstream commit, the change event's commit SHA becomes `head`; after upstream is removed, three failed polls leave `head` and `fetchedAt` unchanged and set a poll error naming the fetch; restoring upstream clears it. A path source never sets `fetchedAt`. Check: `go test -race -tags=integration -run TestGitHandler_Freshness ./handler/git/`.
- [ ] 2.3 Test first: `processor/git-source` `buildStatusReport` reports the handler's freshness and the more recent of the seed and poll errors as `last_error`, a poll error with code `WATCH_FAILED`. Check: `go test -run TestBuildStatusReportFreshness ./processor/git-source/`.
- [ ] 2.4 Implement D2 and D3. Check: 2.2 and 2.3 pass; `task mutate:check` on the recording points and the error merge.

## 3. Guidance (D5) and gates

- [ ] 3.1 `source_status` tool description and `deploy/dogfood/README.md` "Rules for agents"; ROADMAP beta.13 bullet. Check: `task verify`, `go test -race -tags=integration ./handler/git/ ./processor/git-source/ ./processor/source-manifest/`.

## 4. Close

- [ ] 4.1 Archive the change once the review record approves.
