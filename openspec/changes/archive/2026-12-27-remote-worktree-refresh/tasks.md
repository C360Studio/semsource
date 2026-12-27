# A remote multi-branch source's branches follow their remote — tasks

## 0. Approval

- [x] 0.1 Owner approves `proposal.md`, `design.md` and the spec deltas.

## 1. workspace (tests first; each cites the new or a modified Requirement)

- [x] 1.1 `RefreshBranch(ctx, checkoutPath, branch, Options)` on a `--depth 1` checkout: in a linked worktree made as
  `EnsureRemoteBranch` makes it, and in the primary checkout for its mapped default branch, it brings a new remote
  commit and leaves every `refs/remotes/origin/*` as it was before the call (the tracking-ref assertion lives here,
  not end to end, since the clone's own seed may move `origin/main`); a rewound and a diverged remote are errors with HEAD unchanged;
  refuses a branch starting with `-` (D1).
- [x] 1.2 `BranchWatcher` admission for a remote refreshes each branch whose local branch already existed (the
  primary checkout's included) and not one fetched this boot; a refresh failure keeps the branch admitted and is
  reported to the caller (D2, D3).

## 2. Boot discovery

- [x] 2.1 `config.expandMultiBranch`: a refresh failure appends `could not be refreshed: <b>` to `Error`, keeps the
  branch in `Admitted`, not in `Skipped`; `planDiscovery` does not mark the parent failed (D3).
- [x] 2.2 `processor/source-manifest` `checkWatch` keeps an ok or capped boot's `Error` in the runtime discovery status,
  not only when branches were skipped, so the refresh failure stays named until a restart (found by task 4.3; D3).

## 3. git handler

- [x] 3.1 A git source with URL, path and branch slug whose path is not the directory
  `filepath.Join(workspace_dir, URLToSlug(url))` follows its branch each poll via `RefreshBranch`, for a linked
  worktree and for a separate existing clone: a commit pushed after start produces a change event; a rewind is a
  failed poll (one `Warn`, `Info` on recovery); `FetchedAt` advances on success; a parent directory not yet cloned
  is not shared (D2, D4).
- [x] 3.2 The same source whose path is that directory, reached through a symlinked and through a relative
  `workspace_dir`, fetches nothing and reports no `FetchedAt`; it emits a change event once another writer moves HEAD.
  A `Stat` error other than not-exist is a failed poll. A source with a path and no branch slug never fetches (D2).

## 4. End to end

- [x] 4.1 Remote source matching `main` and `feature/*`, both advancing upstream: after a restart both checkouts are at
  the new tips at ready and the changed file's entities carry the new content; while running, a commit to each branch reaches its own branch's entity IDs, feature/b reports
  `last_fetch_at`, main's branch source reports none (extends `TestE2E_RemoteBranchDiscoveredAcrossRestarts` or a
  sibling).
- [x] 4.2 A source with `path` to an existing clone on `main`, its URL, `branches` `main` and `feature/*` and a
  separate workspace directory: a commit pushed to `main` after start reaches main's branch entities and its
  `last_fetch_at`.
- [x] 4.3 A force-pushed feature branch stays admitted at its commit with `could not be refreshed` in the discovery
  `error` after a restart.

## 6. Review round 1 (REQUEST CHANGES at 643a4f3)

- [x] 6.1 `RefreshBranch`'s branch guard compares `git symbolic-ref -q HEAD` with `refs/heads/<b>` (not `--abbrev-ref`,
  which prints `heads/<b>` beside a same-name tag) and fails closed on a detached HEAD; tests: maintenance branch `v1`
  with tag `v1` at the workspace, boot and watch levels, detached HEAD refused.

## 5. Verification and archive

- [x] 5.1 `task verify`, `go test -race -tags=integration ./workspace/ ./config/ ./handler/git/ ./cmd/semsource/`,
  `ateam mutate` on `RefreshBranch`, the boot refresh choice and the handler's shared-directory test.
- [x] 5.2 Archive the change after the approving review record.
