# Each parent source owns its submodule instance names — tasks

## 0. Approval

- [x] 0.1 Proposal, design and spec delta approved by the judge (Judged-by, round 3).

## 1. Unique parent slug (D1; tests first, each citing the new Requirement)

- [x] 1.1 `planDiscovery` builds `parentSlug` as `SystemSlug(project or repoPath) + "-" + 8 hex of sha256(url+path)`.
  Tests: two same-folder `git` parents with distinct URLs build disjoint names and identical ast project/version;
  two `git` parents declaring one `project` in different folders build disjoint names; the slug is a literal for a fixed key (independent
  oracle: `printf '%s' <key> | shasum -a 256`); a second boot of the same declaration builds the same names.
- [x] 1.2 Update the `internal/subwatch` package doc and the `followRemovals` warning text (D4).

## 2. Removals across the rename and the #913 edges (D2, D3)

- [x] 2.1 Steady state over the two-clone fixture (both orders): fork's removal leaves upstream enabled with nothing
  removed; edge 1 (upstream checkout missing, and upstream source dropped) while the fork moves its pin → carried;
  edge 2 (fork tree emptied, then initialized while running) → `Removed` names `lib`, no pending `added`.
- [x] 2.2 D3 in `localRoots` (step 1 folder name; step 2 unique whole-segment tail of the stored root, a listed
  link or beneath a listed empty link, whose full legacy suffix from an extracted `subwatch.Suffix` ends the old
  name), and `notePath` reads held names' roots through it. Upgrade-boot tests from a hand-written old-slug record and
  config, for both pairs (one folder name; `git` sources `/work/app` and `/work/app-fork` declaring project `app`),
  fork first and upstream listed last: upstream present; upstream dropped with the pin moved; upstream's checkout
  missing → all three kinds disabled under the fork's new names and old names gone; fork tree deinit'd with upstream
  dropped → held, `Removed` names `lib`, a runtime init reports nothing pending, restart carries; shared name enabled
  → new names enabled. Nested, over the `TestSubmoduleRemovalHeldBeneathEmptyAncestor` layout with the project pair:
  `a/sub-b` removed (all three kinds), upstream dropped, plain clone of the fork → `Removed` contains `a/sub-b`, a
  recursive init reports no `added` for `a/sub-b` (an enabled `a` may be pending), restart carries all three kinds.
  Each followed by a second boot that writes nothing. Two candidate tails whose legacy suffixes are equal map nothing.

## 3. Docs and close

- [x] 3.1 README "Branch and submodule discovery": remove the #913 shared-name limits; add an upgrade note (one-time
  rename of submodule components, one re-index of enabled ones under the same IDs, new names in status and
  `remove_source`). ADR-0012 stays as written (its `via-<parent>-<path>` form is unchanged).

## 4. Review round 1 (REQUEST CHANGES at cbcb42a)

- [x] 4.1 A parent declared as path `.` stores roots with no checkout prefix (`lib`): `byLegacySuffix` takes the
  whole relative root as a candidate tail (segment zero), and `within` treats every relative path that does not
  climb out as beneath `.`, so the listed-parent mapping applies too. `TestSubmoduleUpgradeKeepsRemovals` and
  `TestSubmoduleUpgradeKeepsRemovalOfEmptiedLink` run the relative pair (`.` and `../app-fork`, one project) for
  upstream present, dropped plus pin move, enabled, deinit and nested recursive init; `TestWithinWorkingDirectory`
  pins the rule over literals.

## 5. Review round 2 (REQUEST CHANGES at 18cf768)

- [x] 5.1 A root inside the receiving checkout is its own only when it is a link the parent builds or holds; otherwise
  the deepest other listed checkout, then the folder name, then the legacy suffix map it (a linked worktree nested in
  the receiving checkout and declared as another source). The upgrade tests run the worktree pair (`.` with
  `.worktrees/review`, and the same by absolute paths, one project) for upstream present, dropped plus pin move,
  enabled, deinit and nested recursive init.

## 6. Close

- [x] 6.1 `task verify` green; archive the change after the approving review record.
