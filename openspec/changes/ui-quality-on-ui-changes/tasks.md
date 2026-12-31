# Run the UI checks on a pull request only when the UI changes — tasks

## 0. Approval

- [ ] 0.1 Approve `proposal.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Workflow

- [x] 1.1 Scope step and step conditions in `ui-quality`; contract suites moved to `lint`.
- [x] 1.2 `scripts/test-ui-publish-workflow.sh` runs the scope step's script on real merge commits and checks that every
  later step carries the condition.
- [x] 1.3 Both paths shown on GitHub: skip run 53016014475, full run 53017855698.
- [x] 1.4 Requirement body under 500 characters; every old clause mapped to its new place in the PR body.

## 2. Archive

- [ ] 2.1 Archive the change after the approving review record.
