# A remote multi-branch source's branches follow their remote — tasks

## 0. Approval

- [ ] 0.1 Owner approves `proposal.md`, `design.md` and the spec deltas.
  Hold: OPEN-Q proposal awaits owner approval

## 1. workspace (tests first; each cites the new or a modified Requirement)

- [ ] 1.1 `RefreshRemoteBranch(ctx, worktreePath, branch, Options)` on a `--depth 1` checkout with a worktree made as
  `EnsureRemoteBranch` makes it: brings a new remote commit; leaves `refs/remotes/origin/*` unchanged; a rewound
  remote and a diverged remote are errors with HEAD unchanged; refuses a branch starting with `-` (D1).
- [ ] 1.2 `BranchWatcher` admission for a remote refreshes a branch whose local branch already existed and not one
  fetched this boot; a refresh failure keeps the branch admitted and is reported to the caller (D2, D3).

## 2. Boot discovery

- [ ] 2.1 `config.expandMultiBranch`: a refresh failure appends `could not be refreshed: <b>` to `Error`, keeps the
  branch in `Admitted`, not in `Skipped` (D3).

## 3. git handler

- [ ] 3.1 A git source with URL, path and branch slug follows its remote each poll via `RefreshRemoteBranch`:
  a pushed commit produces a change event; a rewind is a failed poll (one `Warn`, `Info` on recovery); `FetchedAt`
  advances on success. A source with a path and no branch slug still never fetches (D2, D4).

## 4. End to end

- [ ] 4.1 `TestE2E_RemoteBranchDiscoveredAcrossRestarts` (or a sibling): after feature/b is admitted, stop, commit to
  feature/b upstream, boot again; at ready the worktree HEAD is the remote tip and the changed file's entity carries
  the new content.

## 5. Verification and archive

- [ ] 5.1 `task verify`, `go test -race -tags=integration ./workspace/ ./config/ ./handler/git/ ./cmd/semsource/`,
  `ateam mutate` on `RefreshRemoteBranch` and the handler's `followBranch` choice.
- [ ] 5.2 Archive the change after the approving review record.
