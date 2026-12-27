# Design: remote multi-branch sources discover the remote's branches

## Context

- A remote multi-branch source's checkout is `<workspace>/<URLToSlug(url)>`, made by its parent clone component
  (`config.ParentCloneEntry`) with `git clone --depth 1 [--branch b]` (`workspace/workspace.go` `clone`). Its origin
  fetch refspec maps only the cloned branch.
- Boot: `config.expandMultiBranch` lists `workspace.ListBranches` (local `refs/heads`), matches patterns, and
  `workspace.BranchWatcher.Discover` runs `EnsureWorktree` (`git worktree add <dest> <branch>`) per match up to the
  cap. A failed worktree becomes `DiscoveryState.Skipped` and is named in `Error`.
- Boot lists twice: `expandMultiBranch` for matching and cap accounting, then `BranchWatcher.Discover` for admission.
- Boot expansion runs before the parent clone component's `EnsureRepo`, which is where `reconcileOrigin` runs today
  (`workspace/workspace.go:62`), so a checkout reused at boot has not had its origin checked yet.
- Runtime: `processor/source-manifest` `restartBranches` lists the same local refs and diffs against `Admitted`. The
  check loop runs every watch on one ticker at the shortest interval any watch sets, ignoring unset ones, and 15 s
  only when none sets one (`discoveryInterval`, `processor/source-manifest/discovery.go:37-49`).
- `ListBranches` calls `workspace.RequireRepoRoot` first (`workspace/workspace.go:435-438`): a path that is a
  confirmed subdirectory of another repository is `refused`; an inconclusive check is `listing_failed` (#507).
  `ls-remote` against the URL never reads the path, so the new remote path must make that check itself.
- Each branch's `git` source polls with `workspace` `pull`: `git fetch origin`, `git checkout <b>`,
  `git pull --ff-only`.
- Measured on git 2.x against a local `file://` remote (scratch fixture, 2026-12-27):
  - `git worktree add <dest> feature/a` after fetching `refs/remotes/origin/feature/a` fails (`invalid reference`)
    unless a fetch refspec maps that ref.
  - With `remote.origin.fetch` extended per branch, deleting the branch upstream makes every later `git fetch
    origin` in the checkout fail (`couldn't find remote ref refs/heads/feature/a`), which breaks the parent clone's
    polling.
  - A local branch created from the fetched commit with `branch.<b>.remote=origin` and
    `branch.<b>.merge=refs/heads/<b>`, and no refspec, pulls new commits with `git pull --ff-only` (it fetches the
    merge ref into `FETCH_HEAD`), and the checkout stays shallow.

## Goals / Non-Goals

Goals: boot admits remote branches matching the patterns; the runtime check reports remote additions and deletions;
the parent clone's polling never breaks because of a branch. Non-goals: as in the proposal.

## Decisions

### D1. Listing: `git ls-remote --heads -- <url>` for remote sources

`workspace.ListRemoteBranches(ctx, url, Options)` runs it with `applyAuth` (`config.GitToken`, `GitTokenHosts`), reads
standard output only, keeps names under `refs/heads/` in git's order (sorted, as `for-each-ref`), and refuses a URL
starting with `-` (`validateRepoURL`). Boot uses it for a source with `url` once the checkout exists
(`awaiting_checkout` is unchanged). A local branch in the checkout that the remote no longer has is not listed, so it
is not admitted. Local sources keep `ListBranches`.

The listing is taken once per source per boot. `BranchWatcher` gains an admission entry point that takes the listed
names (matching and the cap applied by the caller's list), so matching, `NotAdmitted`/`Skipped` accounting and
admission read the same list. For a remote, an existing worktree may supply the path of a listed match only; it does
not add a branch the remote list lacks (today `Discover` adds externally created worktrees that match).

### D2. Admission fetch: one branch, depth 1, no refspec

- **A (recommended):** `workspace.EnsureRemoteBranch(ctx, repoPath, branch, Options)`: if `refs/heads/<b>` exists, do
  nothing; otherwise (after `validateBranchName`, which refuses a leading `-`) `git fetch --depth 1 origin refs/heads/<b>`, `git branch <b> FETCH_HEAD`, then
  `git config branch.<b>.remote origin` and `branch.<b>.merge refs/heads/<b>`. `BranchWatcher` calls it before
  `EnsureWorktree` when configured with a remote. The `git` source's `pull` then works unchanged (measured above).
- **B:** set the wildcard refspec `+refs/heads/*:refs/remotes/origin/*`. Every poll of every branch then fetches all
  branches, and a branch with no history shared with the shallow tip arrives with its whole history.
- **C:** add one refspec per admitted branch. Rejected: a branch deleted upstream breaks the parent's fetch.

### D3. Runtime check

- **A (recommended):** `restartBranches` calls `ListRemoteBranches` for a watch carrying a URL (new
  `DiscoveryWatch.URL`), after `RequireRepoRoot` on the existing checkout path (D5's root check, without the
  reconcile). A failure is `listing_failed`, a confirmed subdirectory `refused`. Read-only on disk; it never touches
  origin. Timing: keep one loop. The local group (every watch without a URL) is scheduled at its existing
  `discoveryInterval` over the local watches alone, so local timing is unchanged (a local-only pair of unset and
  1 min stays 1 min). Each remote watch has its own deadline every `branch_poll_interval`, five minutes when unset
  (`DefaultRemoteDiscoveryInterval`). The loop sleeps on a timer to the earliest deadline, checks only the groups and
  remotes that are due, advances their deadlines, and keeps every other watch's last result in the served status. A
  remote is never checked before its deadline. No new setting. Load: 288 listings a day per remote source at the
  default, against 5,760 at 15 s.
- **B:** keep reading local refs. Then the check never sees a remote branch change, so `restart_required` is false
  when a restart would change the set, which the Requirement forbids.

### D5. Root check, then origin reconciled once at boot, before the checkout is used

For an existing checkout path, boot first calls `workspace.RequireRepoRoot`: a confirmed subdirectory of another
repository (a workspace directory whose own `.git` is gone, inside some enclosing checkout) is `refused`, as for a
local source, and an inconclusive check is `listing_failed`; in either case origin is not read or rewritten, so the
enclosing repository's origin is never touched. Only on a confirmed root does `workspace.ReconcileOrigin` (exported
wrapper of `reconcileOrigin`, unchanged logic) run, once per remote multi-branch source at boot and never at
runtime, before listing, fetching or creating worktrees. Same
URL: nothing. Configured `https://` with saved `http://` of the same path: origin is rewritten to the configured URL
(so a later fetch never goes over http). Anything else (e.g. `widgets_core` reusing the `widgets-core` checkout, same
slug): an error naming the checkout path, never the saved URL. On error the state is `listing_failed` with that error,
the parent keeps its prior record (`failed` in `planDiscovery`), and nothing is fetched or created. The listing uses
the configured URL; the fetch uses `origin`, which after this step is the configured URL.

### D4. Failed fetch

A failed `EnsureRemoteBranch` is treated like a failed `EnsureWorktree`: logged, skipped, recorded in `Skipped` (so
`restartBranches` does not report it pending), and the parent keeps its prior record (`failed` in `planDiscovery`).
The `Skipped`/`Error` text changes from "no worktree could be created" to "could not be checked out".

## Risks / Trade-offs

- **Network at boot.** One `ls-remote` per remote multi-branch source, plus one shallow fetch per newly admitted
  branch, bounded by the git command's context; a hang is bounded by the boot context as the default-branch lookup
  is today. Unreachable remote: `listing_failed`, prior components kept.
- **Runtime traffic.** One `ls-remote` per check per remote multi-branch source; operators can raise
  `branch_poll_interval`.
- **Stale local branches** of deleted remote branches stay on disk (non-goal).

## Tests

Listed per task in `tasks.md` (each cites one of the two new Requirements).
