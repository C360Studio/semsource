# Design: each parent source owns its submodule instance names

## Context

- `planDiscovery` builds a submodule parent's slug from `entityid.SystemSlug(repoPath)`, or from `project` when set
  (`cmd/semsource/discovery.go:176-179`). For an absolute path `SystemSlug` keeps only the folder name
  (`entityid/entityid.go:151-153`). `subwatch.pinEntries` turns it into the instance suffix
  `via-<slug>-<link path>` (`internal/subwatch/subwatch.go:114`), which `applyInstanceSuffix` appends to the ast,
  doc and cfgfile instance names (`internal/sourcespawn/components.go:209`). Entity identity never reads it.
- Two parents with one folder name and no `project`, or one `project`, therefore build one instance name per shared
  (submodule URL, pin, link path); `discoveryPlan.desired` keeps the last builder's config. The #349 check refuses
  such pairs of `repo` sources (their doc and cfgfile systems collide) and of path-only `git` sources, so the reachable
  shape is a `git` source with its own `url` beside another source of one folder name (see `proposal.md`).
- PR #913 made a runtime removal follow its link across pin moves by matching a recorded disabled name to a name
  built this boot over the same roots (`followRemovals`, `discovery.go:378`), mapped onto each parent's checkout by
  `localRoots` (`discovery.go:443`) when the stored config holds another listed parent's root. For a shared name it
  keeps the removal only when every builder carries one (owner answer A) and warns. Its README discloses two edges:
  the other parent absent at the carrying boot, and this parent's tree emptied (`Removed` lacks the path because
  `notePath` reads the stored, foreign root, `discovery.go:557`).

## Goals / Non-Goals

Goals: no two parents ever build one submodule instance name; the rename on upgrade keeps every link's on/off state;
the two #913 edges are covered by tests. Non-goals are in `proposal.md`.

## Decisions

### D1. The slug: readable part plus a hash of the source key

`parentSlug = SystemSlug(project or repoPath) + "-" + hex(sha256(src.URL + src.Path))[:8]`, computed in
`planDiscovery` and passed to `subwatch.Config.ParentSlug` unchanged in shape. The key is the one discovery already
owns parents by (`plan.owner(state.Source, …)`, `src.URL + src.Path`), so it is unique among declared parents: two
sources with one key are one parent, and a `repo` and a `git` source with one key are refused by the #349 git-system
collision check. It is cwd-independent (declared text, not an absolute path) and stable across restarts. 8 hex keeps
names short; a collision needs two parents of one folder name whose keys share 32 bits.

Alternatives: hashing only `path` sources without `project` renames fewer components but leaves `project` sharing;
the whole path spelled out makes 60+ character suffixes from home directories. Both rejected.

### D2. No storage break; the rename rides the existing reconcile

Only instance names change; `Project`, `Version` and paths of the entries are the same, so entity IDs are the same
(ADR-0012). Rule 1's clean break applies to identity-breaking changes; this is not one. At the upgrade boot each
parent's previous record names the old names and this boot builds new ones over the same roots:

- an enabled old name is not desired and is retired (`retires`), and the new name is put: one re-index of that
  submodule under the same IDs;
- a disabled old name is matched by factory and roots and carried (`followRemovals`): the new name is put disabled,
  the old deleted. A formerly shared disabled name is carried by every parent that recorded it, so it stays off in
  both, which is what it was. A pre-upgrade removal that #913 left unapplied (one parent of a shared name) stays
  unapplied: the effective state is kept, not re-decided.

### D3. Foreign roots at the upgrade boot (the two #913 edges)

After this change a stored root is always the parent's own, so both edges can only arise from a pre-upgrade shared
name. `localRoots` maps a foreign root only through another **listed** parent's root, so at the upgrade boot:

1. the other parent absent (checkout missing, or source dropped): the root maps to nothing, matching fails, and the
   removal is lost;
2. this parent's tree empty: the name is held, but `markRemoved` files it by its stored root, so `Removed` lacks the
   path and a runtime init reports a pending `added`.

A legacy shared name arises two ways: one folder name (`/work/upstream/app`, `/work/fork/app`), or one `project`
with different folders (`/work/app`, `/work/app-fork`, both `"project": "app"`; judge round 1). Fix, in
`localRoots`, for a root no listed parent's root holds, two steps in order; `notePath` reads a held name's roots
through the same mapping, so `Removed` names the local path:

1. **Folder name** (matching checkouts): for each occurrence of `/<base(o.root)>/` in the root, outermost first, the
   rest is read as a path beneath `o.root`; the first that matches a name this boot builds, or lies beneath an empty
   link, wins. This also places a nested link beneath an empty one, whose path the inventory cannot list.
2. **Legacy link suffix** (any shared name): the old name was built by this parent before upgrade, so it ends in
   `-` + the slug of `subwatch.Suffix(legacySlug, rel)`, where `legacySlug` is today's slug
   (`SystemSlug(project or repoPath)`) and `rel` the link's path. `subwatch.Suffix` is today's suffix construction,
   extracted so both callers share it. The candidates are the whole-segment tails of the stored root that are one
   of this parent's listed links (materialized or empty) or lie beneath a listed empty link (a hidden descendant,
   which the inventory cannot list: judge round 2). A tail whose full legacy suffix ends the old name is accepted
   when it is the only one; the root then maps to `o.root/<tail>`. With none or several, it stays unmapped. No
   hyphen is decoded and no mapping is persisted: the stored root, the old name and this boot's inventory suffice.

Both steps feed holding (`beneathAny(o.empty)`), matching and `Removed` alike, so a removed nested link beneath an
empty one is held at its own path, listed in `Removed`, reported as nothing pending after a recursive init, and
carried at the next boot. An enabled ancestor may still be reported pending; that is correct.

### D4. The shared-name branch stays as a guard

With D1 several builders of one submodule name need two parents with one key, which D1 shows cannot be declared.
`followRemovals`' every-builder rule and warning stay as a guard (deleting them changes nothing reachable); the
warning drops its `#914` reference. The #913 requirement on shared names is removed from the spec.

## Risks / Trade-offs

- **One re-index of every enabled submodule at the upgrade boot.** Same IDs, so idempotent; cost is time on large
  submodules. Status, `remove_source` and the next-boot manifest show new names.
- **A `path` or `url` text edit renames.** `./app` to `app` builds new names (carried like a move: removals survive,
  enabled content re-indexes once). Today a `project` edit already does this.
- **D3 runs only on upgrade-boot foreign roots** (no listed parent holds them, recorded under this parent). Step 1
  is a heuristic checked against what this boot builds; step 2 needs a unique link. A wrong or ambiguous mapping
  matches nothing and changes nothing.

## Open Questions

1. Fix or disclose the two #913 edges at the upgrade boot? **Resolved: A, fix (D3)** (owner answer typed in t167,
   relayed by the coordinator 2026-12-28 and recorded on PR #915). The disclose alternative is not taken.

## Tests

- Unit (`internal/subwatch`, `cmd/semsource`): two same-folder `path` parents build distinct names; the slug is
  stable across restarts and differs by key; `project` parents with one project build distinct names.
- Reconcile over the #913 two-clone fixture: a removal in the fork leaves upstream enabled; edge 1 and edge 2 in the
  steady state (#914 comment) carry and report `Removed` with the path.
- Upgrade boot from a hand-written old-slug record and config, for both pairs (one folder name; one project with
  `/work/app` and `/work/app-fork`), fork first, upstream listed last so its root is stored: shared name disabled with
  upstream present, with upstream dropped and the pin moved, with upstream's checkout missing → all three kinds
  disabled under the fork's new names, old names gone; the fork's tree empty (deinit) → held, `Removed` names `lib`,
  a runtime init reports nothing pending, restart carries; shared name enabled → new names enabled. Nested, over the
  `a`/`sub-b` fixture with the `/work/app` + `/work/app-fork` pair, `a/sub-b` removed, upstream dropped, plain clone
  of the fork → held, `Removed` has `a/sub-b`, recursive init reports no `added` for it, restart carries all three
  kinds. Each is followed by a second boot that writes nothing. Ambiguous tails (links `a-b` and `a/b`) map nothing.
