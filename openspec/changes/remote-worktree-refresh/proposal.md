# A remote multi-branch source's branches follow their remote

Approved-by:

Track: design (adds a `source-discovery` Requirement, modifies one each in `typed-source-change-events` and
`ingestion-readiness`, and changes the boot path: boot now fetches every admitted remote branch, not only new ones).

## Why

#909: a remote multi-branch source (`url` + `branches`) fetches a feature branch once, when boot first admits it
(#303, `workspace.EnsureRemoteBranch`), and never again. Design D2 of `remote-branch-discovery` assumed each branch's
`git` source pulls it afterwards. It does not: the branch's `git` child is given its checkout as `Path`
(`config/expand.go` `expandBranchSources`), and a git source with a path never fetches (`handler/git/handler.go`
`resolveRepoPath`, `pollLoop` `remote := cfg.GetPath() == ""`). The review of PR #908 reproduced it: on a third boot,
ready with nothing pending, the feature worktree was at `bcbccb7` while the remote branch was at `3670e9a`.

## What Changes

- **Boot brings each admitted remote branch that already existed to its remote tip before any component seeds**,
  in that branch's checkout: `git fetch --refmap= origin refs/heads/<b>`, `git merge --ff-only FETCH_HEAD`, then HEAD
  must equal `FETCH_HEAD`. This covers the default branch on the primary checkout and feature branches in linked
  worktrees, and writes no remote-tracking ref (`--refmap=`).
- **While watched, each checkout has one writer.** The primary checkout keeps the parent clone as its only writer; a
  branch admitted there (e.g. `main` with `branches: ["main", "scenario/*"]`) reads HEAD as today and fetches nothing.
  A branch in its own linked worktree fetches, fast-forwards and checks its tip every poll, and reports
  `last_fetch_at` and `WATCH_FAILED` as a URL-only source does.
- **A refresh failure keeps the branch admitted at its checked-out commit**, named in the discovery `error`
  (`could not be refreshed: <b>`); later polls of a linked worktree count it as a failed poll.
- No new setting, no lock, no change to the generated component configuration or the composition generation.

## Non-goals

- Local multi-branch sources and local `git` sources: they never fetch, as now.
- #911: a single-branch `git` source sharing a checkout with other sources of the same URL.
- Branches deleted on the remote, runtime admission, the parent clone's own polling: unchanged.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Feature branches follow the remote while running, not only at boot (D2).** Each watched feature branch costs one
  `git fetch` of that branch per `poll_interval`, like the default branch. The default branch's child adds no fetch.
- **Which checkout a branch is in is asked of git, not worked out from paths (D2).** The judge asked for a path
  comparison; `--git-dir` against `--git-common-dir` gives the same answer without being misled by a relative
  workspace, a symlink or a trailing slash (measured, design Context).
- **A branch that cannot be refreshed stays admitted (D3).** Its graph stays at the last good commit, and the
  operator sees it named in the discovery `error` and, for a watched feature branch, `WATCH_FAILED`.
- **Fetch status follows the writer (D4).** A feature branch's git source reports `last_fetch_at` from its first
  successful poll; a branch on the primary checkout omits it, and the parent clone's is that checkout's.
