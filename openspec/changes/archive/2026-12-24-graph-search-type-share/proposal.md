# graph_search: one entity type no longer fills the whole match list

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:6ea3348f03b6

Track: design (adds a Requirement to `graphrag-access`). No tool parameter, setting or entity ID changes.

## Why

#809: on osh-core with its 4,235 commits, `graph_search "cloning library gradle dependency version"` returns 25
commits ("Updated cloning library", "Upgrade to latest Gradle version", ...) and not the dependency
`io.github.kostaskougios:cloning` 1.10.3 (`lib-ogc/swe-common-core/build.gradle:10`). Tier 0 ranks by field-weighted
BM25, and a commit message that says "cloning library" outscores a dependency whose text says "cloning" once. The
gateway asks the substrate for exactly 25 matches (`query_tools.go:267`), so nothing past rank 25 can be shown, and
the tool takes only `query`. Question OR03 is missed. At Tier 1 the dependency ranks 10th, so the result exists and
only the page hides it. The ruling places this as a bug in the hidden result. It leaves type filters, paging and
per-type quotas open.

## What Changes

- The gateway asks `graph.query.searchGraph` for its maximum, 100 matches (`graph.MaxSimilarityLimit`), instead of
  25. The substrate still ranks and fits the reply to the NATS payload limit itself.
- The 25-row page: "Select up to 25 matches in rank order, initially taking up to 12 per type. Fill remaining slots with the highest-ranked skipped matches regardless of type. Show the selected matches in original rank order." A type is the ID's type segment (`commit`, `function`, `dependency`, ...). Shown rows
  keep the substrate's relevance scores, so the caller can still see where each match ranked.
- The same fill applies to the Tier 1 merged list and to the embedding-only reply.
- `total_matches` and `truncated` keep their meaning: the substrate's count, and whether anything was left out.
- The tool description states the selection rule in those words, and says that the answer text and community
  counts describe the fetched set, which can exceed the displayed list.
- On the mini, after the owner allows the stack: OR03 regraded at Tier 0 over osh-core with history, and the
  scorecard's graph_search questions rerun to show nothing else moved down.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A per-type share of the page, not a type filter or paging (recommended).** Nothing new to learn or pass: an
  ordinary question that names a dependency finds it among the commits. Alternative: a `type` parameter and an
  `offset`, which only help a caller that already suspects the answer is hidden and knows the type's name. That is
  new tool surface, and the issue's ruling does not require it.
- **The first pass takes up to 12 per type (recommended).** Two types get equal first-pass room and rank settles
  the odd row; on OR03 the dependency gets a row whatever the commits do.
  A query that only commits match still shows 25 commits. Alternative: an even split per type, which could push a
  strong second commit below a weak config row.
- **The substrate's answer text stays as it came (recommended).** It counts the fetched matches ("Showing the first
  100"), not the 25 rows. The gateway's `total_matches`, `truncated` and `matches` remain correct and consistent.
  Alternative: rewrite it in the gateway, which breaks the rule that substrate values pass unchanged.
- **Community summaries describe the fetched list (recommended).** With clustering on, a group's `matches` counts
  its members among the 100, not only among the 25 rows shown. Filtering groups by the rows shown would need group
  membership for each match, which the reply does not carry.

## Not in this change

The `code_search` C03 rank drift that the issue also saw (weak evidence, and not covered by the ruling). Paging. A
type filter.
