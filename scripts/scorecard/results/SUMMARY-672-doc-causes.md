# Why the inventory's doc step misses D2, D3 and D6 (#672)

The question: why does the inventory's doc step miss ADR-0001's consumer impact (D2), ADR-0013's consumer-contracts table
(D3) and ADR-0003's 2026-11-26 amendment (D6)? The doc step is
`doc_context {"query": "which ADRs and specs govern the semsource manifest payload and its broadcast"}`, at the default
size. The key is [`rel-v1/inventory-key.md`](rel-v1/inventory-key.md). The live answers are
[`rel-v1-beta17-inventory.json`](rel-v1-beta17-inventory.json) (Tier 0) and
[`rel-v1-beta17-tier1-inventory.json`](rel-v1-beta17-tier1-inventory.json) (Tier 1, #667).

**The short answer: it isn't the splitter, and it isn't dilution. On beta.17's doc corpus, which the saved answers
came from, each of the three passages is in the top 20 for a question that names its own fact. For this broad question
the word ranking puts them at 24, 26 and 37. `doc_context` returns 20 nodes by default. The engine seeds up to 40
(`resolveLimit`), so all three would be seeded and then cut by the node budget. That seeding is inferred from the
probe: the saved answers show only the final nodes, not the seeds. D2 had a second, separate cause: the key named a section that no SemSource passage is called, so D2 could
not have been credited even if it had been returned.**

## How the ranks were measured

No stack was started. [`handler/doc/inventory_rank_probe_test.go`](../../../handler/doc/inventory_rank_probe_test.go)
runs only when `PROBE672_CORPUS` is set. It ingests the three pinned trees' documents with this repository's doc
handler, then builds each entity's text the way graph-lexical does: `entitytext` name and body, SemSource's
`graphTextSuffixes`, and the 16000-character cap. It indexes that text in SemEngine's own `graph/lexical` BM25 index,
at the go.mod pin. The corpus was a docs-only sparse checkout of the `corpus-rel.sh` pins (`*.md`, `*.mdx`, `*.adoc`,
`*.txt`). By default the probe drops every entity under each repository's root `openspec/` tree. That reproduces
beta.17's doc scope: #640 (fa1bbb8) indexed `openspec/specs` after the saved answers were taken. The result is 6,300
doc entities. Config entities are left out. `PROBE672_OPENSPEC=1` keeps the `openspec/specs` passages instead (9,172
entities); see "After #640" below.

How far to trust it: the probe's top 20 shares 17 passages with the live Tier 0 answer's 20. The order differs a
little, because live ranking applies fusion's rank signals after seeding. Its ranks are evidence, but the stack still
has the final word.

```sh
PROBE672_CORPUS=<corpus-root> PROBE672_WATCH='<title or body needle>,...' [PROBE672_QUERY='<question>'] \
  [PROBE672_OPENSPEC=1] go test ./handler/doc/ -run TestInventoryRankProbe -v -count=1
```

## Ranks, per entry (beta.17's doc corpus)

| Entry | Passage (heading path) | Word rank, inventory question | Word rank, a question naming its fact | Tier 1 (#667) |
|---|---|---|---|---|
| D2 | ADR-0001 § Consequences (lines 44–55; the two `###` subsections stay in this passage) | 24 | 2: "does /ws still export raw manifest payloads" | not returned |
| D3 | ADR-0013 § Consumer contracts: v1.0.0-beta.9 → the first SemEngine tag | 26 | 15: "does /ws still export raw manifest payloads" | **found, rank 3** |
| D6 | ADR-0003 § Consequences § What is out of scope for v1 | 37 | 6: "is the manifest republished when a source is added or removed" | not returned |

The 23 passages above them mention the manifest, payloads or broadcasts more densely. Examples: semengine's architect
contract § Extraction slices, ADR-0003 § References, the beta.12 roadmap and adoption note, and `AGENTS.md`
§ Architecture. Those are right to rank high for this question's words. D2 and D3 name the manifest once, as one word
in the list `` (`entity`, `manifest`, `status`, `predicates`) ``. D6's amendment says "manifest" three times. It uses
none of the question's other content words ("ADRs", "specs", "govern", "payload", "broadcast"), and it sits in a long
section of unrelated bullets.

## Cause and outcome, per entry

These outcomes hold for beta.17's doc corpus, the one the saved answers and the key were graded on.

- **D2: out of reach of one default-size query.** It ranks 24 by words, behind 23 denser passages, and Tier 1 does not
  return it. It is reachable with `limit` of at least about 24, or with a second question about the `/ws` export
  (rank 2). The key's error is fixed here. D2's section was "Negative / Consumer Impact", but no passage carries that
  heading, because the splitter keeps that subsection and "Positive" (two bullets each) in their parent's
  "Consequences" passage. The key's own rule is "section as a passage heading path names it". D2 now also names
  `(Amended from Raw GRAPH Stream) § Consequences`, and grading still has to match ADR-0001's repository and path.
  Regrading every saved rel-v1 inventory result (rel-v1, beta.16, beta.17, beta.17 Tier 1 gate and settled) gives
  byte-identical grades, because no saved answer holds that passage. `test-matcher.sh` checks that the Consequences
  passage earns D2 and that ADR-0001 § Related Files does not. Under the old key the first check fails.
- **D3: needs Tier 1.** It ranks 26 by words. #667's Tier 1 run returns it at rank 3 of the merged answer
  ([`SUMMARY-beta17-tier1-rel.md`](SUMMARY-beta17-tier1-rel.md)).
- **D6: out of reach of one default-size query.** It ranks 37 by words, and Tier 1 does not return it. It is reachable
  with `limit` of at least about 37 (close to the 40-seed edge, so that margin is thin), or with a second question about
  the manifest on add and remove (rank 6). On the post-#640 corpus it falls outside the seed window (below).

No product change is made. The ranking is BM25 doing what it should: putting passages that mention the manifest in
passing behind passages about the manifest. A splitter or ranking rule that lifted D2 and D6 for this question would be
tuned to one question, and would push down the passages other questions need. Because no product code changed, the
dogfood doc band cannot have moved.

## After #640 (observation)

#640 (fa1bbb8) made the doc handler index `openspec/specs` (`handler/doc/handler.go`, `isDefaultExcludedDocDir`).
With `PROBE672_OPENSPEC=1` the same probe gives:

| Entry | Word rank, inventory question | Word rank, a question naming its fact |
|---|---|---|
| D2 | 28 | 2 |
| D3 | 30 | 18 |
| D6 | 48 | 17 |

D2 and D3 stay inside the 40-seed window. D6 at 48 falls outside it, so on this corpus a larger `limit` alone cannot
return D6 from one query: the response limit cannot recover a passage that was never seeded. This bears on the #709
design read, which proposes that the inventory ask for 40 headings. These ranks are an observation only: the cause
record and the key above are scoped to beta.17's corpus.

## What was not checked

- No live run at `limit: 40`. The prediction that one such query at Tier 0 on beta.17's corpus returns D2, D3 and D6
  comes from the probe alone, and D6's 37 is close to the edge. Live seed membership is inferred, not observed.
- Tier 1 ranks of D2 and D6 on the vector list. That needs an embedder, which this probe does not run.
- D1 and D5, the two spec Requirements, which #672 does not ask about.
