# No document passage is longer than the text Tier 1 embeds — tasks

## 0. Approval

- [ ] 0.1 Owner (or judge) approves `proposal.md` and the spec delta. Hold: OPEN-Q proposal awaits owner approval

## 1. Tests (each fails on main unless marked a guard)

- [ ] 1.1 `handler/doc`: long prose before a fence, after one, and around a `KEY=VALUE` block is split at the target;
  no passage exceeds 3,500 bytes and the passages still tile the document.
- [ ] 1.2 A fence over 3,500 bytes is cut at the same lines with and without prose beside it; a fence of 3,000 bytes
  stays whole both ways (guard).
- [ ] 1.3 A 9,000-byte line inside a fence is cut at or below 3,500 bytes, never inside a multi-byte character.
- [ ] 1.4 Comment and blank lines between key groups are in the passage of the group that follows.
- [ ] 1.5 A fuzz test over mixed prose, fences and `KEY=VALUE` blocks checks tiling and the maximum on every input.

## 2. Implementation

- [ ] 2.1 `handler/doc/splitter.go`: the spans from both size-independent paths go through the size rules; the line
  cutter cuts an over-long line; key groups leave no gap; `hardMax` is 3,500.
- [ ] 2.2 State the real cut in `splitter.go`, `entities.go`, `source/vocabulary/doc.go`, the tests that say 8,000,
  and `scripts/scorecard/README.md`.
- [ ] 2.3 File the follow-up issue for the model's 512-token window and name it in the spec's Purpose.

## 3. Verification

- [ ] 3.1 `task verify`, the doc-tail integration test with `-race`, `task spec:check`, and
  `scripts/ateam test-spec --base origin/main`.
- [ ] 3.2 Overlay mutants (`scripts/ateam mutate`) of each changed branch are caught.
- [ ] 3.3 Re-measure this repository and SemEngine's docs: no passage whose title and body exceed 4,000 characters.

## 4. Archive

- [ ] 4.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.
