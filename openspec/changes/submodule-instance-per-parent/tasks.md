# Each parent source owns its submodule instance names — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Unique parent slug (D1; tests first, each citing the new Requirement)

- [ ] 1.1 `planDiscovery` builds `parentSlug` as `SystemSlug(project or repoPath) + "-" + 8 hex of sha256(url+path)`.
  Tests: two same-folder `git` parents with distinct URLs build disjoint names and identical ast project/version;
  two `git` parents declaring one `project` build disjoint names; the slug is a literal for a fixed key (independent
  oracle: `printf '%s' <key> | shasum -a 256`); a second boot of the same declaration builds the same names.
- [ ] 1.2 Update the `internal/subwatch` package doc and the `followRemovals` warning text (D4).

## 2. Removals across the rename and the #913 edges (D2, D3)

- [ ] 2.1 Steady state over the two-clone fixture (both orders): fork's removal leaves upstream enabled with nothing
  removed; edge 1 (upstream checkout missing, and upstream source dropped) while the fork moves its pin → carried;
  edge 2 (fork tree emptied, then initialized while running) → `Removed` names `lib`, no pending `added`.
- [ ] 2.2 `localRoots` maps a root no listed parent holds through the shared folder name (outermost occurrence first,
  first match wins); `notePath` reads held names' roots through it. Upgrade-boot tests from a hand-written old-slug
  record and config: shared name disabled with upstream present, with upstream missing, with the fork's tree empty
  (held, `Removed` names `lib`; after init and restart carried); shared name enabled → both new names enabled, old
  gone; each followed by a second boot that writes nothing. A root with no occurrence of the folder name stays
  unmapped.

## 3. Docs and close

- [ ] 3.1 README "Branch and submodule discovery": remove the #913 shared-name limits; add an upgrade note (one-time
  rename of submodule components, one re-index of enabled ones under the same IDs, new names in status and
  `remove_source`). ADR-0012 stays as written (its `via-<parent>-<path>` form is unchanged).
- [ ] 3.2 `task verify` green; archive the change after the approving review record.
