# Two git sources of one remote repository on different branches are refused — tasks

## 0. Approval

- [ ] 0.1 Owner approves `proposal.md`, `design.md` and the spec delta.
  Hold: OPEN-Q proposal awaits owner approval

## 1. sourcespawn (tests first; each cites the new Requirement)

- [ ] 1.1 Branch rule in `sameSource`/`distinctSources` and `instanceTakeovers` for git-source components (D2):
  `CheckSourceCollisions` refuses `repo` main + `repo` feature/b of one URL and two `git` sources likewise, naming both
  branches and the remedy; same branch listed twice passes; unset vs set refused.
- [ ] 1.2 `CheckSourceCollisions` plans `ParentCloneEntry` for a declared remote multi-branch source (D3): clone (no
  branch) + `git` feature/b refused; clone (no branch) + `repo` (no branch) passes; a local multi-branch source plans
  no clone.
- [ ] 1.3 `checkAddCollisions`: an add of `git` feature/b under a discovery-owned clone name is refused,
  `validation_failed`, nothing written; a re-add with a new branch over a source discovery does not own still
  replaces it (D3).

## 2. Boot

- [ ] 2.1 `loadAndExpandConfig` passes the clones of remote `expand.Watchers` to `CheckSourceCollisions`; test: the
  multi-branch + `git` feature/b config is refused on a first boot and on a boot whose discovery record already owns
  the clone's name (D3).
- [ ] 2.2 `semsource validate` refuses both #911 shapes (cli test).
- [ ] 2.3 A lone explicit-branch `repo` source boots with the same checkout path, instance names and git/ast system
  slugs as before (regression test over `ExpandRepoSources` + `Build`).

## 3. Docs and verify

- [ ] 3.1 Docs describing several branches of one remote repository point to `branches` and name the refusal;
  release note in `ROADMAP.md`'s unreleased section if it has one.
- [ ] 3.2 `task lint`, `go test ./...`, `go test -tags=integration ./internal/sourcespawn/ ./cmd/semsource/ ./cli/`,
  `scripts/ateam test-spec`, `task spec:check`; `ateam mutate` on the branch comparison.

## 4. Archive

- [ ] 4.1 Archive the change after the approving review record.
