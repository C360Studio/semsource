# Design: a remote multi-branch source's branches follow their remote

## Context

- Boot admission (`workspace.BranchWatcher` admission, `workspace/branchwatcher.go`): for each listed match within the
  cap, an existing worktree supplies the path; otherwise `EnsureRemoteBranch` (does nothing when `refs/heads/<b>`
  exists, else `git fetch --depth 1 origin refs/heads/<b>`, `git branch <b> FETCH_HEAD`, upstream config) and
  `EnsureWorktree`. Nothing moves an existing local branch.
- The branch's `git` child is `{type: git, url, path: <worktree>, branch, branch_slug}`
  (`config/expand.go` `expandBranchSources`; `internal/sourcespawn/components.go` maps all four to the git-source
  config). Its handler treats any path as local: `resolveRepoPath` returns it after `RequireRepoRoot`, and `pollLoop`
  follows the remote only when `cfg.GetPath() == ""`. `followRemote` checks HEAD against `@{upstream}`.
- A git child with a URL, a path and a branch slug is produced only by multi-branch expansion of a source with a URL,
  which boot treats as remote (`config/expand.go` `expandMultiBranch`: `remote` when `src.URL != ""`). A local
  multi-branch source's children carry no URL; an operator's single `git` source with both `url` and `path` carries
  no branch slug.
- Measured on git 2.50.1 against a `file://` remote, with a `--depth 1` checkout, a feature branch made as
  `EnsureRemoteBranch` makes it, and its linked worktree (scratch fixture, 2026-12-27):
  - `git rev-parse @{upstream}` in the worktree fails (`upstream branch 'refs/heads/feature/b' not stored as a
    remote-tracking branch`), so `followRemote`'s tip check cannot be reused.
  - `FETCH_HEAD` is per worktree (`.git/worktrees/<id>/FETCH_HEAD`).
  - `git pull --ff-only` in the worktree fetches the branch and also updates `refs/remotes/origin/main`. Run
    alongside the checkout's own `git pull --ff-only` (the default branch's poll), the worktree's pull failed 15 of 15
    rounds (`cannot lock ref 'refs/remotes/origin/main'`).
  - `git fetch origin refs/heads/feature/b` then `git merge --ff-only FETCH_HEAD` updates no remote-tracking ref. With
    two feature worktrees and the checkout's pull run concurrently, 0 of 30 rounds failed; each reached its remote
    tip and the checkout stayed shallow.

## Goals / Non-Goals

Goals: an admitted remote branch's checkout is at its remote tip after each boot and, when watched, within one poll
of a push; a failure is visible in status. Non-goals: as in the proposal.

## Decisions

### D1. One refresh operation: `workspace.RefreshRemoteBranch(ctx, worktreePath, branch, Options)`

After `validateBranchName`, in the worktree: `git fetch origin refs/heads/<b>` (with `applyAuth`), `git merge
--ff-only FETCH_HEAD`, then `git rev-parse HEAD` must equal `git rev-parse FETCH_HEAD`; otherwise an error naming
both short SHAs and saying the remote rewound or diverged. The merge succeeds when HEAD is ahead of the fetched tip,
so the equality check is what catches a rewind (#545 review round 1). No `--depth`: a plain fetch on a shallow
checkout brings only the commits past the boundary, and `--depth 1` would cut the ancestry `--ff-only` needs. No
refspec is added; no remote-tracking ref is written, so it never races the default branch's fetch (measured above).
No lock: the measurement found none needed; git's own ref and shallow locks are not contended by this form.

### D2. When it runs

- **A (recommended): at boot and on every poll.** Boot: `BranchWatcher` admission, for a remote, calls
  `RefreshRemoteBranch` on each admitted branch whose local branch existed before this boot (an existing worktree, or
  `EnsureRemoteBranch` found the branch), after `EnsureWorktree`. A branch fetched this boot is already the tip.
  Poll: the git handler follows its remote when the source has a URL and a path and its config has a branch slug
  (`followBranch`): each tick runs `RefreshRemoteBranch` on the path instead of `followRemote`, with the same error
  counting, `Warn`/`Info` transitions and `FetchedAt`. The seed and watch start do not fetch (boot already did;
  watch start must not contact the remote).
- **B: boot only.** Smaller (no handler change), but a watched feature branch stays at the last restart's commit
  while its default branch follows every poll.

### D3. Refresh failure

- **A (recommended): keep it admitted.** Boot logs `Warn`, keeps the branch in `Admitted` at its checked-out commit,
  and appends `could not be refreshed: <b>, ...` to the discovery `Error` (joined with `could not be checked out`
  when both apply). It is not in `Skipped`, so `planDiscovery` does not mark the parent failed and the runtime check
  does not report it pending. A poll failure is a failed poll (`WATCH_FAILED`, error count, no event).
- **B: skip it** (as a failed `EnsureRemoteBranch`). A force-pushed branch would then leave the graph at the next
  boot until the operator removes the stale local branch.

### D4. Status

`Freshness.FetchedAt` advances on each successful `followBranch` poll, so the source reports `last_fetch_at`; its seed
sets none. The `ingestion-readiness` Requirement's "URL-only" wording widens to "a git source that fetches".

## Risks / Trade-offs

- **Network.** One branch fetch per admitted existing branch per boot (bounded by the boot context, as the listing
  is) and one per poll per watched branch: with the default 60 s poll and the default cap of 10 branches, about
  14,400 fetches a day per source, the same rate as 10 single-branch sources. Operators raise `poll_interval`.
- **Dirty worktree.** A local edit that conflicts makes `--ff-only` fail: a failed refresh, reported (D3).
- **AST/doc/config children** see poll-time updates through fsnotify, as they do for a URL-only source.

## Tests

Listed per task in `tasks.md`; each cites the new `source-discovery` Requirement or one of the two it modifies.
