# A remote multi-branch source's branches follow their remote

Approved-by:

Track: design (adds a `source-discovery` Requirement, modifies one each in `typed-source-change-events` and
`ingestion-readiness`, and changes the boot path: boot now fetches every admitted remote branch, not only new ones).

## Why

#909: a remote multi-branch source (`url` + `branches`) fetches a feature branch once, when boot first admits it
(#303, `workspace.EnsureRemoteBranch`), and never again. Design D2 of `remote-branch-discovery` assumed each branch's
`git` source pulls it afterwards. It does not: the branch's `git` child is given its worktree as `Path`
(`config/expand.go` `expandBranchSources`), and a git source with a path never fetches (`handler/git/handler.go`
`resolveRepoPath`, `pollLoop` `remote := cfg.GetPath() == ""`), as the `typed-source-change-events` Requirement says.
The review of PR #908 reproduced it: on a third boot, ready with nothing pending, the feature worktree was still at
`bcbccb7` while the remote branch was at `3670e9a`. A restart does not help, and status reports nothing wrong.

## What Changes

- **Boot refreshes each admitted remote branch that already has a local branch.** In its worktree:
  `git fetch origin refs/heads/<b>`, `git merge --ff-only FETCH_HEAD`, then HEAD must equal `FETCH_HEAD`. It runs
  before the branch's components start, so the git, AST, doc and config sources all build from the remote tip.
- **A watched remote branch's `git` source follows its remote on every poll** with the same three steps, and its
  status reports `last_fetch_at` and `WATCH_FAILED` as a URL-only source's does. The worktree is SemSource's own
  checkout, so the rule that a source with a configured local path never fetches stays as it is.
- **A refresh failure keeps the branch admitted at its checked-out commit.** Boot names it in the discovery `error`
  (`could not be refreshed: <b>`); polls count it as a failed poll, as for a URL-only source that rewinds or diverges.
- No new setting, no change to the generated component configuration, no composition generation change.

## Non-goals

- Local multi-branch sources and local `git` sources: they never fetch, as now.
- A single-branch `git` source whose URL is also a multi-branch source's (#909's open question): both use the one
  checkout `<workspace>/<URLToSlug(url)>`, and its `git checkout <b>` fails while a worktree holds `<b>`. Two
  single-branch sources of one URL already share a checkout the same way. Out of scope here; the coordinator may file it.
- Branches deleted on the remote, runtime admission, the default branch's clone: unchanged.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Feature branches follow the remote while running, not only at boot (D2 A).** A watched remote branch costs one
  `git fetch` of that branch per `poll_interval`, like the default branch. With B (boot only), feature branches would
  stay at the last restart's commit while the default branch moves.
- **Fetch only the branch's own ref, never `git pull` (D1).** Measured: a plain pull in a feature worktree also
  updates `origin/<default>` and failed 15 of 15 times when run alongside the default branch's poll; the explicit
  fetch failed 0 of 30 times with three concurrent fetchers. No lock is added.
- **A branch that cannot be refreshed stays admitted (D3 A).** Its graph stays at the last good commit, and the
  operator sees the branch named in the discovery `error` and, when watched, `WATCH_FAILED` on its git source.
  With B (skip it), a force-pushed branch would leave the graph at the next boot until fixed.
- **A remote branch's git source reports `last_fetch_at` (D4).** It is absent until its first successful poll, since
  its seed reads the checkout boot refreshed and fetches nothing itself.
