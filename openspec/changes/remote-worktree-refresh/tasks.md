# A remote multi-branch source's branches follow their remote — tasks

## 0. Approval

- [ ] 0.1 Owner approves `proposal.md`, `design.md` and the spec deltas.
  Hold: OPEN-Q proposal awaits owner approval

## 1. workspace (tests first; each cites the new or a modified Requirement)

- [ ] 1.1 `RefreshBranch(ctx, checkoutPath, branch, Options)` on a `--depth 1` checkout: in a linked worktree made as
  `EnsureRemoteBranch` makes it, and in the primary checkout for the default branch, it brings a new remote commit
  and leaves every `refs/remotes/origin/*` unchanged; a rewound and a diverged remote are errors with HEAD unchanged;
  refuses a branch starting with `-` (D1).
- [ ] 1.2 `BranchWatcher` admission for a remote refreshes each branch whose local branch already existed (the
  primary checkout's included) and not one fetched this boot; a refresh failure keeps the branch admitted and is
  reported to the caller (D2, D3).

## 2. Boot discovery

- [ ] 2.1 `config.expandMultiBranch`: a refresh failure appends `could not be refreshed: <b>` to `Error`, keeps the
  branch in `Admitted`, not in `Skipped`; `planDiscovery` does not mark the parent failed (D3).

## 3. git handler

- [ ] 3.1 A git source with URL, path and branch slug whose path is a linked worktree follows its branch each poll via
  `RefreshBranch`: a pushed commit produces a change event; a rewind is a failed poll (one `Warn`, `Info` on
  recovery); `FetchedAt` advances on success (D2, D4).
- [ ] 3.2 The same source whose path is the primary checkout fetches nothing and reports no `FetchedAt`; it emits a
  change event once another writer moves HEAD. A source with a path and no branch slug never fetches (D2).

## 4. End to end

- [ ] 4.1 Remote source matching `main` and `feature/*`, both advancing upstream: after a restart both checkouts are at
  the new tips at ready, the changed file's entities carry the new content, and `origin/main` was not moved by boot's
  refresh; while running, a commit to each branch reaches its own branch's entity IDs, feature/b reports
  `last_fetch_at`, main's branch source reports none (extends `TestE2E_RemoteBranchDiscoveredAcrossRestarts` or a
  sibling).
- [ ] 4.2 A force-pushed feature branch stays admitted at its commit with `could not be refreshed` in the discovery
  `error` after a restart.

## 5. Verification and archive

- [ ] 5.1 `task verify`, `go test -race -tags=integration ./workspace/ ./config/ ./handler/git/ ./cmd/semsource/`,
  `ateam mutate` on `RefreshBranch`, the boot refresh choice and the handler's linked-worktree test.
- [ ] 5.2 Archive the change after the approving review record.
