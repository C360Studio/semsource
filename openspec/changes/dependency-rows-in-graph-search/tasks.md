# Tasks: dependency rows in graph_search

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests first (`processor/mcp-gateway`; premise: `graphSearch` returns only the substrate's matches)

- [ ] 1.1 R05's wording over a listing with semengine, semstreams and unrelated dependencies: both rows follow the
  ranked matches, with their versions and repositories and no `relevance`. Fails on main.
- [ ] 1.2 A question with no trigger word, or no name word, sends no listing request and its reply is unchanged.
- [ ] 1.3 Selection table with hand-written expectations: best match per word, order, the 12-row cap, `matched` and
  `shown`, no repeat of a ranked row, a stale-marked dependency left out.
- [ ] 1.4 A failed listing and a capped one: the ranked list is returned and `dependency_matches.error` is set.

## 2. Implementation

- [ ] 2.1 Trigger, name words and selection as pure functions; the listing through `graph/prefixlist`.
- [ ] 2.2 Tool description states the added rows; `TestToolsListSchemaBudget` still passes at 11,264 bytes.
- [ ] 2.3 Integration test: a real config entity marked stale is not listed, an unmarked one is.

## 3. Measure (needs the owner's word for a live stack)

- [ ] 3.1 Relationship band at Tier 0 and Tier 1 on the mini: 5 of 7, 0 wrong claims, no other verdict changed.
- [ ] 3.2 Bytes and wall time of R05, and of OSH G01-G03, OR03 and OR04, before and after. Results in a
  `scripts/scorecard/results/SUMMARY-638-*.md`.

## 4. Close

- [ ] 4.1 `task lint`, unit and integration tests, `scripts/ateam test-spec --base origin/main`, specialist review.
- [ ] 4.2 Archive this change after the approving review record.
