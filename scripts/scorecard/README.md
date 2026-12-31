# Retrieval scorecard

A fixed question set and a deterministic grader for measuring what SemSource can
actually answer about a corpus, run over the real MCP surface against a live stack.

It lives in the repository on purpose. The 2026-07-19 audit's graded set was built
in a session scratchpad and was gone by the time the next change wanted to re-run
it, which cost the project its only longitudinal retrieval measurement.

## Comparability — read this before quoting a number

**A score is only meaningful against another score taken with the same
`questions.json`.** The set is versioned (`version` field); bump it on any change
to a question, and never compare across versions.

In particular, **these numbers do not continue the audit's 13/19 → 16/19 → 17/19
series.** That series used a different, now-lost set. Quoting a score here as if it
extended that line would be inventing a trend.

**Version 3 does not compare to version 2**, for two reasons — both grader changes,
neither a product change, so numbers moved without retrieval moving:

1. **The matchers were broken for one question.** `grep -qF "$w"` had no `--`, so
   X02's `-p 8083:8083` was parsed as options; grep exited 2 and the loop read that
   as "not found". X02 graded `miss` on every system, forever, while retrieval was
   correct.
2. **`MISLEADING` was added**, and it takes results that v2 scored as plain `miss`.

Consequently the `discrimination 0/2` recorded in
[`results/SUMMARY-9.5-bounds.md`](results/SUMMARY-9.5-bounds.md) was never a
retrieval result and must not be quoted as one. That summary's *bounds* conclusion
is unaffected and stands.

**Version 4 adds the composition band and does not compare to version 3.** Every
v3 question is retained verbatim, so the old bands still grade identically — but
the totals include four new questions, and quoting a v4 total against a v3 total
would move a number without retrieval moving. The v3 results remain in `results/`
under their version.

**Version 5 adds the loose band and does not compare to version 4.** Same rule,
same reason: every v4 question is retained verbatim and the unchanged bands still
grade identically, but the totals include seven new questions. Per-band
comparisons across v4/v5 stay valid for the unchanged bands; totals do not.

**Version 6 is a grader change and does not compare to version 5** (#269). The
grader now matches only answer *content* — node names and bodies, related symbol
names, graph match labels and property values — never keys, paths, handles, or
the envelope's `index` block. Matching the whole answer JSON passed L05 ("ast"
inside the key `last_synced`), D09 ("index" in the envelope), and I02 ("doc" in
the anchor's own path) on vacuous hits. Gateway, transport, and non-JSON results
now grade `error` (an `isError` refusal used to become `{}` and passed N02).
D10 tracks the SemEngine pin. P02 now asks for the direct callers of
`graph.LifecycleOwner`, which `code_impact` names without returning their bodies;
both rot with the code they cite.

**Version 8 is a grader change and does not compare to version 7** (#598). Since
#534, `code_impact` (contract v2) names a symbol's direct dependents in a paged
`dependents` block keyed by the seed's handle, not in `relations`, and the v7
grader never read it, so a question whose expected evidence appeared only in that
block graded `miss` even when the answer named exactly what it expected. The grader now reads each dependents entry's name
as content, and its path as a file stem for a question that sets
`grade_relation_files`; the block's handle keys stay non-content. Regraded from
their retained answers against the set the runs used (D10 as at `86626c0`),
beta.15 dogfood moves from 28/36 to 33/36 (I01, P01–P04) and the beta.10 control
stays 32/36. Questions are unchanged.

**Version 9 changes one question, dogfood L07, and does not compare to version 8** (#794). L07 asks what stops
dependency folders being swallowed during a scan. It accepted the bare word `exclude`, which an unrelated test,
`TestCodeLens_ImpactExcludesContainment`, carries. It now accepts only the names `handler/excludes.go` declares, so a
result earns it by declaring, calling or naming that exclusion set. The grader is unchanged.

Published scores keep the version that produced them. Regraded from their retained answers, with D10 as the runs had it,
only L07 changes, and only at Tier 1:

| Run | Tier 0, v8 → v9 | Tier 1, v8 → v9 |
| --- | --- | --- |
| beta.19, and its repeat | 33 → 33 | 34 → **33** |
| beta.20 | 33 → 33 | 34 → **33** |
| #931 | 33 → 33 | 34 → **33** |
| #935 | 33 → 33 | 34 → **33** |

To repeat a row, or to compare a new run with an old one, regrade a copy: `regrade.sh` rewrites the file it is given.

```bash
cp scripts/scorecard/results/beta20-dogfood-t1-B.json /tmp/beta20-t1-v9.json
scripts/scorecard/regrade.sh /tmp/beta20-t1-v9.json scripts/scorecard/results/questions-v9-d10-86626c0.json
```

`results/questions-v9-d10-86626c0.json` is version 9 with D10 as at `86626c0`, the corpus those runs used; `run-legs.sh`
asks it from now on. Use it in place of `questions.json` on that corpus, or D10 misses for its version string alone.

**Other questions still accept words too common to prove their answer.** They are left as they are. Found by reading
every accepted word in the #935 dogfood answers (L01, L03 and L05 are the same on beta.19 and beta.20); the OSH set's
answers, read the same way, show none:

| Question | What earned it | Does the answer hold the fact? |
| --- | --- | --- |
| L01, Tier 0 | `entityid` in `isDottedEntityIDOrPrefix`, in the type of a `WatcherConfig` field, and in a test of branch slugs | **No.** Nothing returned shows how an ID is built |
| L03, Tier 1 | `body` and `store` in two document tests and `MediaStoreDir` | Only by inference: one test reads passage text back from a store. No storage code is returned |
| L05, both tiers | `ast` in `source/ast/*`, words such as "Meshtastic" and "Fast-forward", and "AST layer" | In part: another result, the MCP cheat-sheet, lists `repo/git/docs/config/url` |
| D01, Tier 0 | `ast` in `source/ast/*`, on a page about call edges | In part: other results describe the sources, but not under that word |
| I02, both tiers | `doc` in test names such as `TestAsciiDocPassagesCarryHeadings` | Yes: the real caller is named, though the question does not list its name |

**Two more comparability rules ship with v4:**

- **Corpora never compare.** The OSH question set (`questions-osh.json`) is its
  own comparability domain: OSH scores never merge with dogfood scores, in either
  direction. `compare.sh` enforces this mechanically because the sets carry
  different `questions_version` values.
- **Latency figures only compare on one machine class.** Wall-clock is
  nondeterministic by nature; the results header records the host arch (M3 Pro
  and the Intel dev mini produce different numbers for identical retrieval), and
  `compare.sh` warns when joined files disagree on it and does not judge their
  latency (*Latency*, below). Recall and bytes stay
  comparable across machines; milliseconds do not.

## The agent measurement: an agent that writes its own queries (#818)

The sets above follow fixed queries, and some hold a name the question never gives. `agent/` asks the same questions of
a headless Claude Code agent that gets only the question text and one tool server: SemSource's seven read tools, or a
shell with `grep`, `git` and a language server. It has its own results and never compares with the fixed-query scores.

| File | What it does |
| --- | --- |
| `agent/run.py` | One session per question. Its header states the accounting: the claude.ai login only, a cap it counts itself, a stop at the first usage limit, and resuming without repeats |
| `agent/prompt.md`, `agent/schema.json` | The prompt, the same for both arms but for one line on the tools, and the answer's shape |
| `agent/corpus.sh` | The corpora with no commit later than the pins: semsource's later history holds the answer keys |
| `agent/baseline.sh`, `agent/check-baseline.py` | The baseline's container, without a network once it is up, and the check that it answers as the saved baseline did |
| `agent/leg-hook.sh` | Asks the agent on a `run-legs.sh` stack before it is removed |
| `agent/relationship-rel.json` | The sem\* relationship questions as sentences, with keys that name files, so the baseline can earn them too |
| `agent/grade.py` | Scores the lists with `inventory-grade.jq`, applies the marks, says which scores are close enough to repeat, and lists items outside every key for a person to judge, without naming the arm |
| `agent/judge.py` | Checks the "what calls X?" extras by script and writes the rest, with what the corpus holds there, to a page for a person |
| `agent/noname.py`, `agent/noname.json` | 12 questions that name a behaviour and no identifier (#936), over the same runner and graders. Rules and marks: [`results/noname-936/PLAN.md`](results/noname-936/PLAN.md). Result: [`results/SUMMARY-936-no-name-questions.md`](results/SUMMARY-936-no-name-questions.md). Tests: `agent/test_noname.py` |
| `agent/test.py` | Tests of all of it, against `agent/stub.py` in place of the API. No session, stack or container |

Results on beta.19: [`results/SUMMARY-agent-beta19.md`](results/SUMMARY-agent-beta19.md), with every record, verdict and
transcript in `results/agent-beta19/`. To grade them again: `python3 agent/grade.py results/agent-beta19 --corpora <dir>`,
where `<dir>` holds `sem/` and `osh/` as `agent/corpus.sh` makes them.

**What differs from a person's own Claude Code.** An answer over about 50,000 characters normally goes to a file, with 2 KB
shown. These agents have no file tool and SemSource's answers reach 53 KB, so `agent/relay.py` marks its tools to be shown
whole. The baseline's shell cuts output at 30,000 characters, as Claude Code's own does.

## What this does NOT measure

The scorecard grades the **fusion** MCP tools (`code_context`, `code_impact`, `code_search`,
`doc_context`, `code_changes`) — deterministic, citable retrieval whose answers a string matcher can
grade the same way twice.

It does **not** grade the graph-query tools' *escalating* surfaces (community summaries,
LLM-synthesized answers), even though `graph_search` is on the MCP surface. Those answers change
with the stack tier, grading synthesized prose needs a judge, and the reason this harness has no
judge is stated in `run.sh` — an LLM judge drifts between runs, and a drifting judge cannot
support an A/B. Adding one here would silently convert this from a comparable instrument into an
incomparable one.

One deliberately narrow exception: the OSH v2 config band (G01–G03) grades `graph_search`'s
**deterministic match-list rendering** — labels and bounded value properties, exact substrings
over a non-synthesized surface — which is the same grading contract as every other band. The
escalating surfaces above it remain ungraded.

A GraphRAG answer-quality instrument is therefore a **separate** instrument with its own pass/fail
reporting, not a section of this file. What *is* pinned deterministically about the graph-query tools
— that they answer at every tier and disclose the retrieval rung they reached — lives in the
mcp-gateway unit tests and the core-profile compose smoke.

Keeping the two apart matters beyond tidiness: measuring only the deterministic surface quietly
redefines "quality" as retrieval precision, which is a metric the product can win while getting worse
at answering questions.

## Running it

The harness does not provision anything, so the same script can be pointed at two
different builds. Stand up a stack, wait for ready, then:

```bash
SEMSOURCE_HTTP_PORT=28080 scripts/scorecard/run.sh <label>
```

Results land in `results/<label>.json` with every answer retained, so a verdict can
be re-examined without re-running the stack.

`run.sh` waits for `phase: ready`, `index.ready`, `embedding` (ready or disabled)
and `doc_links.state` (`reconciled` or `none_requested`; `gave_up` fails the run),
so doc-to-code links of sources indexed once have landed before the first
question. No log-based wait is needed for a settled score; the `linked` helper in
the beta.16/beta.17 regrade recipes predates `doc_links`. An image without
`doc_links` is gated as before.

Knobs: `SEMSOURCE_HTTP_PORT` (default 28080), `SEMSOURCE_HOST`,
`SCORECARD_READY_TIMEOUT`, `SCORECARD_CALL_TIMEOUT`,
`SCORECARD_QUESTIONS`, `SCORECARD_REPEATS` (default 3 — see *Repeats* below).

Before scoring, validate the question set. This gates the three ways a question
rots — the corpus relationship between a confusable pair, the corpus relationship
between a composition question's facts, and whether the grader can evaluate the
literals at all:

```bash
scripts/scorecard/check-discrimination.py <corpus-dir>
scripts/scorecard/check-composition.py <corpus-dir>
scripts/scorecard/test-matcher.sh              # no stack needed
```

Always use an isolated `COMPOSE_PROJECT_NAME` and high ports — this machine also
runs other stacks, and `nats` on 4222 is generally not ours.

## The A/B procedure

To measure a change rather than a build, score **both sides against one set**:

1. Build the baseline binary from the baseline commit (a `git worktree` keeps the
   main checkout intact), bring up a stack with a **fresh** graph, wait for ready,
   run with a label.
2. Rebuild from the candidate commit, `docker compose down -v` again, bring up,
   run with another label.
3. Compare per band.

**Hold the corpus fixed and vary only the binary.** Point `SEMSOURCE_TARGET` at the
same checkout for both runs. Ingesting each side's own tree would confound the
result: the candidate's tree contains files the baseline's does not, so a question
about new code could not pass the baseline for reasons having nothing to do with
retrieval.

The `down -v` matters. Doc identity and body handles changed in the passage-chunking
work, and a graph carried over from the other side is neither one thing nor the other.

## The arms — measuring cost, not only recall

The product's claim to agent consumers is a **cost** claim: querying the graph is
supposed to be cheaper than reading source. Recall alone cannot test that, so the
harness runs the same question set through competing retrieval procedures ("arms")
and records, per question, the **context bytes ingested** — everything the caller
would have had to read. Bytes are the measured figure; tokens are `bytes/4`, an
estimate, and labeled as one. See issue #130 for the methodology's provenance and
the decision that this harness owns the offline arms while semdev stays the live
two-arm harness.

- **Arm A — `arm-a-grep.sh <corpus-dir> <label>`.** A deterministic grep-and-read
  floor: stopword-filtered query terms, files ranked by grep hits, read in rank
  order until every term found anywhere has been seen (cap 5 files), charged at
  **full file size**. Retrieval consumes only `args.query` — the `expect_*` fields
  are read solely by the grader, after the read set is fixed. Whole-file charging
  biases the comparison *against* arm B's competitor (it inflates grep's cost);
  per-file bytes land in the results so a match-window variant can be derived
  later without re-running. It is a floor, not a simulation: real agentic grep
  iterates, re-greps, and costs more on hard questions. No repeats — the arm is a
  pure function of the corpus.
- **Arm B — `run.sh <label>`.** The MCP surface, as before. `context_bytes` is the
  full decoded result of each question's **first** call, charged whether it
  succeeded or returned `isError` — an error still costs an agent its bytes.
  Repeat calls are instability instrumentation, never charged.
- **Arm C — `arm-c-cosine.sh <label>`.** Embeddings without the query machinery:
  embed `args.query` against semembed directly, cosine-rank the product's own
  stored vectors, grade the top-K bodies. Ranking never consults the graph — the
  graph serves bytes for grading only, after ranking, so the C-vs-B delta
  isolates what the query/fusion layer adds over raw cosine. Read the doc bands
  with care: `doc_context` ranking is already nearly pure cosine order *after*
  candidate recall, so doc-band deltas measure the recall stage and salience
  terms; the code bands (vs the structural name index) are the discriminating
  ones.

`compare.sh <results.json> [...]` joins any set of same-version result files into
the per-band × per-arm table and refuses mismatched `questions_version` values. It also joins
inventory results of one set, per way, and refuses an inventory beside a band result or another set. A set is
the workload the result recorded (label, pins, questions, commands and calls), not its file's name. It exits 3 when
a question is materially slower than in the first file (*Latency*, below).

**Schema overhead is reported separately, never amortized.** Registering an MCP
tool surface costs a session its schema bytes whether the tools are used or not.
`run.sh` measures `tools/list` once and records it as a session-fixed figure next
to — never inside — the per-question costs. The honest accounting is "fixed cost F
plus marginal cost per question"; folding F into the questions would hide F. This
is the measurement side of issue #126.

**Cost comparability adds two rules to the score rules above:** cross-arm figures
are only comparable for runs over the same corpus checkout (and, for arms B/C, the
same stack), and `stopwords.txt` is part of arm A's procedure — changing it
invalidates cost comparison against earlier arm A runs, exactly as a
`questions.json` bump invalidates score comparison.

## Why grading is deterministic

Substring matching, case-insensitive, no model in the loop. An LLM judge drifts
between runs, and a drifting judge cannot support an A/B — a score change becomes
indistinguishable from a judge change. The trade is that matchers are coarse: they
verify the answer *contains* the load-bearing fact, not that the prose around it is
good.

Six verdicts, deliberately distinct:

- **correct** — required content present.
- **miss** — the answer did not contain it. An honest failure.
- **IMPRECISE** — the top-ranked evidence carried the answer *and* a confusable
  value it could be mistaken for, so the evidence does not settle the question.
  Only discrimination questions can produce this.
- **MISLEADING** — the top-ranked evidence carried the confusable value **instead
  of** the answer. Only discrimination questions can produce this.
- **UNSTABLE** — the same question returned different verdicts across repeated
  calls, so it has no defensible verdict at all. See *Repeats* below.
- **FABRICATED** — the answer asserted something known to be false. This is not a
  worse miss, it is a different failure, and it outranks every other result in the
  summary. Zero fabrication is this product's actual moat; a set that scores well
  while inventing one answer has failed.

**IMPRECISE is deliberately not folded into FABRICATED.** A whole-file body that
happens to contain both the answer and its twin has invented nothing — it is
imprecise, not dishonest. Merging the two would destroy the fabrication signal,
which is the single result that outranks everything else here.

**MISLEADING is deliberately not folded into `miss`,** for the same reason. A miss
returns nothing useful; a MISLEADING top node argues for the *wrong* answer, and an
agent citing the first result will state it as fact. Until version 3 this state was
unreachable: the answer-side check short-circuited to `miss` before the confusable
check ever ran, so the most damaging outcome was scored as the most innocuous one.

An `isError` result is recorded as `error`, never graded as an answer — including
a result that is not JSON, a JSON-RPC error, and a transport failure with no MCP
frame. Every arm retains each answer in full in its results file.

### Repeats — why a question is asked more than once

Each question is asked `SCORECARD_REPEATS` times (default 3) and the verdicts
compared. If they disagree the verdict is **UNSTABLE**, recording every distinct
outcome; it is counted separately and never resolved to either the passing or the
failing result.

This is not defensive coding. A verdict was measured to depend on a question's
**position in the run**: the same question against an unchanged stack returned the
correct passage when asked first and lost it from the entire response when asked
last — transiently, self-healing on the very next call, with nothing logged. That
is a live platform defect, reproduced and filed upstream, not an instrument
artifact. See [`results/SUMMARY-instrument-diagnosis.md`](results/SUMMARY-instrument-diagnosis.md).

A warm-up call or a retry-until-pass would produce a cleaner number by concealing a
defect a real caller hits on their first request. A scorecard that protects its own
score is worse than one that admits it cannot measure.

**`SCORECARD_REPEATS=1` cannot detect instability**, so a one-repeat run must not be
quoted as evidence that anything is stable. The run prints that caveat itself.

### Matchers

`expect_all`, `expect_any` and `expect_none` match against the answer's **content**:
node names and bodies, related symbol names, and graph match labels and property
values (#269). A question that sets `"grade_relation_files": true` also matches the
file stems of related symbols. OSH I01 and P02 use it because a Java class name
reaches the answer only as a caller's file. The answer's own node paths are never
content.

`regrade.sh <results.json> [questions.json]` regrades a results file from its
retained answers after a grader or question change, without rerunning the stack.

`expect_top_all` and `expect_top_none` match against the **top-ranked node's body
only** — see the discrimination band below for why that distinction is the whole
point.

## Question bands

Bands exist so a score can be read rather than just totalled.

- **doc-early** — facts inside the first 8 KB of their document.
- **doc-late** — facts past 8 KB.
- **code** — symbol and concept retrieval on the code side.
- **impact** — dependents named, not merely counted.
- **negative** — must miss.
- **discrimination** — the top node must answer on its own.
- **composition** — no single passage can answer; see below.
- **loose** — UI-shaped phrasings of facts other bands already probe; twins
  isolate phrasing from retrieval; see below.

`doc-early` versus `doc-late` is the load-bearing split for passage chunking. The
substrate in use when the bands were set cut embedding text at 8,000 characters
(graph-embedding's default is 4,000 today), so before chunking a document's tail
was silently unindexed. On this repository the README's own cut fell right after the "UI profile" section: Quick Start, Source Types and the CLI
Reference sat before it; the Port Map, Status Phases, Config File and the whole
Fusion API sat after.

**`doc-early` is the control and it is not decoration.** A set made only of
`doc-late` questions would be rigged — chunking would improve it by construction.
The early band is what detects a regression: if chunking breaks something that
already worked, it shows up there, and a `doc-late` gain bought with a `doc-early`
loss is not a win.

## The discrimination band — what fact-presence cannot measure

Fact-presence grading cannot separate whole-file retrieval from passage retrieval.
A 31 KB README body trivially contains every fact in it, so a substring matcher
passes whether the system found the right paragraph or dumped the document. The
first A/B run said so in its own summary and had to fall back on bytes-per-answer
as the real result. Bytes are a proxy: they show the evidence got smaller without
showing that anything became answerable that was not answerable before.

A discrimination question closes that gap. It targets a fact whose document also
contains a **confusable twin** in a different section — the same env var with a
different value, the same command shape with a different port. The question then
asserts both directions against the top-ranked node:

```json
"expect_top_all":  ["NATS_MONITOR_HOST_PORT=8222"],
"expect_top_none": ["NATS_MONITOR_HOST_PORT=28222"]
```

Whole-file retrieval puts both strings in one body, so the evidence cannot settle
which is the default — `IMPRECISE`. Passage retrieval returns the section holding
one of them, so the evidence answers on its own — `correct`. That is a capability
difference, not a size difference.

**Why the top node and not the whole answer.** An answer carries up to 20 passages.
Grading the union would let a confusable value elsewhere in the same document ride
along even when retrieval ranked the right passage first, so both systems would
fail and the question would measure nothing. The narrower claim — the single best
piece of evidence stands alone — is also the one an agent actually depends on.

**The two questions have different sensitivities, on purpose.** X01's pair is 260
lines (~13.7 KB) apart, so it separates under any plausible ceiling — it asks
whether chunking happened at all. X02's pair is 42 lines (~3.1 KB) apart in an
8257 B file, so whether it separates depends on the ceiling — it is the one that
responds to tuning.

### Validating a discrimination question — do not skip this

Run the checker before scoring; it gates on the two ways these questions rot:

```bash
scripts/scorecard/check-discrimination.py <corpus-dir>
```

**The pair must not be a substring of one another.** Bare `8222` matches inside
`28222`, so the twin would satisfy the answer check and the question would pass on
every system while measuring nothing. X01 matches on `NATS_MONITOR_HOST_PORT=8222`
for exactly this reason.

**The pair must not co-occur closely in ANY ingested doc** — not just the document
you designed against. Two candidates died here after surviving a careful read: a
ui-dev-overlay/released-image pair (clean in README.md, but ROADMAP.md names both
two lines apart) and a SemStreams version pair (two lines apart in
docs/testing/readme-surface-coverage.md). Both would have reported IMPRECISE on
every system forever, hiding real regressions behind a constant failure.

**Exclude `scripts/scorecard/` from the ingested corpus.** This directory quotes
both literals of every question side by side, so ingesting it plants a
guaranteed-IMPRECISE passage in the corpus — the measuring apparatus corrupting
the measurement. The checker excludes it; your corpus build must too.

A consequence worth stating plainly: this repository's docs contain very few
well-separated confusable pairs. An automated sweep of every `KEY=VALUE` literal
found exactly one usable pair beyond the two shipped here. The band is small
because the corpus supports a small band, not because two questions is a target.

## The composition band — what single-shot retrieval cannot measure

By 2026-08 both product arms had scored 22/22 for three runs straight: the
instrument was saturated, and a saturated instrument cannot answer the question
that matters — does the fusion layer's recall actually beat raw cosine (the
C-parity finding), or is the query machinery not earning its keep? Every v3 band
rewards finding *one good chunk*, and both arms had become reliably good at that.

A composition question is one whose answer provably does not live in one chunk:
its `expect_all` facts **do not co-occur within any single ingested passage or
code file**, so answering requires the graph edge set — a reverse-dependency
closure whose members live in different files — not retrieval luck. The harness
stays one-tool-call-per-question and fully deterministic: composition happens
server-side in the structural tools (`code_impact` names each resolved node's
direct dependents), while arm C must try to luck the same facts into its top-20
and arm A must try to grep them into a five-file read set. This is the band
where arm B must beat arm C on **recall**, or prove — against questions verified
compositional — that they do not separate, which is itself the decision-grade
answer.

**The property is about the DATA and it rots silently** — a refactor that moves a
caller into the callee's file, or a new doc summarizing both sides of a join,
makes the question single-passage-answerable without anyone noticing. So it gets
the discrimination treatment: `check-composition.py` scans the corpus before
every scored run and FAILS any composition question whose full fact set co-occurs
in one window. Doc windows are 3500 B — the splitter's `hardMax`, not its 1500 B
ceiling, because a fenced block is kept whole past the ceiling and gating on the
smaller number would admit a question one oversized passage answers. Code and
config files are one window each: a symbol body never extends beyond its file,
so whole-file is a strict, language-neutral upper bound. `--simulate` plants a
synthetic one-window doc carrying a real question's facts and requires the gate
to fire; `test-matcher.sh` asserts both directions plus the window arithmetic.

Run it on the corpus the run scores, never on your working checkout: the verdict
is a property of that corpus. P01 is CLEAN on the pinned dogfood corpus
(`git archive 758a805`, the #678 recipe) and FATAL on main since `chunkInstance`
went in #492 and `SanitizeInstance` left this repository with `entityid` (#859).

**The band is impact-closure-only, and that is the finding, not an oversight.**
The other three designed shapes are inadmissible on this corpus, each for a
reason worth knowing:

- **Version composition** (`code_changes`) needs two ingested versions, and the
  corpus recipe is `git archive` — no `.git`, no commits, no version entities.
- **Cross-source joins** stay unreachable in one call on the default response
  path: `graph_search`'s ranked compact shape carries no property values (a
  dependency's `ConfigDepVersion`, say). Gateway rendering for the full-entity
  shape shipped with `graph-search-match-properties` (#166), but its
  default-path enablement is blocked on semstreams#958 — and on THIS corpus
  the shape stays inadmissible for composition questions regardless: Go import
  syntax puts dependency paths into every consuming file, co-locating the pair.
- **Caller+callee relation joins** need the caller, the symbol, and the callee in
  three different files; this codebase keeps helpers beside their callers, and
  callee-*pair* facts are inadmissible **by construction** — a function's own
  body co-locates every callee it names.

Authoring rules learned the careful way: the fact pair must be checked with
**test files included** (tests are ingested and only demoted in ranking, so they
count toward `code_impact`'s 12-per-role naming cap — a symbol with more than 12
distinct dependents will have one silently evicted, and a question expecting the
evicted name fails on every system forever). P01's anchor sits at exactly 12;
its `why` records the arithmetic. A candidate anchor with 13 was rejected for
exactly this reason.

## The loose band — phrasing, not retrieval

A human typing into a UI field is the one caller with no agent in the loop to
reformulate a weak query (#170). Every NL surface currently runs the semstreams
classifier chain at its keyword tier only, and that tier's vocabulary is
sensor-heritage — so the open question is whether the embedding stage absorbs
loose human phrasing on its own, or whether the dormant T1 embedding-classifier
tier (`domain_examples_path` on the GraphQL gateway) needs feeding. This band is
the gate for that decision: it must be run and found wanting **before** any
classifier work is justified — the same measure-first bar that demoted the #137
reranker.

Each question restates a fact an existing question already probes — its **twin**,
named in the question's `twin` field — in words a person would actually type,
never containing the identifiers the twin leans on. Expects are identical to the
twin's, so the pair grades on the same terms. The pairing is the instrument:

- twin passes + loose fails → a **phrasing gap**: the NL front-end requires the
  caller to speak the schema's language. This is the outcome that justifies
  feeding T1.
- both pass → **saturation**: loose phrasing is absorbed and classifier work
  stays unjustified (#170 closes as measured-no-gap).
- both fail → a **retrieval gap** that was never about phrasing — file it
  against retrieval, not the classifier.

Looseness dimensions covered: vocabulary-free (L01), effect-described (L02),
colloquial-where (L03), behavior-described symbol hunt (L04 — the twin uses
`code_context` with the symbol; a human without the symbol necessarily lands on
the NL tool, so the tool differs by scenario, not by slip), maximally colloquial
(L05), single-transposition typo (L06), and one twin-less verified single-hop
fact phrased by effect (L07, `handler/excludes.go`). Arm A's collapse on this
band was expected at authoring time to be a verdict collapse; the v5 baseline
(`results/SUMMARY-v5-loose.md`) measured a **cost** collapse instead: 7/7 on
verdicts but 652 KB for the band — 5.4× arm B's bytes, 93 KB mean per question,
five-file reads on 4 of 7 — because whole-file fact-presence lets twin-identical
expect terms ride along, the same weakness that grades A IMPRECISE on
discrimination. The twins keep the precise-phrasing costs in view: C04 answers
in 13.7 KB where its loose twin L01 costs grep 153.8 KB. The baseline's gate
outcome: arm B saturated the band (7/7, 63 ms median), the only
twin-pass/loose-fail pair landed at the raw-cosine floor (L05 vs D01, arm C),
and #170 closed measured-no-gap — the T1 classifier stays unfed.

## The lexical band and R1 rank stability — the SemEngine 04B contract

**Version 7 adds the lexical band (LX01–LX03) and does not compare to version 6.**
They are the three questions SemSource posted on semengine#10 for slice 04B:
exact phrase over a shell flag (LX01) and over a dotted predicate (LX02), and
boolean exclusion (LX03). They are **expected red** on SemStreams and on any
bag-of-words tier, and go green only when 04B delivers (#233). Two departures from
the posted text, both forced by the #269 grader, are recorded in each question's
`why`: LX02 asks `doc_context` because `graph_search` carries a predicate only as a
property key, and LX03 excludes `func Test` (test body content) rather than
`_test.go` (a path).

**R1 is a rank-identical requirement, not a verdict-identical one.** The probe:

1. Fresh stack (`down -v`), seed with the tier's config, wait for ready, score:
   `run.sh <label>-r1a`.
2. Stop `semsource` only (NATS and its volume stay), restart it with the same
   config but the `sources` array reversed, wait for ready, score:
   `run.sh <label>-r1b`.
3. `rank-diff.sh results/<label>-r1a.json results/<label>-r1b.json`

`rank-diff.sh` compares each question's first-call ranking (node handles, or
`graph_search` match ids) and reports identical / reordered / different, the first
diverging rank, and `RANK-STABLE` or `RANK-UNSTABLE` (exit 1). A restart resets
corpus statistics on the SemStreams tier-0 embedder, so the baseline is expected
unstable.

## Latency — the dimension the harness never measured

v4 records per-question wall-clock in every arm: `latency_ms` is the **first**
call's (consistent with first-answer retention — cold starts are visible, not
hidden), `latency_samples` keeps all repeats. `compare.sh` renders median/p95
per band per arm. No warm-up special-casing: the first call's latency is the one
a real caller pays.

What each arm's figure covers: arm B, the MCP round-trip; arm A, the full
grep-rank-read procedure; arm C, embed + cosine-rank + body fetch (`armc-dump`
is built once per run so the figure measures retrieval, not `go run`'s
staleness checks). The shared clock lives in `timing.sh` — perl `Time::HiRes`
on every machine, so the spawn overhead is identical everywhere it lands.

Rules: same-machine comparisons only (the header records host arch and
`compare.sh` warns on mixes), never across corpora, and medians/p95 over means —
three samples on a shared dev machine are spread detection, not a distribution.

### The limit: a materially slower question fails the comparison (#734)

`compare.sh` takes its first file as the baseline and judges every later file against it, question by
question, on the median of `latency_samples`. A question fails when it is **at least 1.5 times the
baseline and at least 500 ms slower, both together**. The report names each slow question with both
medians, and `compare.sh` then exits 3 (0 = compared, 1 = refused).

A slowdown is accepted only by naming the question and a reason, which the report prints; commit that
report with the results. An empty reason, or a question that is not slow, is refused:

```bash
scripts/scorecard/compare.sh --accept-latency 'R02=closure grew, tracked in #730' \
  results/<baseline>.json results/<candidate>.json
```

**Compare with an earlier release too.** There is no fixed ceiling, so small slowdowns between
neighbouring releases each pass. To check cumulative drift, put an earlier release with the same
`questions_version` first.

The report says `latency not judged`, with the reason, when the machines differ or one is not
recorded, when the arms differ, and for a question that is in one file only or has fewer than three
samples, as a question whose measurement failed has. None of these fails the comparison, so read the judged count before quoting a pass.

**Inventories are judged the same way**, per question and way (`I02/semsource`). `inventory.sh` runs
each question three times: the first run alone is graded and charged, and `latency_samples` keeps the
three timings. A failed repeat drops only its own timing. Inventories from before #734 have one timing
per way, so they are not judged. Three repeats absorb one cold call, not a stack that is busy
throughout: measure on a settled stack. A slow `grep-gopls` row means the machine or `gopls` slowed,
not SemSource.

## The OSH corpus — the second scale point

`corpus-osh.sh <target-dir>` builds an Open Sensor Hub core checkout at a
**pinned** SHA (recorded in the script; `master` per the early adopter) via
`git archive` — the first Java/Gradle-family corpus this project has measured,
at roughly 3x the dogfood corpus. Score it with:

```bash
SCORECARD_QUESTIONS=scripts/scorecard/questions-osh.json scripts/scorecard/run.sh <label>
```

`questions-osh.json` (version 1) is authored against exactly that pin; bumping
the pin means re-verifying the set with both checkers and bumping its version.
OSH scores are their own comparability domain and never merge with dogfood
scores — see Comparability.

**Version 2 adds the config band** (G01–G03; a new comparability domain — v2
scores never compare with v1), and the band is **expected red until
semstreams#958 lands** — deliberately, on the P01/#141 precedent: a red band
naming a real gap is the instrument working. The trail: v1 had no config band
because gradle dependencies were unlabeled (#142 → #157 added titles), then
`graph-search-match-properties` (#166) shipped gateway rendering of labels +
bounded value properties from entity triples — but the default response path
requests the substrate's ranked COMPACT shape (the full-entity alternative was
tried and falsified: no reply-size guard, cache-order truncation, no relevance
scores), and compact digests label dependencies with hash instances and carry
no property values. That digest defect is upstream's (semstreams#958). The
rendering itself is unit-tested and was live-verified 13/13 under the
threshold-0 experiment (`results/166-pass-after-osh-B.json`, preserved). Only
configurations the regex parser ingests exist in the graph — see
`handler/cfgfile/parsers.go`.

**Version 3 adds `grade_relation_files` to I01 and P02** (#230). It does not compare
with v2: both questions missed on every arm under the #269 grader even though
retrieval was right.

**Version 1004 is the dogfood set's v8 grader change** (#598): `code_impact`'s
`dependents` block is now read. It does not compare with v3: regraded from their
retained answers, beta.15 moves from 10/13 to 13/13 (I01, P01, P02) and the beta.10
control stays 12/13.

**OSH versions are numbered from 1000 on; dogfood versions stay below 1000.**
`compare.sh` tells the two sets apart only by `questions_version`, and OSH v1–v3
reused numbers that dogfood results also carry (`results/v4-dogfood-B.json` is v4,
and a plain OSH v4 would have compared with it). The OSH set's fourth revision is
therefore 1004, and each later one is 1000 plus its revision. Retained OSH v1–v3
results still share numbers with dogfood v1–v3, and the guard cannot separate those;
check each file's `label` before quoting such a pair. `test-matcher.sh` checks the
range and that a mixed pair is refused.

## The relationship corpus — questions across repositories and kinds

Every set above runs on one repository, so no question in them can cross a
repository boundary, which is where a language server has no answer (#610).
`corpus-rel.sh <target-dir>` clones semsource, semengine and semteams and checks
each out **detached at a pinned commit** (recorded in the script). Unlike the
other corpora it keeps git history, because commits are one of the kinds of thing
the band asks about, and the stack ingests each clone as a `repo` source by local
path with the repository's URL, so slugs match the live dogfood instance.

`questions-rel.json` (label `rel-v1`, `version` 2001) holds the `relationship`
band: each answer needs two repositories, or two kinds of thing (code, docs,
config, commits). It is its own comparability domain. **Relationship versions
are numbered from 2000 on**, beside dogfood (below 1000, v8 today) and OSH (the
1000s, 1004 today), so `compare.sh` refuses a relationship result paired with
either. Every expected literal was read from the pinned trees by hand. There is no
rot checker: the corpus is pinned, so a fact cannot move until a pin does, and
bumping a pin means re-verifying every question by hand and bumping the version.

Run it on the mini as its own compose project. **Every lifecycle and scoring
command names the project** (`-p semrel`); nothing here, including the generic
`docker compose down -v` in *The A/B procedure*, gives authority over the live
dogfood stack:

```bash
scripts/scorecard/corpus-rel.sh "$W/corpus"
mkdir -p "$W/configs" && cp scripts/scorecard/results/rel-v1/rel.json "$W/configs/"
SEMREL_CONFIGS="$W/configs" SEMREL_CORPUS="$W/corpus" SEMSOURCE_CONFIG=rel.json \
  docker compose -p semrel -f docker-compose.yml \
  -f scripts/scorecard/results/rel-v1/compose.rel.yml up -d nats semsource
SEMSOURCE_HTTP_PORT=38080 SCORECARD_QUESTIONS=scripts/scorecard/questions-rel.json \
  scripts/scorecard/run.sh <label>
SEMSOURCE_HTTP_PORT=38080 scripts/scorecard/inventory.sh "$W/corpus" <label>-inventory
```

`inventory.sh` answers each question of an inventory **set** (default
`inventory-rel.json`; a third argument names another) **both ways**: the question's
fixed list of `grep` and pinned-`gopls` commands over a `go.work` of the corpus
modules, and its fixed list of SemSource MCP calls. Its I01 is the trial's question
("what in semsource and semteams depends on semsource's manifest payload, and which
ADRs and specs govern it"). I02–I06 (set version 2002, #669) vary the seed: an interface,
a config key, a wire subject, a function and a TypeScript function, three of them inside one repository across
kinds of thing; their keys are in `results/rel-v1/inventory-keys-I02-I06.md`. Set version 2003 (#713, #709 design § D6 A) asks each
`doc_context` step for 40 headings instead of the tool's default 20, which every other caller keeps;
it does not compare to 2002. Set version 2004 (#706, #709 design § D5 A) adds
I03's `code_impact Enforce` step and I06's exact literal and struct-tag `code_search` steps; it does not compare to
2003. Set version 2005 (#724) adds I01's `code_impact` and `code_context` steps for `ManifestType`, the question's
second named symbol, and a second `doc_context` question on when the manifest is published and updated; it does not
compare to 2004. Set version 2006 (#679) adds I07 and I08, whose answers are half Go and half TypeScript or Svelte
([keys](results/rel-v1/inventory-keys-I07-I08.md)); I01–I06 are unchanged, so they compare with 2005 question by
question, but the totals do not. A question names its key, its commands (each with the
exit statuses that count as an answer; they run from the corpus root and read
`$CORPUS` and `$GOPLS`, which the result records as `<corpus>` and `gopls`) and its
calls (tool and arguments). It keeps every output and records bytes per way, with
tokens as bytes/4, an estimate. The
grep way is a floor like arm A: it charges the lines grep prints, not the files an
agent would then open.

Grading (`inventory-grade.jq`, against each question's key, read
only after both ways ran) never matches flattened text. Each output becomes
evidence records naming a repository and a file, and an entry is found only by a
record in its own repository and file: a code entry by a grep/gopls location
inside its span or a SemSource node, relation or dependent named as its symbol (a
containing file node names no symbol and earns nothing), a doc entry by a grep line
inside its section or a returned passage under its heading. A Markdown line that names a Go file, or
another repository's `AGENTS.md`, earns nothing (`test-matcher.sh` section 12). Each
way also reports its **wrong assertions** (a SemSource dependents list that holds
the whole list, `complete: true` and as many entries as its total, while a key
entry is missing from it; a page of a longer list asserts nothing about the rest)
apart from search hits in files outside the key, which assert nothing.

Before measuring, and before any network call, `inventory.sh` refuses (exit 2) a
malformed set: no questions, a missing or duplicate id, a missing key, a question
without at least one `grep`/`gopls` step and one SemSource call (a way with nothing to
run would score a miss it never measured), a blank command, a step without an allowed
exit status, or a call without a plain tool name. It also refuses a key that is not
one JSON document whose `pins` map repository directory names to full commits, keys
written against different pins (one run measures one corpus), a corpus whose
checkouts are not at those pins, or a stack that does not serve those heads or is not ready by
`run.sh`'s own condition (the semantic index caught up or disabled). A measurement
that fails (a `gopls` or `grep` error, a transport failure, anything but one
parseable data frame, a refused tool call, or a Fusion reply with `deferred: true`)
makes the result `unscorable`: it is written with its failures and no grade, and
the script exits 3. A genuine empty answer (grep finds no line, a tool returns no
nodes and does not defer) still scores. `inventory-lib.sh` holds the readiness gate
and the reply classifier; `test-matcher.sh` section 13 exercises both.

A measurement that fails makes **its question** `unscorable`; the other questions
are still graded and written, but the total and the headline are not (a sum over
part of a set would compare with a sum over all of it), and the script exits 3.
`test-matcher.sh` section 14 covers the set path: its refusals, a partial run, and
I01 regraded from beta.17's committed outputs to beta.17's numbers.

The result, `results/<label>.json`, leads with `headline`: per way, entries found of
keyed entries and the count of **wrong assertions**, over the whole set. Then come
`status`, the set's file, label and version, the measured heads, `total` (adding
calls, bytes, tokens and latency per way) and `questions`, each with its own status,
failures, grade (with every wrong assertion's seed and missing entries) and steps.

**Summary template.** An inventory summary leads with the same two numbers per way,
for the set and then per question, before any other figure:

```markdown
| Inventory way | Found | Wrong assertions | Bytes | Calls |
|---|---|---|---|---|
| `grep` + `gopls` v0.20.0 | <found>/<of> | <n> | <bytes> | <calls> |
| SemSource MCP | <found>/<of> | <n> | <bytes> | <calls> |

| Question | Way | Found | Wrong assertions | Missed |
|---|---|---|---|---|
| I01 | `grep` + `gopls` | <found>/<of> | <n> | <ids> |
| I01 | SemSource MCP | <found>/<of> | <n> | <ids> |
```

A run whose total is `unscorable` reports no headline; it names the failed question
and its failure instead.

The band's R03 is the same question in one `code_context` call. It needs every
kind of evidence: a dependent named in each repository, the governing ADR and the
governing capability spec, so an answer missing any of them misses (`AGENTS.md`
counts toward the inventory, not toward R03).

### Names supplied by hand

A set's steps are fixed by someone who has read the key, so some ask about a symbol an agent would first have to find.
Publish every inventory score twice: as graded, and without those steps (#814). `supplied-names.py <result.json>...`
regrades saved results, for both ways, by one rule: **a name counts as supplied by hand unless the question gives it, or
an earlier answer in the same question returned it.** Its header defines the terms.

- **Show the check.** `--steps` prints each step with its names and the text that gave them. Commit that table beside the
  summary, as [`supplied-names-steps-beta19.md`](results/supplied-names-steps-beta19.md) is.
- **It covers all of `inventory-rel.json`, `inventory-osh.json` and `relationship-osh.json`.** A command form, tool or server
  position it does not know is an error (exit 2), not a step kept unchecked. Join an option to its value
  (`--include='*.go'`, `-S'text'`): apart, the value could pass for the search text, so that spelling is refused. A new `gopls` or Java server step needs its symbol in
  `POSITIONS`, read at the pin.
- **It does not cover the one-call sets** (`questions*.json`). There the call is the question.
- **It does not judge plain words.** `--steps` lists those the question lacks, for a reader to judge.

### What the reply bytes are

`reply-bytes.py <result.json>...` splits every saved SemSource reply into parts (IDs, bodies, notes, field names and so
on) that add up to the bytes charged, and says what a change to the replies would save and which entries it would lose
(#923). Its options are models of a reply, not shapes the server returns.

## The OSH relationship corpus — the same questions on Java

`corpus-osh-rel.sh <target-dir>` clones osh-core **with its history** at the pin `corpus-osh.sh` archives, so a question
can ask about a commit (#680). Two sets run over it, both with `inventory.sh`: `relationship-osh.json` (six questions,
each needing two kinds of thing), version 3001, and `inventory-osh.json` (one), version 3002. **Versions from 3000 on are
this corpus**, and compare with nothing else. Keys are in [`results/osh-rel/keys.md`](results/osh-rel/keys.md).
Inventory version 3002 (#931) adds one SemSource step to OI01, `code_context getResults`: the method that
`code_impact getReplaySpeed`, the step before it, returns as the only caller. Its totals do not compare with 3001's.

- **A relationship question is correct only when every entry of its key is found.** `inventory.sh` prints entries; count
  the questions with nothing missed. Unlike the sem\* band, a question here takes two or three calls.
- **Commits and dependencies are entries too.** A commit is found by its full id. A dependency is found by its name,
  version and manifest together.
- **The language server is Java's.** A step `"$JDTLS" references <path>:<line>:<col>` replays an answer that
  `jdtls-query.py` recorded in a container beforehand. Set `JDTLS_ANSWERS` to that file; a set that needs it is refused
  without it, or with answers recorded at another commit.
- **Report the score without supplied names as well** (*Names supplied by hand*, above).

Run it with `run-legs.sh` (`LEG_CONFIG` and `LEG_HOOK`), as
[`SUMMARY-osh-rel-beta19.md`](results/SUMMARY-osh-rel-beta19.md) shows.

## Arm-D readiness — dormant LLM-cost fields

A future research-graph deep-search arm will spend LLM calls at query time. The
results schema is ready for it without a break: every header carries
`arm_uses_llm` (false for A/B/C), and per-question `llm_calls` (int) and
`llm_cost_note` (string) are defined but absent until an arm emits them.
`compare.sh` renders the LLM column only when a result carries it, so today's
tables stay clean. Grading for such an arm stays the deterministic matcher over
whatever evidence its pipeline returns; run variance lands in the existing
UNSTABLE machinery.

## Adding questions

Each question needs a `why` explaining what it probes and where the fact lives.
Prefer facts that are verifiable in the corpus and stable across edits. Avoid
questions whose answer is a line number, a byte offset, or anything that churns on
unrelated commits.
