# Remote multi-branch sources discover the remote's branches

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:9bcb470e9ae8

Track: design (adds two `source-discovery` Requirements and changes the boot path: boot now reaches the network to list
and fetch branches).

## Why

#303: a remote multi-branch source (`url` + `branches`) is cloned with `git clone --depth 1`, which fetches one
branch. Boot discovery lists local `refs/heads` (`workspace.ListBranches`, `config/expand.go:234`), so it only ever
sees the default branch. Its `branches` patterns match nothing else, and status says `ok`. The runtime check
(`processor/source-manifest/discovery.go` `restartBranches`) reads the same local refs, so it never reports a new
remote branch either. Today's workaround is one `git` source per branch. #300 made "no remote fetch" a non-goal;
this change reverses it for remote multi-branch sources only.

## What Changes

- **Boot checks the checkout's root, then its origin.** An existing remote checkout path must be a repository's top
  level (`RequireRepoRoot`, as for local sources: a confirmed subdirectory is `refused`, an inconclusive check
  `listing_failed`, and origin is not touched). Then boot reconciles its origin
  with the configured URL once (`workspace.reconcileOrigin`, as the clone component does): a move from `http://` to
  `https://` rewrites it; a checkout cloned from another repository whose slug collides (`widgets_core` and
  `widgets-core`) is refused. On failure the source is `listing_failed`, keeps its prior components, and nothing is
  fetched and no worktree is created.
- **Boot lists the remote's branches.** For a remote multi-branch source whose checkout exists, boot lists branch
  names with `git ls-remote --heads` against the configured URL (token sent only to the configured token hosts, as
  the clone does). Patterns and `max_branches` apply to that one list, which drives matching, cap and admission.
- **Boot fetches only what it admits.** For each admitted branch with no local branch yet, boot fetches that one
  branch at depth 1, creates the local branch with its upstream set to the remote branch, and adds its worktree as
  today. No fetch refspec is added to the checkout. A branch whose fetch fails is handled like a branch whose worktree
  could not be created today: it is named in the source's discovery `error`, is not admitted, and the others start.
- **The runtime check lists the remote too, on its own interval.** For a remote multi-branch source it runs the same
  `ls-remote` every `branch_poll_interval`, five minutes when unset, so a branch created or deleted on the remote is
  reported as pending. One loop wakes at the earliest deadline and checks only what is due; local sources keep
  today's timing. It runs the root check, then writes nothing: no fetch, worktree, configuration or origin change.
- A listing that fails (network down, auth refused) is `listing_failed` and keeps the admitted branches, as now.

## Non-goals

- Removing the local branch or worktree of a branch deleted on the remote. It is no longer admitted; the files stay
  on disk, as a local source's worktrees do today.
- Runtime admission (a restart is still the only activation path, ADR-094).
- Changes to single-branch `git`/`repo` sources, submodules, or the clone itself.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Boot and the runtime check reach the remote (D1, D3 A).** A remote multi-branch source makes one `ls-remote` call
  per boot and one per `branch_poll_interval` (five minutes when unset, 288 a day). Its feature branches start
  ingesting at the next restart; status reports `restart_required` within one interval of a remote branch change.
- **Boot fixes or refuses the checkout's origin (D5).** A checkout whose origin is the configured URL over `http://`
  is moved to it; one cloned from a different repository makes the source `listing_failed` until the operator moves
  that checkout, and its previously admitted branches keep running.
- **Fetch one branch at a time, no refspec (D2 A).** Each admitted branch costs one shallow fetch at its first boot.
  A branch later deleted on the remote fails only its own `git` source until the next boot drops it; the default
  branch's polling keeps working.
- **A failed branch fetch is reported as skipped (D4).** The operator sees the branch named in the discovery `error`;
  the other branches start. An origin mismatch (D5) affects the whole checkout instead.
