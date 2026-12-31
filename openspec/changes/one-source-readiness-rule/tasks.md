# One rule for source readiness on status, capabilities and health — tasks

## 0. Approval

- [ ] 0.1 Approve `proposal.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Rule

- [ ] 1.1 Tests that feed source reports through `handleStatusReport` and read status, capabilities and health: a parse
  failure, a failed git poll and its recovery, a failing seed before and after the seed timeout, seed loss, and a
  seeding source. `TestSourceRule_*` in `processor/source-manifest`; the parse and seeding cases fail on main.
- [ ] 1.2 `sourceReadiness` and `buildHealthPayload` take readiness from the phase and share one check for a current
  failure; `source_inventory` is always `ready`.
- [ ] 1.3 The Sources card shows the source reason; `WorkbenchShell.test.ts` covers it.

## 2. Archive

- [ ] 2.1 Archive the change after the approving review record.
