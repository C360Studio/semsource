# Two git sources of one remote repository on different branches are refused

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:d23aaf6712c4

Track: design (adds `entity-identity-safety` and `source-discovery` Requirements and changes the boot path: boot refuses a source set it
starts today, before expansion contacts any remote).

## Why

#911: a single-branch `git`/`repo` source with `branch: feature/b` and another source of the same URL share the
checkout `<workspace_dir>/<URLToSlug(url)>`, and each pull runs `git checkout <its branch>` there. Measured on git
2.50.1: once a multi-branch source holds `feature/b` in a worktree, the checkout is refused, so seed and every poll fail.

The sharing goes further (scratch test at 5783621): with no branch slug both build the **same component instances**
(`git-source-<slug>`, the multi-branch clone's too; two `repo` entries share ast, doc and config names) and mint into the
**same entity ID space**. The collision checks compare roots, not branches, so one declaration silently replaces the
other. A directory per branch would re-clone every explicit-branch source and keep the instance collision.

## What Changes

- **A declared source set with two git sources of one remote repository on different declared branches is refused**,
  naming both entries and branches. One repository means one checkout or one git instance, so SSH/HTTPS or host-case
  spellings count (owner, comment 8122591833). A multi-branch source's clone declares no branch (it cannot set
  `branch`). The check is offline over declarations, before default-branch resolution.
- It runs on the declared entries **before `ExpandRepoSources`** at `semsource run` (so no listing, fetch or worktree
  update happens for a refused set), at `semsource validate`, and at `semsource add` over the prospective file before
  it is written. The existing checks over expanded and retained components stay.
- Runtime `add_source` keeps replacing an ordinary entry of the same instance (an update); it is refused only when it
  would replace a discovery-owned clone with an explicit branch.
- The guard changes no checkout, instance name or entity ID; nothing is migrated or re-cloned.
- **Boot returns a remote multi-branch source's existing checkout to the remote default branch** before discovery
  (one `git ls-remote --symref`), so a checkout left on `feature/b` by the refused layout no longer makes discovery
  reuse it for `feature/b` (owner, PR #912 comment 8126840059: review round 1 blocker).
- Upgrade instructions are published before rollout: drop a redundant entry, or keep the default branch's entry with
  no `branch` and list only the non-default branches in one `repo`'s `branches`, noting that moving to
  branch-scoped children can change those entities' IDs.

## Non-goals

- Two refs of one remote repository side by side, re-scoping IDs, tag snapshots (#625). This delivers only #625's
  "refused at validation with a message naming the conflict" outcome for a second git source of one URL.
- Branch listing and same-name tags (#503). Sources with a local `path`; local multi-branch sources.

Consumers: operators of SemSource; no sem* product contract changes.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Refuse, failing boot (design D1, Open Questions).** A deployment configured this way (#303 used to recommend one
  `git` entry per branch) stops booting, every source included, until the operator follows the upgrade note. Today it
  boots and ingests one branch picked by write order.
- **Declared branches compare offline (D2), across spellings of one URL.** Unset differs from set: `repo url` beside `repo url branch: main`, or an
  explicit `main` beside a multi-branch clone, is refused even when `main` is the default; drop one.
- **Boot switches an existing checkout to the default branch (D4).** A remote multi-branch source's checkout on
  another branch is checked out to the default at boot; if that fails (a linked worktree holds the default), the source
  is `listing_failed` and the others boot.
- **`semsource add` refuses, runtime `add_source` updates (D3).** The CLI appends a second entry, so it is checked;
  the API replaces an ordinary entry and is refused only over a discovery-owned clone.
