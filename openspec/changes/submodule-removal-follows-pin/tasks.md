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

## 2. Runtime check (D3)

- [ ] 2.1 `DiscoveryWatch` names the submodule paths whose every kind is disabled after reconcile; `checkWatch`
  drops `changed` and `removed` for them. Tests: fully removed link with a moved pin → no pending entry and
  `restart_required: false`; partly removed link with a moved pin → `changed`; a fully removed link that is gone →
  no pending entry.

## 3. Docs and close

- [ ] 3.1 README "Branch and submodule discovery": a removed submodule stays removed across pin moves.
- [ ] 3.2 `task verify` green; archive the change after the approving review record.
