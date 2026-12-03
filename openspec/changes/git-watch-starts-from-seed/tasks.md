## 0. Approval

- [x] 0.1 Proposal and design approved at the current digest.

## 1. The seed hands its checkout and HEAD to the poll loop (D1)

- [x] 1.1 Test first, path source (integration tag, `handler/git/handler_integration_test.go`): seed a scratch repository at A through the git-specific ingest entry point, commit B, then start the seeded watch with the returned checkout path and HEAD (50 ms poll). Premise: the baseline is the HEAD read when the loop starts (`handler/git/handler.go:308`), so on `main` (through `Watch`) no event arrives. Check: `go test -tags=integration -run TestGitHandler_SeededWatch_CommitBeforeWatchStartIsPublished ./handler/git/` — an event carries a commit state whose `source.git.commit-sha` is B's SHA.
- [x] 1.2 Test first, URL source (needs #545 on `main`): the same with the source's URL pointing at an upstream scratch repository and B pushed upstream after the seed. Premise: `Watch` pulls B (`handler.go:288`) and takes it as the baseline. Same check, subtest `url`.
- [x] 1.3 Implement D1: carry the resolved checkout path and the HEAD used to build the branch state from the successful seed into this source's poll loop. Pass those two values directly through the git component's startup sequence (`ingestOnce` → `runSeed` → `startPolling`, `processor/git-source/component.go:258`, `:287`, `:345`). Start the first comparison at that SHA. Keep the existing standalone `Watch` behaviour for callers starting without a seed. Check: 1.1 and 1.2 pass; existing `TestGitHandler_Watch_*` pass with `-race`; overlay mutant (seeded watch baselines on current HEAD) detected by `task mutate:check`.
- [x] 1.4 Test the component handoff (integration tag, `processor/git-source`): `ingestOnce` on a path repository at A, commit B, then `startPolling` with what `ingestOnce` returned; the publisher receives B's commit entity. Check: `go test -tags=integration -run TestStartPolling_FirstPollComparesAgainstTheSeed ./processor/git-source/`; overlay mutant (`startPolling` calls the standalone `Watch`) detected.

## 2. The seeded watch does not pull (D2)

- [x] 2.1 Test first (needs #545 on `main`): seed a URL-only source, remove the upstream, then start the seeded watch. Premise: `Watch`'s `resolveRepoPath` fails and returns an error (`handler.go:288`), so `startPolling` skips the loop (`processor/git-source/component.go:350`). Check: `go test -tags=integration -run TestGitHandler_SeededWatch_RemoteDownAtWatchStartStillPolls ./handler/git/` — the seeded watch returns a channel and no error; `WatchErrorCount` reaches at least 3 with no event; after restoring the upstream and pushing C, an event carries C's SHA.
- [x] 2.2 Implement D2: the seeded watch starts `pollLoop` on the seed's path and does not call `resolveRepoPath`. Check: 2.1 passes; `TestGitHandler_Watch_ReturnsNilWhenDisabled` and every `TestGitHandler_Watch_*` pass with `-race`; overlay mutant (seeded watch resolves first) detected.

## 3. Documents and gates

- [x] 3.1 ROADMAP beta.13 bullet. Check: `task verify`; `go test -race -tags=integration ./handler/git/ ./processor/git-source/`.

## 4. Close

- [ ] 4.1 Archive the change once the review record approves.
