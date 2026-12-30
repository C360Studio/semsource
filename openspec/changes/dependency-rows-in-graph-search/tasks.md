# Tasks: dependency rows in graph_search

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Tests first (`processor/mcp-gateway`; premise: `graphSearch` returns only the substrate's matches)

- [ ] 1.1 R05's wording over a listing with semengine, semstreams and unrelated dependencies: both rows follow the
  ranked matches, with their versions and repositories and no `relevance`. Fails on main.
- [ ] 1.2 A question with no trigger word, or no name word, sends no listing request and its reply is unchanged.
- [ ] 1.3 Selection table with hand-written expectations: react and react-dom both appear when asked together; a family
  prefix; the 12-row cap with `matched` and `shown`; no repeat of a ranked row; a stale-marked dependency left out.
  Ordinary named packages as acceptance cases: semengine, semstreams, testify, nats.go, svelte.
- [ ] 1.4 The cap does not hide a spelled-out package: svelte in two repositories among 19 matches, and
  `golang.org/x/sync` by full path among more than 12 `golang.org` modules. Fails with ID order alone.
- [ ] 1.5 A failed listing, one that times out after the ranked search, and a capped one: the ranked rows are returned
  and `dependency_matches.error` is set. A failed ranked search sends no listing request.

## 2. Implementation

- [ ] 2.1 Trigger, name words and selection as pure functions; the listing through `graph/prefixlist`.
- [ ] 2.2 Tool description states the added rows; `TestToolsListSchemaBudget` still passes at 11,264 bytes.
- [ ] 2.3 Integration test: a real config entity marked stale is not listed, an unmarked one is.

## 3. Measure (after approval; the owner allowed temporary stacks for #638 on 2026-12-29)

One stack at a time on the mini, stopping under 11 GiB free; remove only what the run created; dogfood stack left down.

- [ ] 3.1 Relationship band at Tier 0 and Tier 1 on the mini: 5 of 7, 0 wrong claims, no other verdict changed.
- [ ] 3.2 Bytes and wall time of R05, and of OSH G01-G03, OR03 and OR04, before and after. Results in a
  `scripts/scorecard/results/SUMMARY-638-*.md`.

## 4. Close

- [ ] 4.1 `task lint`, unit and integration tests, `scripts/ateam test-spec --base origin/main`, specialist review.
- [ ] 4.2 Archive this change after the approving review record.
