## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Baseline from the seed (D1)

- [ ] 1.1 Test first, path source (integration tag, `handler/git/handler_integration_test.go`): ingest a scratch repository at A through `IngestEntityStates`, commit B, then `Watch` (50 ms poll). Premise: the baseline is the HEAD read when the loop starts (`handler/git/handler.go:308`), so on `main` no event arrives. Check: `go test -tags=integration -run TestGitHandler_Watch_CommitBeforeWatchStartIsPublished ./handler/git/` — an event carries a commit state whose `source.git.commit-sha` is B's SHA; fails on `main` by timeout.
- [ ] 1.2 Test first, URL source (needs #545 on `main`): the same with the source's URL pointing at an upstream scratch repository and B pushed upstream after the ingest. Premise: `Watch` pulls B (`handler.go:288`) and takes it as the baseline. Same check, subtest `url`.
- [ ] 1.3 Implement D1: record `{path, head}` on a successful `IngestEntityStates`, keyed by the source's configured location; `pollLoop` starts from the recorded HEAD when present. Check: 1.1 and 1.2 pass; existing `TestGitHandler_Watch_*` pass with `-race`; overlay mutant (baseline from current HEAD) detected by `task mutate:check`.

## 2. Watch start without a pull (D2)

- [ ] 2.1 Test first (needs #545 on `main`): ingest a URL-only source, remove the upstream, then `Watch`. Premise: `Watch`'s `resolveRepoPath` fails and returns an error (`handler.go:288`), so `startPolling` skips the loop (`processor/git-source/component.go:350`). Check: `go test -tags=integration -run TestGitHandler_Watch_RemoteDownAtWatchStartStillPolls ./handler/git/` — `Watch` returns a channel and no error; `WatchErrorCount` reaches at least 3 with no event; after restoring the upstream and pushing C, an event carries C's SHA.
- [ ] 2.2 Implement D2: `Watch` uses the recorded path when one exists and does not call `resolveRepoPath`. Check: 2.1 passes; `TestGitHandler_Watch_ReturnsNilWhenDisabled` and every `TestGitHandler_Watch_*` pass with `-race`; overlay mutant (always resolve) detected.

## 3. Documents and gates

- [ ] 3.1 ROADMAP beta.13 bullet. Check: `task verify`; `go test -race -tags=integration ./handler/git/ ./processor/git-source/`.

## 4. Close

- [ ] 4.1 Archive the change once the review record approves.
