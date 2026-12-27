# Two git sources of one remote repository on different branches are refused — tasks

## 0. Approval

- [ ] 0.1 Owner approves `proposal.md`, `design.md` and the spec delta.
  Hold: OPEN-Q proposal awaits owner approval

## 1. sourcespawn (tests first; each cites the new Requirement)

- [x] 1.1 `CheckDeclaredBranches` (D2), unit tests: `repo` main + `repo` feature/b refused naming both; two `git`
  likewise; multi-branch clone (unset) + `git` feature/b refused; multi-branch clone + `repo` `branch: main` refused;
  same branch twice passes; clone + `repo` unset passes; entries with `path` and local multi-branch sources ignored;
  no remote is contacted (an unreachable URL still yields the verdict); SSH and HTTPS or host-case spellings of one
  URL on different branches refused naming the shared checkout, on one branch admitted.
- [x] 1.2 `discoveredTakeover` clone exception (D3): add `git` `branch: main` and `branch: feature/b` under a
  discovery-owned clone stored with resolved `main` refused, `validation_failed`, nothing written; the same add with
  no branch admitted; a re-add with another branch over an ordinary (not discovery-owned) git source replaces it.

## 2. Entry points

- [x] 2.1 `loadAndExpandConfig` calls it before `ExpandRepoSources`; test: second boot with an existing checkout and
  a counting TLS git server (`internal/testutil` `TLSGitServer` over `GitHTTPBackend`) refuses the multi-branch +
  `git` feature/b set with zero requests and the checkout's refs and worktree list unchanged (D3).
- [x] 2.2 `semsource validate` refuses both #911 shapes (cli test).
- [x] 2.3 `semsource add` checks the prospective file set before `config.WriteSources`; test: refused add leaves the
  file bytes and `config_revision` unchanged.
- [x] 2.4 A lone explicit-branch `repo` source plans the same checkout path, instance names and git/ast system slugs
  as before (regression test over `ExpandRepoSources` + `Build`).

- [x] 2.5 D4 in `expandMultiBranch`: tests over a real checkout and a TLS git server: a checkout on `feature/b`
  returns to `main` before admission, `feature/b` gets its own worktree, the clone's pull succeeds; a checkout on
  `main` is not switched; a linked worktree holding `main` gives `listing_failed`, no worktree, prior kept.
- [x] 2.6 Upgrade-path boot test: a checkout seeded on `feature/b`, config changed as the note says (unbranched `repo`
  + `repo` `branches: ["feature/b"]`), boot passes every check through expansion and the clone's pull.

- [ ] 2.7 Review round 2: the switch only for the managed checkout (an operator's `path` clone on `feature/b` keeps
  it, also with `main` in a linked worktree); the clone-time fetch mapping follows the default on every boot (a
  lone generated mapping only; custom mappings kept); the expansion and upgrade-path tests continue through deleting
  `feature/b` on the remote, a restart and a new `main` commit that the clone's pull reaches.
## 3. Docs and verify

- [x] 3.1 Upgrade note, before rollout: docs describing several branches of one remote repository, the release
  note in `ROADMAP.md` and the refusal text name the refusal and the remedies (drop a redundant entry; keep the
  default branch's entry with no `branch` and list only the non-default branches in one `repo`'s `branches`), say
  boot returns the checkout to the default branch, and say moving to branch-scoped children can change IDs.
- [ ] 3.2 `task lint`, `go test ./...`, `go test -tags=integration ./internal/sourcespawn/ ./cmd/semsource/ ./cli/ ./config/ ./workspace/`,
  `scripts/ateam test-spec`, `task spec:check`; `ateam mutate` on the branch comparison and the clone exception.

## 4. Archive

- [ ] 4.1 Archive the change after the approving review record.
