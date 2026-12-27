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
  check loop runs every watch on one ticker at the shortest interval any watch sets, default 15 s
  (`discoveryInterval`, `processor/source-manifest/discovery.go:37-49`).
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
admission read the same list.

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
  `DiscoveryWatch.URL`). A failure is `listing_failed`. Read-only on disk; it never touches origin. Timing: a remote
  watch's interval is its `branch_poll_interval`, five minutes when unset (`DefaultRemoteDiscoveryInterval`). The
  existing loop keeps one ticker, at the shortest effective interval of all watches (local watches still default to
  15 s, so local timing is unchanged); each remote watch keeps its next-due time and is skipped, carrying its last
  result, until due. Another watch's shorter interval never makes a remote run early. No new setting. Load: 288
  listings a day per remote source at the default, against 5,760 at 15 s.
- **B:** keep reading local refs. Then the check never sees a remote branch change, so `restart_required` is false
  when a restart would change the set, which the Requirement forbids.

### D5. Origin reconciled once at boot before the checkout is used

`workspace.ReconcileOrigin` (exported wrapper of `reconcileOrigin`, unchanged logic) runs once per remote
multi-branch source at boot, after the checkout is found and before listing, fetching or creating worktrees. Same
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

- `config`: a remote checkout whose origin is the configured URL over `http://` is rewritten to `https://` before
  any fetch; a checkout cloned from `widgets_core` under `widgets-core`'s slug is `listing_failed`, keeps the prior
  record, and no fetch or worktree happens (D5).
- `processor/source-manifest`: with a local watch at 15 s and a remote watch unset (5 min) and another at an
  explicit 1 min, a fake clock shows the local listed every tick and each remote only when due (D3).
- `workspace`: `ListRemoteBranches` and `EnsureRemoteBranch` against a local bare remote and a `--depth 1` clone:
  lists non-default branches; the created branch pulls a new upstream commit with `pull`; deleting another branch
  upstream leaves the parent's `pull` working.
- `config`: `expandMultiBranch` on a remote source whose shallow checkout exists admits `feature/*` from the remote,
  not a local branch deleted upstream; a branch whose fetch fails is skipped and named in `Error`.
- `processor/source-manifest`: the runtime check reports a branch created and one deleted on the remote as pending.
- `test/e2e`: extend `TestE2E_DiscoveryAcrossRestarts`-style restart with a remote `file://` source: a remote
  `feature/b` is ingested after a restart.
