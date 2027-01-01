# A new graph query replaces the graph — tasks

## 0. Approval

- [ ] 0.1 Approve `proposal.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Replace and select

- [ ] 1.1 Write the tests that reproduce the defects: a truncated reply for B after A (`GraphPanel.test.ts`, `model.test.ts`)
  and the same in the browser (`ui/e2e/workbench.spec.ts`).
- [ ] 1.2 See them fail before the fix and record the output on the pull request.
- [ ] 1.3 `model.ts` builds the graph from one reply; the merge, mode and reason go.
- [ ] 1.4 `GraphPanel.svelte` selects from each reply; truncation becomes a line in `caveats.ts`.
- [ ] 1.5 Remove `view_revision` from `contracts/graph.ts`, `model.ts`, `GraphPanel.svelte`, `GraphView.svelte`, the fixtures
  and their tests.
- [ ] 1.6 Tests that a miss, deferral, error and cancel after a replacement keep the new graph, selection and limits.
- [ ] 1.7 Correct the texts that describe the merge: `README.md`, `ROADMAP.md` Known Limits, the `source-workbench` Purpose, and
  a dated note in `docs/adr/0009-semsource-owned-optional-workbench.md`.

## 2. Verify

- [ ] 2.1 UI format, lint, check, unit and browser tests; `scripts/ateam test-spec --base origin/main`; each part of the
  fix mutated to show a test fails without it.

## 3. Archive

- [ ] 3.1 Archive the change after the approving review record.
