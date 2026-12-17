# No document passage is longer than the text Tier 1 embeds — tasks

## 0. Approval

- [x] 0.1 Owner (or judge) approves `proposal.md` and the spec delta.

## 1. Tests (each fails on main unless marked a guard)

- [x] 1.1 `handler/doc`: long prose before a fence, after one, and around a `KEY=VALUE` block is split at the target;
  no passage exceeds 3,500 bytes and the passages still tile the document.
- [x] 1.2 A fence over 3,500 bytes is cut at the same lines with and without prose beside it; a fence of 3,000 bytes
  stays whole both ways (guard).
- [x] 1.3 A 9,000-byte line inside a fence is cut at or below 3,500 bytes, never inside a multi-byte character.
- [x] 1.4 Comment and blank lines between key groups are in the passage of the group that follows.
- [x] 1.5 A fuzz test over mixed prose, fences and `KEY=VALUE` blocks checks tiling and the maximum on every input.

## 2. Implementation

- [x] 2.1 `handler/doc/splitter.go`: the spans from both size-independent paths go through the size rules; the line
  cutter cuts an over-long line; key groups leave no gap; `hardMax` is 3,500.
- [x] 2.2 State the real cut in `splitter.go`, `entities.go`, `source/vocabulary/doc.go`, the tests that say 8,000,
  and `scripts/scorecard/README.md`; `check-composition.py` uses the new maximum as its window.
- [x] 2.3 File the follow-up issue for the model's 512-token window and name it in the spec's Purpose.

## 3. Verification

- [x] 3.1 `task verify`, the doc-tail integration test with `-race`, `task spec:check`, and
  `scripts/ateam test-spec --base origin/main`.
- [x] 3.2 Overlay mutants (`scripts/ateam mutate`) of each changed branch are caught.
- [x] 3.3 Re-measure this repository and SemEngine's docs: no passage whose title and body exceed 4,000 characters.

## 4. Review round 1 (a fence that fits was cut when prose touched it)

- [x] 4.1 A block over the target size is separated at its fence edges before it is sized, so prose or another fence
  touching a fence with no blank line between gets its own size rule (`TestProseTouchingAFence`).
- [x] 4.2 Whether a fence is a settings list is judged without the prose touching it
  (`TestSettingsTouchedByProseAreDivided`).
- [x] 4.3 `FuzzSplitIsBounded` also checks that a fence that fits the maximum, and holds no settings, is in one passage.

## 5. Review round 2 (a fence showing a fence was split at the shown markers)

- [x] 5.1 `scanLines` tracks the open fence's character, length and indentation, reusing `leadingRun` and
  `blockCloses`; only real markers open or close a block (`TestFenceShowingAFenceIsOneBlock`,
  `TestFenceMarkersAndHeadings`).
- [x] 5.2 The settings list judges a shown marker as one of the block's lines.
- [x] 5.3 `FuzzSplitIsBounded` generates nested, longer, trailing-text and indented markers.
- [x] 5.4 Compare fence lines with a CommonMark parser and with `main` over real documents.

## 6. Archive

- [ ] 6.1 After the approving review record, move the change to `openspec/changes/archive/` in a document-only commit.
