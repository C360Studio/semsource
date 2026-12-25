# A git watch closes its channel when its context ends — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md`, `design.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Test

- [ ] 1.1 `TestGitHandler_Watch_ClosesOnContextCancel`: cite the Requirement; subtests for `Watch` and `WatchSeeded`;
  `stopWatch(t, cancel, ch)`; keep the 2 s closure assertion.
- [ ] 1.2 Mutation: withholding `defer close(ch)` fails both subtests.
- [ ] 1.3 `openspec validate --all --strict`, `task verify`, `scripts/ateam test-spec --base origin/main`.

## 2. Archive

- [ ] 2.1 Archive the change after the approving review record.
