# Design: a remote multi-branch source's branches follow their remote

## Context

- Boot admission (`workspace.BranchWatcher`, `workspace/branchwatcher.go:138-152`): for each listed match within the
  cap, an existing worktree (from `ListWorktrees`, which includes the primary checkout) supplies the path; otherwise
  `EnsureRemoteBranch` (does nothing when `refs/heads/<b>` exists, else a depth-1 fetch, `git branch <b> FETCH_HEAD`,
  upstream config) and `EnsureWorktree`. Nothing moves an existing local branch.
- The branch's `git` child is `{type: git, url, path, branch, branch_slug}` (`config/expand.go:342-350`;
  `internal/sourcespawn/components.go` maps all four). Its handler treats any path as local: `resolveRepoPath`
  returns it, and `pollLoop` fetches only when `cfg.GetPath() == ""`.
- For a remote source, `planDiscovery` also keeps the parent clone (`cmd/semsource/discovery.go:122-126`), a URL-only
  git source on the primary checkout `<workspace>/<URLToSlug(url)>` that fetches and pulls it each poll
  (`workspace/workspace.go:273-301`). With `branches: ["main", "scenario/*"]` (`config/source.go:147-151`) the
  default branch `main` is admitted on that same primary checkout, so two git sources read one directory, and share
  its HEAD, index and `FETCH_HEAD` (judge ruling on PR #910, round 1).
- A source with both `path` and `url` (accepted, `config/source.go:307-320`) lists and admits from `path`
  (`config/expand.go:204-211,235-239`), so `main` gets `/projects/widgets`, while its parent clone drops the path
  (`config/expand.go:326-328`) and pulls `<workspace_dir>/<URLToSlug(url)>` (`handler/git/handler.go:585-605`,
  `workspace/workspace.go:41-69`). Both are primary checkouts of different clones (round 2 ruling). Every branch git
  child already carries `repo_url` and `workspace_dir` (`internal/sourcespawn/components.go:190-196`).
- Measured on git 2.50.1 against a `file://` remote, with a `--depth 1` checkout and linked worktrees made as
  `EnsureRemoteBranch` and `EnsureWorktree` make them (scratch fixture, 2026-12-27):
  - `git rev-parse @{upstream}` in a feature worktree fails (`not stored as a remote-tracking branch`).
  - `FETCH_HEAD` is per worktree (`.git/worktrees/<id>/FETCH_HEAD`); the primary checkout has its own.
  - `git pull --ff-only` in a feature worktree also updates `refs/remotes/origin/main`; run alongside the primary
    checkout's pull it failed 15 of 15 rounds (`cannot lock ref 'refs/remotes/origin/main'`).
  - `git fetch origin refs/heads/main` in the primary checkout moves `origin/main` (git's opportunistic update through
    the clone's configured mapping). With `--refmap=` it does not, and `FETCH_HEAD` is the remote tip.
  - `git fetch --refmap= origin refs/heads/feature/b` then `git merge --ff-only FETCH_HEAD` in a feature worktree
    reaches the tip and leaves every remote-tracking ref alone. Two feature worktrees and the primary checkout's
    pull run concurrently: 0 of 30 rounds failed; the checkout stayed shallow.

## Goals / Non-Goals

Goals: every admitted remote branch is at its remote tip when its components seed; while watched, each checkout has
one writer, and a feature branch reaches the graph within one poll of a push; failures are visible in status.
Non-goals: as in the proposal.

## Decisions

### D1. One refresh operation: `workspace.RefreshBranch(ctx, checkoutPath, branch, Options)`

After `validateBranchName`, in the checkout: `git fetch --refmap= origin refs/heads/<b>` (with `applyAuth`), `git
merge --ff-only FETCH_HEAD`, then `git rev-parse HEAD` must equal `git rev-parse FETCH_HEAD`; otherwise an error
naming both short SHAs and saying the remote rewound or diverged. The merge succeeds when HEAD is ahead of the tip,
so the equality check is what catches a rewind (#545 review round 1). `--refmap=` keeps git from updating
`origin/<b>` through a configured mapping, so the operation writes no remote-tracking ref in either kind of checkout.
No `--depth`: a plain fetch on a shallow checkout brings only commits past the boundary, and `--depth 1` would cut
the ancestry `--ff-only` needs. No refspec is added, and no lock: measured above, none is needed.

### D2. Who writes which checkout, and when

- **Boot, before any component seeds:** `BranchWatcher` admission, for a remote, calls `RefreshBranch` on each
  admitted branch whose local branch existed before this boot (an existing worktree, the primary checkout's branch
  included, or one `EnsureRemoteBranch` found), in that branch's checkout path, after `EnsureWorktree`. A branch
  fetched this boot is already the tip. Boot runs before the parent clone starts, so nothing else writes then.
- **Watch, the clone's checkout:** the parent clone stays its only writer. A branch child whose path is the
  directory the parent clone updates (see "The test") keeps today's path poll: it reads HEAD, fetches nothing, and
  publishes a change once the parent's pull moves HEAD. No second default-branch fetch loop.
- **Watch, every other checkout** (a linked worktree, or an operator's own clone given as `path`): the branch child
  is its only writer: each tick runs `RefreshBranch` in place of `followRemote`, with the same error counting,
  `Warn`/`Info` transitions and `FetchedAt`. Seed and watch start do not fetch (boot already did; watch start must
  not contact the remote).
- **The test, on each tick.** Only a source with a URL, a path and a branch slug is a candidate. Its parent clone's
  directory is `filepath.Join(workspace_dir, URLToSlug(url))`, as `EnsureRepo` derives it. The child shares it when
  `os.Stat` of both succeeds and `os.SameFile` holds, so a relative `workspace_dir`, a symlink, a trailing slash or a
  differently spelled path to the same directory compares equal. A parent directory that does not exist (not yet
  cloned) is not shared. Any other `Stat` error is a failed poll (counted, `WATCH_FAILED`), so no tick writes on a
  guess. Round 1 used `--git-dir` against `--git-common-dir`; round 2 showed it calls an operator's own clone shared.
- An operator's own `git` source with `url` and `path` has no branch slug and never fetches.

### D3. Refresh failure at boot

The branch stays in `Admitted` at its checked-out commit; boot logs `Warn` and appends `could not be refreshed: <b>,
...` to the discovery `Error` (joined with `could not be checked out` when both apply). It is not in `Skipped`, so
`planDiscovery` does not mark the parent failed and the runtime check does not report it pending. On a following
branch, each later failing poll is a failed poll (`WATCH_FAILED`, error count, no event); on the clone's checkout,
the parent clone's polls report it, as today.

### D4. Status

A branch source that follows (D2) advances `Freshness.FetchedAt` on each successful poll, so it reports
`last_fetch_at`; its seed sets none. A branch source on the clone's checkout fetches nothing and omits it; the
parent clone's `last_fetch_at` is that checkout's. The `ingestion-readiness` Requirement's "URL-only" wording widens
to "a git source that fetches".

## Risks / Trade-offs

- **Network.** One branch fetch per pre-existing admitted branch per boot (bounded by the boot context, as the listing
  is) and one per poll per watched linked-worktree branch: at the default 60 s poll and cap of 10, about 13,000
  fetches a day per source, the rate of that many single-branch sources. Operators raise `poll_interval`.
- **An operator's own clone given as `path`** is fetched and fast-forwarded on its admitted branch, as boot already
  fetches new branches into it (#303); a local edit that conflicts fails the refresh, reported (D3).
- **Main's child lags the parent by up to one poll** of its own, as any path source observing a checkout does.
- **Dirty worktree.** A conflicting local edit makes `--ff-only` fail: a failed refresh, reported (D3).
- AST/doc/config children see poll-time updates through fsnotify, as they do for a URL-only source.

## Tests

Listed per task in `tasks.md`; each cites the new `source-discovery` Requirement or one of the two it modifies.
