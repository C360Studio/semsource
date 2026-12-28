# A runtime removal of a discovered submodule follows it across pin moves — tasks

## 0. Approval

- [ ] 0.1 Owner approves `proposal.md`, `design.md` and the spec delta.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Boot reconcile (tests first; each cites the new Requirement)

- [ ] 1.1 Carry (D1, D2) in `reconcileDiscovery`: unit tests over the fake store: the ast component disabled at pin
  `aaa…` and the pin moved to `bbb…` → the `bbb…` ast name is put disabled, the `aaa…` name is deleted, docs and
  config at `bbb…` are put enabled, and the record and manifest name the `bbb…` set; all three disabled → all three
  `bbb…` names disabled; nothing disabled → today's behaviour (all enabled, old names retired); a second parent
  linking the same submodule at another path keeps its own enabled components; a boot that stopped after the put and
  before the delete (record holding both names) finishes the delete on the next boot.
- [ ] 1.2 A failed submodule parent (listing failed, awaiting checkout) carries nothing and deletes nothing.
- [ ] 1.3 Unpopulated link holds (judge round 1): all three kinds disabled at pin `aaa…`; boot with the gitlink
  moved to `bbb…` and the tree empty → the `aaa…` names stay recorded and in place, nothing is put for `lib`; next
  boot with the tree populated → `bbb…` names put disabled, `aaa…` names deleted. Same with only ast disabled: the
  held boot keeps ast `aaa…` recorded and retires the enabled docs/config `aaa…` names; the populated boot puts ast
  `bbb…` disabled and docs/config `bbb…` enabled. A `.gitmodules` entry with no gitlink holds nothing.

## 2. Runtime check (D3)

- [ ] 2.1 `DiscoveryWatch` names the submodule paths whose three kinds are disabled after reconcile (disabled
  components and held names alike); `checkWatch` drops `added`, `changed` and `removed` for them. Tests: fully
  removed link with a moved pin → no pending entry and `restart_required: false`; partly removed link with a moved
  pin → `changed`; a fully removed link that is gone → no pending entry; a fully removed held link whose tree is
  populated while running → no pending entry; a held link with only ast disabled, populated → `added`.

## 3. Docs and close

- [ ] 3.1 README "Branch and submodule discovery": a removed submodule stays removed across pin moves.
- [ ] 3.2 `task verify` green; archive the change after the approving review record.
