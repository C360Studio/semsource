# Remote multi-branch sources discover the remote's branches — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. workspace (tests first; each cites the new Requirement)

- [ ] 1.1 `ListRemoteBranches(ctx, url, Options)`: lists a bare remote's branches in order, refuses a URL starting
  with `-`, ignores stderr (D1).
- [ ] 1.2 `EnsureRemoteBranch(ctx, repoPath, branch, Options)` on a `--depth 1` clone: creates the branch with its
  upstream and no refspec; `pull` brings a new upstream commit; deleting another branch upstream leaves the parent's
  `pull` working; an existing local branch is left alone (D2).
- [ ] 1.3 `BranchWatcher` admits from a caller-supplied listing (one listing per boot) and runs `EnsureRemoteBranch`
  before `EnsureWorktree` for a remote; a failed fetch skips the branch (D1, D2, D4).
- [ ] 1.4 Export `ReconcileOrigin` (no logic change) (D5).

## 2. Boot and runtime

- [ ] 2.1 `config.expandMultiBranch`: remote source with an existing checkout runs `RequireRepoRoot` (nested plain
  directory -> `refused`, enclosing origin unchanged; inconclusive -> `listing_failed`), then reconciles origin (http->https
  rewritten; `widgets_core`/`widgets-core` mismatch is `listing_failed`, prior record kept, no fetch or worktree),
  then lists the remote once; a local branch the
  remote lacks is not admitted; a failed fetch is in `Skipped` and `Error`; `Error` wording "could not be checked
  out" (D1, D4). Remove the "shallow clone lists no other branch" comment in `cmd/semsource/discovery.go`.
- [ ] 2.2 `DiscoveryWatch.URL` set in `planDiscovery`; `restartBranches` lists the remote for it; tests: remote
  add and delete reported pending, nothing fetched; unreachable remote is `listing_failed` (D3).
- [ ] 2.3 Remote timing: one loop; local group at its existing `discoveryInterval` over local watches; each remote
  at its own deadline (`branch_poll_interval` or 5 min); timer to the earliest deadline; check only what is due,
  keep the rest. Fake-clock tests: 2 min and 5 min remotes through minute 10; local-only unset + 1 min stays 1 min;
  runtime `RequireRepoRoot` refusal for a remote (D3, D5).
- [ ] 2.4 e2e restart test with a `file://` remote: `feature/b` created on the remote is ingested after a restart.

## 3. Docs and verify

- [ ] 3.1 Docs that describe multi-branch remote sources (README / docs) drop the "declare each branch as a `git`
  source" workaround if present and say the remote is listed at boot and on each check.
- [ ] 3.2 `task lint`, `go test ./...`, `go test -tags=integration ./config/... ./workspace/... ./cmd/...`,
  e2e discovery test, `ateam test-spec`, `task spec:check`; mutation check on `ListRemoteBranches` parsing and
  `EnsureRemoteBranch`.

## 4. Archive

- [ ] 4.1 Archive the change after the approving review record.
