# Design: two git sources of one remote repository on different branches are refused

## Context

- A path-less single-branch source's checkout is `filepath.Join(workspace_dir, URLToSlug(url))`: the git leaf clones
  or pulls there (`workspace/workspace.go:57`, `handler/git/handler.go:652`) and `expandSingleBranch` points its ast,
  docs and config children at it (`config/expand.go:136-141`). Each pull runs `git checkout <branch>` in it
  (`workspace/workspace.go:286`). A remote multi-branch source's clone (`config.ParentCloneEntry`,
  `config/expand.go:334-336`) is a URL-only git source on the same directory, kept at boot by `planDiscovery`
  (`cmd/semsource/discovery.go:126`); #910 makes it that directory's only writer while watched. A `repo` with
  `branches` cannot set `branch` (`config/source.go:314-315`), so the clone always declares no branch.
- Names: git `git-source-<SystemSlug(url)>` scoped by branch slug only (`internal/sourcespawn/components.go:148-158`);
  ast, doc and config take the checkout's base name, the URL slug (`entityid/entityid.go:151-153`). Single-branch
  entries have no branch slug (`config/source.go:164-166`). Measured at 5783621 (scratch test over
  `ExpandRepoSources` and `instanceNames`): `repo url branch: main` and `repo url branch: feature/b` build the same
  four instances, two `git` entries the same git instance, `ParentCloneEntry` the same git instance;
  `CheckSourceCollisions` returned nil for both pairs.
- Why nil: `distinctSources`/`sameSource` and `instanceTakeovers` treat a repeat of one instance over the same roots
  as one source (`internal/sourcespawn/collisions.go:546-552, 587-620, 816-850`); a git root is its `repo_url`, and
  `branch` is not compared. The later write wins.
- Entity IDs: git `SystemSlug(url, path, branchSlug)` (`handler/git/handler.go:700-707`); ast/doc/config systems are
  the URL slug. Two branches of one URL mint into the same entity ID space: shared commits get identical IDs, while
  different SHAs and branch names get different ones.
- Order at `semsource run`: `loadAndExpandConfig` runs `ExpandRepoSources` (`cmd/semsource/run.go:313`) before
  `CheckSourceCollisions` (`:322`). With an existing checkout, multi-branch expansion lists the remote, fetches new
  branches and refreshes admitted ones (`config/expand.go:239-256`). A refusal at `:322` comes after expansion has touched the
  network and the worktrees.
- Adds: `semsource add` validates only the entry, then appends it and writes the file (`cli/add.go:70-82`), so two
  file entries coexist. Runtime `AddWithChecker` resolves an unset branch in `buildSpecs` (`sourcespawn.go:172`)
  before `checkAddCollisions` (`:181`), and an add of an existing instance replaces it.

- Existing checkout at boot: branch discovery maps each branch to the worktree `git worktree list` shows holding it,
  the main checkout included (`workspace/branchwatcher.go:93-102, 176-198`), before the clone's pull checks out the
  default (`workspace/workspace.go:286`). A checkout left on `feature/b` by the refused layout is reused for
  `feature/b`: its children share the unbranched entry's roots (#349 refuses), or `main` lands in a linked worktree
  and the clone's `git checkout main` fails (review round 1, reproduced over a TLS `GitHTTPBackend`).

## Goals / Non-Goals

Goals: a declared set in which two git sources of one instance declare different branches is refused before any
remote call, write or publication, naming both entries and branches. Non-goals: as in the proposal; the guard changes
no checkout, instance name or entity ID, and migrates or re-clones nothing.

## Decisions

### D1. Refuse (A), not re-home (B) or re-scope (C)

- **A (recommended):** refuse the pair, as #349 refuses ambiguous writers. Makes today's silent replacement visible.
  #303 (PR #908) gave remote multi-branch sources branch discovery, so one `repo` with `branches` is the route to
  several heads.
- **B:** a checkout per explicit branch. Re-clones every explicit-branch source (e.g. `branch: master`) and keeps the
  git instance collision; with distinct names both would write the same entity ID space, each one's complete-set
  reconcile removing the other's entities.
- **C:** B plus branch-scoped IDs: identity-breaking (clean storage break and reseed); #625's question.

### D2. The rule, over declarations

`sourcespawn.CheckDeclaredBranches(sources []config.SourceEntry, opts)` takes declared entries. For each `git` or
single-branch `repo` with a URL and no `path`, it takes the git leaf `{git, url, branch}`; for each `repo` with a URL
and `branches`, `ParentCloneEntry` (no branch). It names each by `InstanceNames` (offline: no default-branch
resolution) and by its checkout `URLToSlug(url)`, and refuses two of one git instance or one checkout whose declared
`branch` strings differ, unset differing from set. The checkout key catches spellings of one repository: SSH and HTTPS
(`git@host:o/r.git`, `https://host/o/r`) or host case give different `SystemSlug` instance names but one `URLToSlug`
directory, the #911 failure (graph-event-reviewer on PR #912; owner chose the fix, comment 8122591833).
Equal branches pass (one source listed twice, as now). Entries with a `path` have their own checkout; a same-instance
pair over different roots is already refused by the instance-takeover rule. The error names both entries (type, URL,
branch or "multi-branch clone, default branch") and the remedy.

### D3. Where it runs

- **`semsource run`:** `loadAndExpandConfig` calls it on `cfg.Sources` before `ExpandRepoSources`, on every boot.
  `CheckSourceCollisions` over expanded sources and `checkDiscoveryCollisions` over retained and discovered ones stay
  as they are.
- **`semsource validate`:** called on the declared sources beside `CheckSourceCollisions`.
- **`semsource add`:** called on `cfg.Sources` plus the new entry before `config.WriteSources`; a refusal leaves the
  file and `config_revision` unchanged.
- **Runtime `add_source`:** no blanket branch comparison. `discoveredTakeover` additionally refuses a pending git
  component under a discovery-owned name held by a clone (empty `repo_path`) when the request (`src.Branch`, before
  resolution) declares a branch, since the clone declares none. Over any other held entry an add with another branch
  replaces it, as today.

### D4. Boot returns an existing checkout to the default branch (owner, comment 8126840059)

In `expandMultiBranch`, for a remote source with no `path` (the managed `<workspace_dir>/<URLToSlug>` checkout;
an operator's clone given as `path` keeps its branch, review round 2) whose checkout exists, after `bootBranches` and
before `DiscoverFrom`: `workspace.ResolveDefaultBranch` (`git ls-remote --symref`); when `git symbolic-ref --short
HEAD` differs (or is detached), `EnsureRemoteBranch` for the default (depth 1) and `git checkout <default>`. Then, on
every boot, a lone `+refs/heads/X:refs/remotes/origin/X` mapping (what `clone --depth 1 --branch X` writes) for
another head is moved to the default, so deleting X on the remote cannot fail the clone's `git fetch origin`
(round 2); any other mapping is the operator's and kept. Any failure is `listing_failed` with the error, as an
unreachable remote is today: prior components kept, no worktree created, other sources boot. The equal-branch
scenario promises only that this guard passes; a multi-branch source listing the default beside an unbranched entry
still fails #349 (one root, two writers), so docs and the refusal text say to list only the non-default branches.

## Risks / Trade-offs

- **A deployment configured this way stops booting**, every source included, until the operator drops a redundant
  entry or moves the heads into one `repo` with `branches`. Docs and the release note say so before rollout, and that
  moving to branch-scoped children can change those entities' IDs. Today it ingests one branch by write order.
- **An explicit branch equal to the default** beside an unset one is refused (offline); drop one.
- D4 adds one `ls-remote --symref` per boot per remote multi-branch source with a checkout; a server that hides
  HEAD's symref makes that source `listing_failed` until fixed.
- A runtime-added entry and a file entry of one instance on different branches are not compared at boot (the add
  already replaced the component); unchanged from today.

## Open Questions

- **Refuse at boot, or skip the later source and report it?** Recommended: refuse, as #349 does. Skipping can reverse
  which branch survives and needs a new priority rule between a discovery clone and a file entry.

## Tests

Listed per task in `tasks.md`; each cites the new `entity-identity-safety` Requirement.
