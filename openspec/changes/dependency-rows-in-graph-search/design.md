# Design: dependency rows in graph_search

## Context

- `processor/mcp-gateway/query_tools.go` `graphSearch` asks `graph.query.searchGraph` for 100 matches;
  `graph_matches.go` `fillByType` shows 25, at most 12 per type in the first pass (#809). R05 has no dependency among
  the 25, so none was in the fetched 100 with a free first-pass slot.
- A dependency's word-index text: `graphTextSuffixes()` (`cmd/semsource/run.go:830`) selects `.title`, `.name` and
  others. `source.config.dependency-name` ends in `-name`, so only `dc.terms.title`, the module path, is text
  (`handler/cfgfile/entities.go`, each dependency's `triples()`).
- SemEngine v0.1.0-beta.1 `graph/lexical/index.go` `Search` matches whole tokens; `tokens.go` splits on punctuation
  and case. `semengine` is one token. This is the documented contract, so there is no upstream defect to file.
- At tier 1 the merged score sums `1/(60+place)` over two lists (`processor/graph-query/merge.go`), so an entity in
  the word list alone loses to most entities in both. Better text alone could not be relied on there.
- `graph.query.prefix` takes an ID pattern and returns whole entities, paged; `graph/prefixlist.All` pages it.
- `scripts/scorecard/grade.sh` `answer_content` reads `matches[].label` and `.properties` for graph_search.
- A removed dependency keeps its facts and gains `entity.lifecycle.stale` (`processor/supersession/lifecycle.go`).

### Offline evidence

The real config, doc and code handlers over the three pinned trees, `entitytext`, and SemEngine's own word index:
48,386 entities, no commits. For R05 it gives the live Tier 0 top six in the same order. Dependencies shown:

| Question | Today | Text on each manifest | Text on each dependency | This change |
| --- | --- | --- | --- | --- |
| R05 | none | none | none | 4, both answers |
| version of semengine each repository uses | none | 1 manifest, not the answer | semengine at rank 37 | 1, the answer |
| version of nats.go semteams depends on | none | semteams' manifest | nats.go first, 12 rows | 11, the 3 nats.go rows first |
| who depends on testify | 3 | the same 3 | the same 3 | the same 3 |
| version of svelte the ui uses | none | 2 manifests | svelte first, 12 rows | 12 of 19, both svelte rows in the first 4 |
| who still depends on semstreams | none | none | none | 1, the answer |
| is prometheus client_golang the same everywhere | 3, and 3 others | plus 2 manifests | 3, and 6 others | the same 3, and up to 12 others |
| which dependency versions semsource requires | none | 2 manifests | 25, npm mostly | none |
| how readiness gating works; R06 | none | none | none | none, not a dependency question |

The last column comes from a prototype of D2 and D3 over the config handler's real entities and IDs, not from the
gateway. In the client_golang question, "golang" also matches every `golang.org` module: 42 dependencies in all.

**Does the 12-row cap hide a named package?** Each of the corpus's 179 dependency names was asked for as "what version
of X does each repository require", X being its last path segment, then its full name. A name counts as hidden when any
repository's row for it falls past row 12:

| Order of the matching rows | Hidden, asked by last segment | Hidden, asked by full name |
| --- | --- | --- |
| entity ID only | 11 | 37 |
| whole-word matches first | 6 | 32 |
| full name in the question first | 7 | 0 |
| last path segment in the question first (D3) | 0 | 0 |

Under ID order alone, semteams' `svelte` row is 17th of 19, and `golang.org/x/sync` asked by full path loses two of its
three repositories. The nats.go questions fit today with 11 rows, one under the cap. Six names never match by last
segment (`d3`, `@eslint/js`, `x/mod` and three like them): too short, or a word D2 sets aside.

## Goals / Non-Goals

Goals: prose questions naming a dependency, fully or by the start of a word, get its version per repository, at both
tiers; no other question changes. Non-goals: ranking changes, a dependency inventory, new tool surface.

## Decisions

### D1. The gateway adds rows; it does not re-rank

1. **Add rows (recommended).** One extra listing, only on these questions. Works the same at both tiers.
2. Summary text on manifests or dependencies. Needs a reseed, changes word statistics for every question, and
   misses R05 (table above).
3. A new `dependencies` tool. Costs every session tool-list bytes, and an agent asking in prose may not pick it.

Added rows carry no `relevance`, so they cannot be read as substrate ranks. `total_matches` and `truncated` keep
describing the ranked list. A new `dependency_matches` block holds `words`, `matched`, `shown` and, on failure,
`error`. A dependency already among the ranked rows is not repeated.

Adopter seam: a caller that ignores the new block sees up to 37 rows where it saw 25, and only on these questions.

### D2. When it applies

The question holds, as a word: version(s), dependency, dependencies, depend(s), require(s) or required. Other words
of three letters or more are the names to look for, minus a short fixed list of question words and packaging words
(which, does, each, repository, module, package, framework, ...). No name words means no listing. "module" and
"package" are not triggers: they are ordinary code words.

### D3. Which rows, in what order

Entities carrying the stale marker are dropped. Every other dependency whose name has a token starting with any name
word is kept; no match competes with another. `matched` counts these distinct entities. IDs already among the ranked
rows are then skipped, up to 12 of the rest are appended, and `shown` counts those.

Order: dependencies the question spells out, then the others, each group in entity ID order. A dependency is spelled out
when the words of its name's last segment (after the last `/` or `:`, ignoring a major-version suffix such as `/v2`)
stand together in the question. This is the only ordering rule beyond the ID, and the table above is why it is needed:
the two simpler rules still hide named packages. It reads the question's text only and gives no score.

Asked for react and react-dom together, both are listed. A name declared in more than 12 repositories is still cut at
12; `matched` and `shown` say so.

### D4. The read

`graph.query.prefix` with pattern `*.*.*.config.dependency.*`, capped at 5,000 entities. It runs only after the ranked
search succeeds, on what remains of one `request_timeout_ms` measured from the start of the call, so the call's limit
does not grow. A timeout, another failure or the cap never fails the call: the ranked rows are returned and
`dependency_matches.error` says the list is missing or partial. Running both at once is revisited only if the latency
measured in task 3 calls for it.

## Risks / Trade-offs

- **Bytes.** About 0.4 KB per row (estimate), at most 12 rows. The OSH band's two dependency questions grow; the sem*
  inventory has no graph_search step. Measured in task 3.
- **Latency.** The listing reads every dependency entity: 333 here, more on Maven or Gradle repositories. Not measured
  yet. If it adds over 500 ms, the scorecard's own limit, the change returns to the owner.
- **Noise.** "where is the version string set at build time" gains `golang.org/x/time`, and a common word such as
  "golang" fills the 12 rows. The rows are true, labelled and after the ranked ones.
- **Tool-list budget.** 11,027 of 11,264 bytes are used, so the description grows by under 237.

## Migration Plan

None. No stored data changes; a gateway picks it up on upgrade.

## Open Questions

None beyond the proposal's decisions, each with its recommended option.
