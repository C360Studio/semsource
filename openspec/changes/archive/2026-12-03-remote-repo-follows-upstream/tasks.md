## 0. Approval

- [x] 0.1 Proposal and design approved by judge.

## 1. Fetch on every poll (D1, D2)

- [x] 1.1 Test first: in `handler/git` (integration tag), an upstream scratch repository watched through its path as the URL (`WorkspaceDir` a temp dir, 50 ms poll); one commit added to upstream after `Watch` returns. Premise: `pollLoop` reads only local HEAD (`handler/git/handler.go` `rootedHead`), so on `main` no event arrives. Check: `go test -tags=integration -run TestGitHandler_Watch_RemoteSourceFollowsRemote ./handler/git/` — an event carries a commit state whose `source.git.commit-sha` equals the upstream commit's SHA; fails on `main` by timeout.
- [x] 1.2 Test first: the same source with upstream removed after `Watch` returns. Check: `go test -tags=integration -run TestGitHandler_Watch_FailedFetchCountedAndWarnedOnce ./handler/git/` — three failures observed through `WatchErrorCount` (at least 3), exactly one `Warn` names the fetch, no event; restoring upstream then logs one recovery `Info`.
- [x] 1.3 Implement D1 and D2 in `pollLoop`. Check: 1.1 and 1.2 pass; existing `TestGitHandler_Watch_*` pass with `-race`; mutation on the `remote` branch and the transition flag via `task mutate:check`. Done: overlay mutants (no fetch, Warn every poll, no recovery Info, uncounted failure) detected; forcing the fetch on for a path source is equivalent, since `resolveRepoPath` on a path does not fetch, and `TestGitHandler_Watch_PathSourceDoesNotFetch` pins that a path source never fetches.

## 2. `poll_interval` on git children (D3)

- [x] 2.1 Test first: `config` `TestRepoExpansionForwardsPollInterval` (file `config/expand_poll_interval_test.go`), single-branch, per-branch and parent clone, `""` and `"5m"`. Check: `go test -run TestRepoExpansionForwardsPollInterval ./config/`.
- [x] 2.2 Implement D3 in `expandSingleBranch`, `expandBranchSources` and `ParentCloneEntry`, and D4: `compositionGeneration` 6 to 7 in `cmd/semsource/run.go` (its comment names 7) and generation-7 entries in both fingerprint maps of `cmd/semsource/composition_fingerprint_test.go`. Check: 2.1 passes; `go test -run 'TestCompositionFingerprint|TestBuildSemstreamsConfigVersion|TestTierZeroWiring' ./cmd/semsource/`.

## 3. Documents and gates

- [x] 3.1 ROADMAP beta.13 bullet, with the upgrade note: add runtime-added sources to the file before upgrading (D4). Check: `task verify`, `go test -race -tags=integration ./handler/git/ ./config/`.

## 4. Review round 1 (REQUEST CHANGES at `884a99c`, https://github.com/C360Studio/semsource/pull/545#issuecomment-7380558562)

- [x] 4.1 Test first, then implement (blocking): a poll succeeds only when the checkout's HEAD is its fetched tracking tip. Premise: `git pull --ff-only` exits 0 when HEAD is ahead of a rewound remote (`workspace/workspace.go:294`), so the poll saw an unchanged HEAD and reported nothing. Fix: `followRemote` in `handler/git/handler.go` compares HEAD with `@{upstream}` after `resolveRepoPath`; a mismatch takes the counted failure path (D2) and the checkout is kept. A divergent remote already failed the pull and now has a test too. `design.md` is unchanged: editing it would stale the approved digest, and D1/D2 already require a failed fast-forward to be counted; the scenario is added to the spec delta. Check: `go test -race -tags=integration -run TestGitHandler_Watch_RemoteRewindOrDivergenceIsAFailedPoll ./handler/git/`. Default and explicit branch × rewind and diverge: a forward update is published first (the control); three mismatched polls are counted with one `Warn` and no event; HEAD is kept; restoring the tip logs one `Info`. With the tip check disabled (overlay mutant), both rewind subtests fail.
- [x] 4.2 Non-blocking: `TestGitHandler_Watch_PathSourceDoesNotFetch` now fails on a closed channel and requires the event to carry one of its local commits.
- [x] 4.3 Non-blocking: the seed-to-watch startup window, which predates this change, is filed as #549 with no milestone.

## 5. Close

- [x] 5.1 Archive the change once the review record approves (round 2 APPROVE at `e4c3024`, https://github.com/C360Studio/semsource/pull/545#issuecomment-7384269596).
