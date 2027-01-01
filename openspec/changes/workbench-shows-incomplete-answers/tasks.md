# The workbench says when an answer is incomplete — tasks

## 0. Approval

- [ ] 0.1 Approve `proposal.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Caveats

- [x] 1.1 Write the tests that reproduce the defects: `fusion.test.ts`, `SearchPanel.test.ts`, `GraphPanel.test.ts`.
- [ ] 1.2 See those tests fail before the fix and record the output on the pull request.
- [ ] 1.3 Parser: read the five fields and `body_reason`, drop the two absent counts (`fusion.test.ts`).
- [ ] 1.4 Caveat sentences and component, shown in the search panel (`SearchPanel.test.ts`).
- [ ] 1.5 Graph panel: caveats of the shown graph and of the last query kept apart (`GraphPanel.test.ts`).
- [ ] 1.6 Deferral cause and missing body wording in both panels (`SearchPanel.test.ts`, `GraphPanel.test.ts`).
- [ ] 1.7 Browser test: a caveat stays with its answer across a readiness check (`ui/e2e/workbench.spec.ts`).

## 2. Verify

- [ ] 2.1 UI format, lint, check, unit and browser tests; `scripts/ateam test-spec --base origin/main`; each part of the
  fix mutated to show a test fails without it.

## 3. Archive

- [ ] 3.1 Archive the change after the approving review record.
