# graph_search: one entity type no longer fills the whole match list — tasks

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval

## 1. Repro (each fails on main unless marked a guard)

- [ ] 1.1 `processor/mcp-gateway` test: a word list of 30 commits then a dependency renders the first 24
  commits, then the dependency; `truncated` true; `total_matches` the substrate's count.
- [ ] 1.2 Guard: 40 commits render the first 25; 20 matches (18 commits) render whole.
- [ ] 1.3 The rule "Select up to 25 matches in rank order, initially taking up to 12 per type. Fill remaining slots with the highest-ranked skipped matches regardless of type. Show the selected matches in original rank order." holds for three types interleaved past 12 (commit, function, doc), and for two types
  (30 commits then 20 functions, interleaved): each gets 12 in the first pass and row 25 goes to the
  higher-ranked skipped hit.
- [ ] 1.4 The embedding-only reply follows the same fill (vector_rank kept per row).
- [ ] 1.5 The request sent to `graph.query.searchGraph` carries `limit: 100` (existing request-capture test).

## 2. Implementation

- [ ] 2.1 `fillByType` in `graph_matches.go`; `deriveMatches` and `deriveVectorMatches` use it in place of the
  plain cut.
- [ ] 2.2 `graphSearch` sends `Limit: gtypes.MaxSimilarityLimit`.
- [ ] 2.3 Tool description: "Select up to 25 matches in rank order, initially taking up to 12 per type. Fill remaining slots with the highest-ranked skipped matches regardless of type. Show the selected matches in original rank order." Plus: the answer text and community counts describe the fetched set, which can
  exceed the displayed list.
- [ ] 2.4 `go test ./processor/mcp-gateway/...`, `task lint`, `task spec:check`.

## 3. Measurement (on the mini, after the owner allows the stack)

- [ ] 3.1 Tier 0 over osh-core with history: OR03 regraded; the dependency's place in the substrate's list.
- [ ] 3.2 Reply bytes and wall time for OR03 and two other graph_search questions, before and after.
- [ ] 3.3 Rerun the scorecard's graph_search questions; nothing that passed on main fails.

## 4. Archive

- [ ] 4.1 Archive the change after the approving review record.
