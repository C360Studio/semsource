# Design: two git sources of one remote repository on different branches are refused

## Context

- A path-less single-branch source's checkout is `filepath.Join(workspace_dir, URLToSlug(url))`: the git leaf clones
  or pulls there (`workspace/workspace.go:57`, `handler/git/handler.go:652`) and `expandSingleBranch` points its ast,
  docs and config children at it (`config/expand.go:136-141`). Each pull runs `git checkout <branch>` in it
  (`workspace/workspace.go:286`). A remote multi-branch source's clone (`config.ParentCloneEntry`,
  `config/expand.go:334-336`) is a URL-only git source on the same directory, kept at boot by `planDiscovery`
  (`cmd/semsource/discovery.go:118-126`); #910 makes it the only writer of that directory while watched.
- Instance names: git `git-source-<SystemSlug(url)>` scoped by branch slug only (`internal/sourcespawn/components.go:148-158`);
  ast, doc and config take the checkout's base name, which is the URL slug (`entityid.SystemSlug` keeps only the
  base name of an absolute path, `entityid/entityid.go:151-153`). A single-branch source has no branch slug
  (`config/source.go:164-166` sets it only in multi-branch expansion). Measured at 5783621 with a scratch test over
  `ExpandRepoSources` and `instanceNames`: `repo url branch: main` and `repo url branch: feature/b` build the same four
  instances; two `git` sources likewise; `ParentCloneEntry` builds `git-source-github-com-acme-app`, the same name.
  `CheckSourceCollisions` returned nil for both pairs.
- Why nil: `distinctSources`/`sameSource` drop a repeat of one instance over the same roots, and `instanceTakeovers`
  calls an incoming component that rebuilds every held root the same source (`internal/sourcespawn/collisions.go:546-552,
  587-620, 816-850`). A git component's root is its `repo_url`; `branch` is not compared. The later write wins in KV.
- Entity IDs: git `SystemSlug(url, path, branchSlug)` (`handler/git/handler.go:700-707`); ast/doc/config systems are
  the URL slug base name. Two branches of one URL therefore mint into one ID space.
- At boot, `checkDiscoveryCollisions` leaves out of `retained` a name the previous discovery record owns
  (`cmd/semsource/shared_system.go:57-63`), so on the second boot a declared `git-source-<slug>` that a clone owns is
  not compared there. The check before NATS (`loadAndExpandConfig`, `cmd/semsource/run.go:316-324`) sees expanded
  sources, which hold a multi-branch source's branch children but not its clone.

## Goals / Non-Goals

Goals: a source set in which two git components of one instance would check out different branches in one directory
is refused before anything is written or published, with an error naming both and the remedy. Non-goals: as in the
proposal; no checkout path, instance name or entity ID changes.

## Decisions

### D1. Refuse (A), not re-home (B) or re-scope (C)

- **A (recommended):** refuse the pair. Smallest change; makes today's silent replacement visible; no identity or
  path change. #303 (PR #908) gave remote multi-branch sources real branch discovery, so the documented route to
  several branches is one source with `branches`, and the old one-`git`-source-per-branch workaround is the shape
  refused here.
- **B:** a per-branch checkout `<slug>@<branch>` for an explicit-branch source. Re-clones every explicit-branch
  source (common: `branch: master` on pre-rename repositories), needs the ast/doc/config project pinned to the URL
  slug to keep IDs, and still builds the same instance names, so one source still replaces the other; given distinct
  names, both would write one ID space and each one's complete-set reconcile would remove the other's entities.
- **C:** B plus a branch scope in the IDs of an explicit-branch source: identity-breaking for every such deployment
  (clean storage break and reseed). That is #625's design question.

### D2. The rule

Two enabled `git-source` components of one instance (so one URL slug and one branch slug) whose configured
`branch` values differ are refused, an unset branch differing from a set one. The comparison is offline: the git leaf
is planned without default-branch resolution, as `CheckSourceCollisions` already does (#354). Equal branches stay one
source listed twice, as now. Components with different roots are already refused by the instance-takeover rule;
this adds the branch to what makes two listings one source. The error names both instances' sources, both branches
and the remedy ("list both branches in one multi-branch source's `branches`, or remove one").

### D3. Where it runs

- `sameSource` / `distinctSources` and `instanceTakeovers` compare `branch` for git components, so
  `CheckSourceCollisions` (validate, run), `CheckDiscoveredCollisions` (boot) and `checkAddCollisions` share it.
- `CheckSourceCollisions` plans `ParentCloneEntry` for each declared remote multi-branch source (it skips them today),
  so `semsource validate` refuses the pair; `loadAndExpandConfig` passes the clones of `expand.Watchers` with a URL
  alongside the expanded sources, so `semsource run` refuses it before NATS on every boot, not only the first.
- At a runtime `add_source`, the branch rule applies only against a held name the discovery record owns (the clone);
  over any other held source a re-add with a new branch remains an update of that source (proposal decision 3).

## Risks / Trade-offs

- **A deployment configured this way stops booting** after upgrade, with the error naming the fix. It was ingesting
  one of its branches, chosen by write order. Release notes name the change.
- **An explicit branch equal to the default** beside an unset one is refused (offline); the remedy is to drop one.
- No new setting, no network call, no change to checkouts, names or IDs.

## Open Questions

- **Refuse at boot, or skip the later source and report it?** Recommended: refuse at boot, as #349's collisions do;
  skipping would keep the "which branch is ingested" choice implicit. Alternative: boot, skip the second source, name
  it in status.

## Tests

Listed per task in `tasks.md`; each cites the new `entity-identity-safety` Requirement.
