# Design: remote multi-branch sources discover the remote's branches

## Context

- A remote multi-branch source's checkout is `<workspace>/<URLToSlug(url)>`, made by its parent clone component
  (`config.ParentCloneEntry`) with `git clone --depth 1 [--branch b]` (`workspace/workspace.go` `clone`). Its origin
  fetch refspec maps only the cloned branch.
- Boot: `config.expandMultiBranch` lists `workspace.ListBranches` (local `refs/heads`), matches patterns, and
  `workspace.BranchWatcher.Discover` runs `EnsureWorktree` (`git worktree add <dest> <branch>`) per match up to the
  cap. A failed worktree becomes `DiscoveryState.Skipped` and is named in `Error`.
- Runtime: `processor/source-manifest` `restartBranches` lists the same local refs and diffs against `Admitted`.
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
  `DiscoveryWatch.URL`), on the existing interval (15 s default, or the shortest `branch_poll_interval`). A failure is
  `listing_failed`. Read-only on disk.
- **B:** keep reading local refs. Then the check never sees a remote branch change, so `restart_required` is false
  when a restart would change the set, which the Requirement forbids.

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

- `workspace`: `ListRemoteBranches` and `EnsureRemoteBranch` against a local bare remote and a `--depth 1` clone:
  lists non-default branches; the created branch pulls a new upstream commit with `pull`; deleting another branch
  upstream leaves the parent's `pull` working.
- `config`: `expandMultiBranch` on a remote source whose shallow checkout exists admits `feature/*` from the remote,
  not a local branch deleted upstream; a branch whose fetch fails is skipped and named in `Error`.
- `processor/source-manifest`: the runtime check reports a branch created and one deleted on the remote as pending.
- `test/e2e`: extend `TestE2E_DiscoveryAcrossRestarts`-style restart with a remote `file://` source: a remote
  `feature/b` is ingested after a restart.
