# A runtime removal of a discovered submodule follows it across pin moves — tasks

## 0. Approval

- [x] 0.1 Owner approves `proposal.md`, `design.md` and the spec delta.

## 1. Boot reconcile (tests first; each cites the new Requirement)

- [x] 1.1 Carry (D1, D2) in `reconcileDiscovery`: unit tests over the fake store: the ast component disabled at pin
  `aaa…` and the pin moved to `bbb…` → the `bbb…` ast name is put disabled, the `aaa…` name is deleted, docs and
  config at `bbb…` are put enabled, and the record and manifest name the `bbb…` set; all three disabled → all three
  `bbb…` names disabled; nothing disabled → today's behaviour (all enabled, old names retired); a second parent
  linking the same submodule at another path keeps its own enabled components; a boot that stopped after the put and
  before the delete (record holding both names) finishes the delete on the next boot.
- [x] 1.2 A failed submodule parent (listing failed, awaiting checkout) carries nothing and deletes nothing.
- [x] 1.3 Unpopulated link holds (judge round 1): all three kinds disabled at pin `aaa…`; boot with the gitlink
  moved to `bbb…` and the tree empty → the `aaa…` names stay recorded and in place, nothing is put for `lib`; next
  boot with the tree populated → `bbb…` names put disabled, `aaa…` names deleted. Same with only ast disabled: the
  held boot keeps ast `aaa…` recorded and retires the enabled docs/config `aaa…` names; the populated boot puts ast
  `bbb…` disabled and docs/config `bbb…` enabled. A `.gitmodules` entry with no gitlink holds nothing.
- [x] 1.4 Nested hold (judge round 2), over the two-level fixture (`a` linking `sub-b`): all three kinds of
  `a/sub-b` disabled at `bbb1…`; `a` bumped so `sub-b` moves to `bbb2…`; plain clone, boot → the `a/sub-b` `bbb1…`
  names stay recorded and in place while `a`'s own kinds are retired or held by their own state; non-recursive init
  of `a`, boot → still held at `a/sub-b`; recursive init, boot → `bbb2…` names put disabled, `bbb1…` deleted. Same
  with only ast of `a/sub-b` disabled. A sibling path `ab` with enabled components is not held by an empty `a`.

## 2. Runtime check (D3)

- [x] 2.1 `DiscoveryWatch` names the submodule paths whose three kinds are disabled after reconcile (disabled
  components and held names alike); `checkWatch` drops `added`, `changed` and `removed` for them. Tests: fully
  removed link with a moved pin → no pending entry and `restart_required: false`; partly removed link with a moved
  pin → `changed`; a fully removed link that is gone → no pending entry; a fully removed held link whose tree is
  populated while running → no pending entry; a held link with only ast disabled, populated → `added`; nested:
  populating `a` and `a/sub-b` while running, with `a/sub-b` fully removed and `a` enabled → `a` `added` only;
  with only ast of `a/sub-b` disabled → `a` and `a/sub-b` `added`.

## 3. Docs and close

- [x] 3.1 README "Branch and submodule discovery": a removed submodule stays removed across pin moves.
- [x] 3.2 `task verify` green; archive the change after the approving review record.

## 4. Review round 1 (REQUEST CHANGES at d32828cd; owner answer A, PR #913 comment 8153080708)

- [x] 4.1 Shared names (D4): `discoveryPlan.add` keeps each owner's own config; carry matches and `markRemoved`
  files paths from it. Tests over two recursive clones with one folder name: upstream at v2, fork at v1 with one
  kind and with all kinds removed; fork moved to v2; both declaration orders → shared names enabled, upstream's
  `Removed` empty and naming no outside path, the warning logged; a restart writes nothing and keeps them enabled;
  both parents removed and both moved → disabled and old names deleted; a shared name already disabled stays
  disabled with the warning; a fork whose `lib` is held (plain clone) leaves upstream's names unchanged.

## 5. Review round 2 (REQUEST CHANGES at 873eddb2)

- [x] 5.1 A shared pin that splits (D4): a carried old name another parent still builds, holds or keeps (the next
  record) or the file generates is not deleted; one still built is put again disabled with that parent's config.
  Each parent matches a stored root by its own path beneath its checkout; a carry onto a name disabled in effect
  turns no parent off and goes ahead. Tests: both orders, either parent moving, one and all kinds, two restarts,
  the other parent following, both moving together, and the parent that stays holding the old pin.
