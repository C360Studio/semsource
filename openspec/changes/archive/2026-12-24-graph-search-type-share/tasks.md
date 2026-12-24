# graph_search: one entity type no longer fills the whole match list — tasks

## 0. Approval


## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 `processor/mcp-gateway` test: a word list of 30 commits then a dependency renders the first 24
  commits, then the dependency; `truncated` true; `total_matches` the substrate's count.
- [x] 1.2 Guard: 40 commits render the first 25; 20 matches (18 commits) render whole.
- [x] 1.3 The rule "Select up to 25 matches in rank order, initially taking up to 12 per type. Fill remaining slots with the highest-ranked skipped matches regardless of type. Show the selected matches in original rank order." holds for three types interleaved past 12 (commit, function, doc), and for two types
  (30 commits then 20 functions, interleaved): each gets 12 in the first pass and row 25 goes to the
  higher-ranked skipped hit.
- [x] 1.4 The embedding-only reply follows the same fill (vector_rank kept per row).
- [x] 1.5 The request sent to `graph.query.searchGraph` carries `limit: 100` (existing request-capture test).

## 2. Implementation

- [x] 2.1 `fillByType` in `graph_matches.go`; `deriveMatches` and `deriveVectorMatches` use it in place of the
  plain cut.
- [x] 2.2 `graphSearch` sends `Limit: gtypes.MaxSimilarityLimit`.
- [x] 2.3 Tool description: "Select up to 25 matches in rank order, initially taking up to 12 per type. Fill remaining slots with the highest-ranked skipped matches regardless of type. Show the selected matches in original rank order." Plus: the answer text and community counts describe the fetched set, which can
  exceed the displayed list.
- [x] 2.4 `go test ./processor/mcp-gateway/...`, `task lint`, `task spec:check`.

## 3. Measurement (on the mini, after the owner allows the stack)

- [x] 3.1 Tier 0 over osh-core with history: OR03 regraded; the dependency's place in the substrate's list.
- [x] 3.2 Reply bytes and wall time for OR03 and two other graph_search questions, before and after.
- [x] 3.3 Rerun the scorecard's graph_search questions; nothing that passed on main fails.

## 3a. Review round 1 (REQUEST CHANGES at 324c30f)

D1 is qualified: the substrate fits its final reply, but not the batch read of the fetched entities that comes
before it. That read can be refused as `response_too_large` at 100 where 25 fit (a multi-module release history).

- [x] 3a.1 On a `response_too_large` refusal at limit 100, and on no other error, `graphSearch` retries once at 25
  with the same query. If the retry fails, its error is returned.
- [x] 3a.2 Unit tests: success at 100 → 25, a second refusal, no retry on another error.
- [x] 3a.3 MCP integration test: real Tier 0 components, 100 commits each touching 40 files. Limit 100 is refused;
  graph_search answers with 25 rows of 100, truncated.
- [x] 3a.4 Correct the measurement summary's "never refused" claim. Archive-safe citations on the new tests;
  citations on the changed request and description tests. `scripts/ateam test-spec --base origin/main` and
  `task verify` pass.

## 4. Archive

- [x] 4.1 Archive the change after the approving review record.
