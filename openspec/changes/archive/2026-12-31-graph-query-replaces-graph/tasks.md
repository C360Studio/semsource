# A new graph query replaces the graph — tasks

## 0. Approval

- [x] 0.1 Approve `proposal.md` and the spec delta.

## 1. Replace and select

- [x] 1.1 Write the tests that reproduce the defects: a truncated reply for B after A (`GraphPanel.test.ts`) and
  the same in the browser (`ui/e2e/workbench.spec.ts`).
- [x] 1.2 See them fail before the fix and record the output on the pull request.
- [x] 1.3 `model.ts` builds the graph from one reply; the merge, mode and reason go.
- [x] 1.4 `GraphPanel.svelte` selects from each reply; truncation becomes a line in `caveats.ts`.
- [x] 1.5 Remove `view_revision` from `contracts/graph.ts`, `model.ts`, `GraphPanel.svelte`, `GraphView.svelte`, the fixtures
  and their tests.
- [x] 1.6 Tests that a miss, deferral, error and cancel after a replacement keep the new graph, selection and limits.
- [x] 1.7 Correct the texts that describe the merge: `README.md`, `ROADMAP.md` Known Limits, the `source-workbench` Purpose,
  `docs/integration/semstreams-ui-asks.md`, and a dated note in `docs/adr/0009-semsource-owned-optional-workbench.md`.

## 2. Verify

- [x] 2.1 UI format, lint, check, unit and browser tests; `scripts/ateam test-spec --base origin/main`; each part of the
  fix mutated to show a test fails without it.

## 3. Archive

- [x] 3.1 Archive the change after the approving review record.
