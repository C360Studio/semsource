# Design: graph_search per-type share of the match list

## Context

`graph_search` (`processor/mcp-gateway/query_tools.go:263`) sends `GlobalSearchRequest{Query, Limit: 25}` to
`graph.query.searchGraph`. At Tier 0 the substrate answers from graph-lexical, field-weighted BM25 over each
entity's name and body (`semengine graph/lexical`). The gateway renders the reply's matches in order and cuts at
`maxGraphMatches` (`graph_matches.go:139`). A corpus with full history holds thousands of commit entities whose
messages repeat a question's common words ("library", "gradle", "version"). They fill all 25 rows before a config
dependency that matches the rare word ("cloning") in its name. The substrate accepts up to
`graph.MaxSimilarityLimit` (100) and fits its reply to the NATS payload limit (`fitTextSearch`), reporting what it
left out as `truncated`.

## Goals / Non-Goals

Goals: an ordinary question that names a non-commit entity finds it among many matching commits at Tier 0, with no
new tool surface. Keep the result bounded at 25 rows and honest about the total.

Non-goals: paging, a type filter, changing BM25 or field weights (substrate-owned), `code_search` ranking (C03).

## Decisions

### D1. Fetch the substrate maximum, show 25

`Limit: graph.MaxSimilarityLimit`. The reply grows from at most 25 matches to at most 100 matches, each with its
entity triples. The substrate already fits the reply to `max_payload`, so a very large set still comes back
truncated, never refused. The agent-facing result stays at 25 rows: the 197 KB token-bomb finding
(`graphrag-access`) is about the result the agent receives, and that does not grow.

### D2. Per-type share: 12 of 25

The rule: "Select up to 25 matches in rank order, initially taking up to 12 per type. Fill remaining slots with the highest-ranked skipped matches regardless of type. Show the selected matches in original rank order."

`fillByType(matches []graphMatch, rows, share int) []graphMatch`, pure, in `graph_matches.go`:

1. Walk the matches in substrate order. Keep a match while fewer than `rows` are kept and its type (the ID's type
   segment; an empty segment counts as its own type) has fewer than `share` kept. Skip the rest.
2. If fewer than `rows` were kept, append skipped matches in substrate order until `rows` are kept. This only
   happens once the first pass ran out of matches, and row 25 can then give a type its 13th row while another
   type still has skipped hits: rank settles the odd row.
3. Return the kept matches in substrate order (indices are increasing after step 1, and step 2 is merged back by
   index).

`deriveMatches` and `deriveVectorMatches` call it in place of the plain cut. `total_matches` is still
`max(text.Matched, len(fetched))`. `truncated` is still `text.Truncated || len(shown) < total`.

Why 12: two types get equal first-pass room, and the highest-ranked skipped match takes the odd row. Even per-type
splits would demote a strong second commit below a weak match of another type. The number is a constant, not a
setting.

### D3. Substrate fields pass through unchanged

`answer` counts the fetched list and community groups count members among it. The gateway does not restate them
(spec: substrate values preserved, never restated); the tool description tells callers they describe the fetched
set, which can exceed the displayed list. The gateway's own `matches`, `total_matches` and `truncated`
remain consistent with each other.

## Risks / Trade-offs

- **The answer may rank past 100.** Then the share cannot surface it. The evidence says this is unlikely for OR03:
  "cloning" is rare in the corpus, so its IDF dominates, and the commits shown matched mostly the common words.
  The stack measurement (tasks § 3) confirms it. If it ranks past 100, the change stops at that finding and goes
  back to the owner.
- **Reply size and latency.** The substrate reply holds up to 100 entities, not 25. Measured on the stack: the
  reply's bytes and the call's wall time for OR03 and two other graph_search questions, before and after.
- **A commit question loses commit rows.** It does not: when other types matched weakly, the commit rows past 12
  give way, but when only commits match, all 25 rows are commits. A mixed query keeps the top 12 commits.
- **Rows out of relevance order across types.** The shown rows keep substrate order. A shown dependency can have a
  lower relevance than a skipped commit, and `truncated` already says rows were left out. The tool description
  states the selection rule, and that the answer text and community counts describe the fetched set, which can
  exceed the displayed list.

## Migration

None: no ID, payload or stored-state change. A deployed gateway picks it up on upgrade.
