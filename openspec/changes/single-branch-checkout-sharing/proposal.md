# Two git sources of one remote repository on different branches are refused

Approved-by:

Track: design (adds an `entity-identity-safety` Requirement and changes the boot path: boot refuses a source set it
starts today).

## Why

#911: a single-branch `git`/`repo` source with `branch: feature/b` and another source of the same URL share the
checkout `<workspace_dir>/<URLToSlug(url)>`, and each pull runs `git checkout <its branch>` there. Measured on git
2.50.1: once a multi-branch source holds `feature/b` in a worktree, the checkout is refused, so seed and every poll fail.

Reading the build (verified with a scratch test at 5783621) shows the sharing goes further than the checkout. Both
sources build the **same component instances**: `git-source-<slug>`, `ast-source-<slug>`, `doc-source-<slug>`,
`cfgfile-source-<slug>`, and a remote multi-branch source's clone is also `git-source-<slug>`. The collision checks
treat the pair as one source listed twice (same instance, same root), so one silently replaces the other: only one
branch is ingested, and which one is not chosen by anyone. Both also mint the **same entity IDs**: the system is the
URL slug, with no branch in it. A per-branch checkout (the issue's suggestion) would re-clone every explicit-branch
source, still leave one instance replacing the other, and, if both ran, two branches writing one ID space.

## What Changes

- **A source set with two git sources of one remote repository on different branches is refused**, with an error
  naming both sources and their branches, and the remedy: list the branches in one multi-branch source's `branches`.
  The check runs where #349's checks run: `semsource validate`, `semsource run` before NATS, boot over retained and
  discovered components, and a runtime `add_source` over a name boot discovery owns.
- "Different branches" compares the configured `branch` of the two git components; an unset branch differs from a
  set one, since the check does not contact the remote.
- A remote multi-branch source's clone counts as a git source of its URL on the multi-branch source's `branch`.
- No checkout path, instance name or entity ID changes; nothing is re-cloned.

## Non-goals

- Ingesting two refs of one remote repository side by side (#625: own checkout per ref, distinct names, tags as
  versions, and the ID-scope question). This change delivers the "refused at validation with a message naming the
  conflict" outcome #625 names for a second source of one URL, for the git component; the rest of #625 stays open.
- #503 (a same-name tag renames a listed branch): branch listing is untouched.
- Sources with a local `path` (their own checkout), local multi-branch sources, a re-add over a source that is not
  discovery-owned (an update of that one source, as today).

Consumers: operators of SemSource; no sem* product contract changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Refuse, not re-home (design D1, option A).** A deployment configured this way fails `semsource validate` and
  boot until one source is removed or the branches move into one multi-branch source. Today it boots and silently
  ingests one of the branches. Re-homing each branch to its own checkout (B) re-clones every explicit-branch source
  and still collides on names and IDs.
- **Unset versus set branch differs (D2).** `repo url` beside `repo url branch: main` is refused even when `main` is
  the default; the remedy is to drop one. The check stays offline, as #349's does.
- **A runtime add only refuses over a discovery-owned clone (D3).** Re-adding a plain source with another branch
  still updates that source, as today.
- **The refusal fails boot (design Open Questions).** As #349's collisions do; the alternative, booting and skipping
  the second source with a status error, keeps the choice of branch implicit.
