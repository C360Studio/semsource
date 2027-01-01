# SemSource Roadmap

SemSource is in **public beta**. The current public tag is `v1.0.0-beta.21`,
the twelfth SemEngine release and the first on SemEngine `v0.1.0-beta.3`.
**Reset the graph storage and re-ingest when you move to it.** A store kept from
beta.20 starts, but keeps old document passages; one from an earlier beta also
keeps wrong links. Use the
[beta.13 reset](docs/integration/beta13-adoption-note.md), adapted as
described in
[v1.0.0-beta.21](#v100-beta21-shorter-replies-and-the-v1-gate). One reset covers
every earlier beta too. **Programs that read MCP replies by field must change,
and a config no longer starts when two `url` sources, or two `s3` sources, get the
same name for different locations**; the same section has both.

The previous tags, `v1.0.0-beta.20`, `v1.0.0-beta.19`, `v1.0.0-beta.18`, `v1.0.0-beta.17`, `v1.0.0-beta.16`, `v1.0.0-beta.15`, `v1.0.0-beta.14`, `v1.0.0-beta.13`, `v1.0.0-beta.12`, `v1.0.0-beta.11`, `v1.0.0-beta.10` and `v1.0.0-beta.9`, are described below for reference.

`v1.0.0-beta.9` is the onboarding release — and the **first non-breaking
release in the beta line**: no substrate cutover, no fresh storage, no
reseed; upgrade in place. Its centerpiece closes v1-blocker #184:
[`docs/QUICKSTART.md`](docs/QUICKSTART.md) takes a new user from a repo (or
several) to `phase: ready` and a correct first query on the documented
commands alone — and the document is **executable truth**: CI extracts its
marked command blocks and runs them verbatim, in order, against public
fixtures (single-repo, and multi-repo with explicit `project`/`version`
identity plus the submodule dedup demonstration ADR-0012 makes true by
construction), so doc drift fails a build instead of a user. The decision on
the one-action launcher is recorded on #184: **Docker Compose is the v1
launcher**; a bespoke launcher is deferred past v1 with the quickstart as
its executable skeleton. Alongside it, status honesty deepened (#188): the
internal status report is now ONE shared contract (`internal/sourcestatus`)
decoded strictly — the previously dropped per-source `backpressure` and
`boundaries_skipped` signals reach every status surface, so "slow vs
stalled" is answerable without logs, and the quickstart's troubleshooting is
keyed entirely to signals that exist. `semsource add ast|repo` gained
`--project`/`--version` (#189), making the version-diff registration shape a
two-command affair. With #185 (submodules, beta.8) and #184 both closed, the
remaining v1 gate at beta.9 was external: SemStreams reaching v1. The substrate
is now SemEngine, and the gate is restated in [The v1 Gate](#the-v1-gate). The beta.9
scorecard stood at OSH v2 11/13 (the two reds name semstreams#823, still open)
and dogfood loose band 33/33 (`scripts/scorecard/results/`); both are
SemStreams-pin measurements.

The promise is simple: SemSource deliberately scrapes the pile of source files
and turns it into a live, governed semantic knowledge graph (SKG). Humans,
agents, and operator UIs can ask what exists, what changed, where something is
used, and whether the graph is ready without each workflow rebuilding its own
parser, cache, and graph-write rules. It is for docs and topic search, and for
questions that cross repositories, languages, and kinds of thing (code, docs,
config, commits). It does not replace `find` for a filename, `grep` for a known
string, or `gopls` for Go structure inside one checkout: language-server parity
inside one repository is a non-goal.

This page is an honest snapshot, not a dated commitment. Items are grouped by
confidence and dependency shape. The "why" behind durable choices lives in
[`docs/adr/`](docs/adr/); non-trivial work is specced first under
[`openspec/`](openspec/).

## The v1 Gate

SemEngine provides the governed graph to the sem* products. SemSource is for
answering questions, mostly for agents (owner rulings 2026-12-10, #675). v1 is
the tag at which this sentence holds, measured on the released image:

> An agent gets a right answer to a question that crosses kinds of thing
> (code, docs, specs, config, commits), inside one repository or across
> several, and never gets a confidently wrong one.

| # | Criterion | Measured on beta.20 |
| --- | --- | --- |
| 1 | **Right.** On the inventory question set, SemSource finds what `grep` plus `gopls` finds. The pass mark is stated below. | **Met at Tier 1 on sem\*, one entry short at Tier 0.** 60 of 74 entries over eight questions at Tier 1 (81.1%) and 59 at Tier 0 (79.7%), against 63 for `grep` plus `gopls`. On the first question alone, 10 of 11 at both tiers against 11. OSH misses the mark: see row 4 |
| 2 | **Cost published.** Context bytes against `grep` plus `gopls` are published at both tiers (restated by the owner, 2026-12-30, #923; until then the row asked for fewer bytes than the baseline). | **Met as restated. SemSource costs more than the baseline:** 215,162 B at Tier 0 and 207,339 B at Tier 1 against 75,017 B over the eight sem\* questions, 2.8 to 2.9 times. On OSH, against `grep` plus a Java language server, the inventory costs 27,683 and 34,811 B against 6,033 B, and the relationship set 158,096 and 161,295 B against 20,134 B. Files an agent would open afterwards are charged to neither way. Where the bytes go: [`SUMMARY-923-reply-bytes.md`](scripts/scorecard/results/SUMMARY-923-reply-bytes.md); since beta.20, #935 has cut the sem\* questions to 158,283 and 153,067 B (2.0 to 2.1 times the baseline), the OSH relationship set to 94,244 and 97,596 B, and the OSH inventory by 22% to 28,706 and 34,250 B with one more step than beta.20 asked: [`SUMMARY-935-short-replies.md`](scripts/scorecard/results/SUMMARY-935-short-replies.md) |
| 3 | **Never confidently wrong.** Zero wrong assertions: no list returned as complete that the answer key contradicts. | **Met with the fixed queries:** 0 at both tiers, on every set. An agent writing its own queries (#818, on beta.19) makes a wrong claim in 7 of the 8 SemSource sets, and the baseline in 3 of 4 |
| 4 | **Two proving corpora.** The sem* repositories and OSH each have relationship and inventory questions. | **Not met.** sem\*: relationship band 4/7 at both tiers (R03, R05 and R06 miss), one short; inventory as in row 1. OSH, with its git history: 10 of 13 inventory entries at both tiers (76.9%), one short, and 4 of 6 relationship questions at Tier 0 and 5 at Tier 1, against 12 and 6 for `grep` plus a Java language server, with 0 wrong. Only 3 of the 13 are found without symbol names supplied by hand |
| 5 | **Both tiers measured.** Every band is published at Tier 0 and at Tier 1 with the compute it cost, so a user can decide whether to run an embedding service. | **Met.** Tier 0 and Tier 1 score 33/36 and 34/36 on dogfood (the extra point is a grader coincidence: question set v9 gives 33/36 at both, #794), 13/13 on OSH, 4/7 on relationship, and 59 and 60 of 74 on the inventory; row 4 has OSH's other scores. Tier 1 takes 2.2 to 3.6 times the CPU and 2.5 to 4.9 times the wait on first ingest |
| 6 | **Languages.** Parsers and in-repository call edges for Go, Java, Rust and JS/TS/Svelte; calls across repositories for Go and Java (restated by the owner, 2026-12-29). Python is not a v1 commitment. | **Met as restated.** All of these ship in beta.20: Rust (#681) links a call only where its path names the function, and calls link across repositories for Go (#587) and Java (#682), not for TypeScript (#803). The proving corpora ask about Go, TypeScript with Svelte, and Java; no question covers Rust |
| 7 | **Single-repository search does not regress.** The dogfood and OSH sets are regression checks, not the grade. | **Met:** dogfood 33/36 and OSH 13/13 at Tier 0, 34/36 and 13/13 at Tier 1, all as on beta.19 with the same misses. These are question set v8; v9 gives dogfood 33/36 at Tier 1 too, on both releases (#794) |

The beta.20 figures, every missed entry and what would close it are in
[`SUMMARY-gate-beta20.md`](scripts/scorecard/results/SUMMARY-gate-beta20.md)
(#922). The beta.19 ones are in
[`SUMMARY-tier0-vs-tier1-beta19.md`](scripts/scorecard/results/SUMMARY-tier0-vs-tier1-beta19.md),
[`SUMMARY-rel-set2006-beta19.md`](scripts/scorecard/results/SUMMARY-rel-set2006-beta19.md)
and [`SUMMARY-osh-rel-beta19.md`](scripts/scorecard/results/SUMMARY-osh-rel-beta19.md),
and the inventory's method and key in
[`SUMMARY-rel-v1.md`](scripts/scorecard/results/SUMMARY-rel-v1.md).

**Stricter scores, for comparison (#814).** Some steps behind the inventory and
OSH figures above use a symbol name that neither the question nor an earlier
answer gives. The table keeps the published scores. Without those steps, for both
ways and by one rule, explained in
[`SUMMARY-supplied-names-beta19.md`](scripts/scorecard/results/SUMMARY-supplied-names-beta19.md),
the beta.20 scores are:

| | Baseline | SemSource Tier 0 | SemSource Tier 1 |
| --- | --- | --- | --- |
| sem* inventory, 74 entries | 63 → 55 | 59 → 44 | 60 → 45 |
| sem* relationship band, 7 questions | never run | 4 → 4 | 4 → 4 |
| OSH inventory, 13 entries | 12 → 5 | 10 → 3 | 10 → 3 |
| OSH relationship, 6 questions | 6 → 5 | 4 → 2 | 5 → 3 |

**Asked by an agent (#818), on beta.19.** The same questions, asked once each by a headless
Claude Code agent (`claude-opus-5-5`, effort medium) that gets only the question
and one tool server: SemSource's read tools, or a shell with `grep`, `git` and a
language server. False items are those outside the key that judges found untrue
([`SUMMARY-agent-beta19.md`](scripts/scorecard/results/SUMMARY-agent-beta19.md)):

| | Baseline | SemSource Tier 0 | SemSource Tier 1 |
| --- | --- | --- | --- |
| sem* inventory, 74 entries | 70, 12 false | 67, 19 false | 65, 16 false |
| sem* relationship, 7 questions | 6, 9 false, 1 wrongly complete | 6, 9 false, 1 wrongly complete | 6, 6 false, 1 wrongly complete |
| OSH inventory, 13 entries | 12, 1 wrongly complete | 11, 0 wrong | 10, 1 false |
| OSH relationship, 6 questions | 6, 0 wrong | 5, 1 false | 4, 5 false |

Measuring the marks with an agent is the owner's recorded choice for #818; this
table is one pass of it, without repeats. The v1 pass marks below keep the
fixed queries (owner, 2026-12-24): they grade the scores above, which ask the
same fixed question sets the same way on every run, and an agent pass like
this one is reported beside them, not graded against them.

Rust is in the set because C360 projects built on SemEngine will include it.

**Not v1.** Tier 2 generative answers, the workbench beyond what ships today,
OKF interoperability, media sources, federation, TLS packaging and C++ call
edges; see [After v1](#after-v1) and [Later](#later). Language-server parity
inside one repository stays a non-goal, and it covers code structure only (who
calls this, what implements this). Relating code to the docs, specs, config
and commits of the same repository is in scope: no language server answers
it, and `grep` answers it only by returning every file that shares a word. Six
of the inventory question's eleven entries are of this kind (which ADRs and
specs govern a payload). Beta.20 finds five at both tiers;
ADR-0001 is the one missed (#847).

**Work toward the gate.**

- [Milestone L: the inventory question](https://github.com/C360Studio/semsource/milestone/25)
  shipped in [beta.18](#v100-beta18-the-inventory-question) and was regraded
  on the released image (#674).
- [Milestone M](https://github.com/C360Studio/semsource/milestone/26) and
  [Milestone N](https://github.com/C360Studio/semsource/milestone/27) ship in
  [beta.19](#v100-beta19-stale-answers-and-first-run): the issues that met the
  blocking test below, stale and missing answers first (M), then an agent's
  first run (N), with four the owner pulled in ahead of v1 although they do not
  meet the test (#505, #506, #444, #469).
- [Milestone O: v1 reach](https://github.com/C360Studio/semsource/milestone/28)
  measured beta.19 at Tier 0 and Tier 1 (#678), with sem* questions that cross
  Go and TypeScript (#679) and questions over OSH (#680). Its Rust parser with
  call edges (#681) and cross-repository call links for Java (#682) ship in
  [beta.20](#v100-beta20-java-rust-and-remote-branches). The same links for
  TypeScript are in the backlog (#803).
- [Milestone beta.20](https://github.com/C360Studio/semsource/milestone/29)
  regraded every row of the table on the released image (#922). The
  [v1 gate milestone](https://github.com/C360Studio/semsource/milestone/30)
  worked on the gaps it measured: two lost ADR passages (#847), the
  dependency-version question (#638), the size of replies (#923, and the cut it
  led to, #935) and OSH's inventory, one entry short (#931). All of it ships in
  [beta.21](#v100-beta21-shorter-replies-and-the-v1-gate). The build measured for #935 met
  every mark in single runs; #959 regrades the released image.

**Which open issues block v1 (owner, 2026-12-10).** An issue blocks when, in
a normal setup, it makes an answer wrong, stale or silently missing, or breaks
an agent's first run. The open hygiene and review issues have been sorted by
that test: those that meet it are in milestones M and N, and the rest are
ordered after milestone O and are not part of the gate.

**Pass marks (owner, 2026-12-10).** Criteria 1 and 4 pass when the inventory
question finds at least 80% of its key entries on each corpus (9 of 11 on
sem* when the mark was set with one question, 60 of 74 on today's eight) with zero wrong claims, and the relationship band scores at least 5 of 7
with zero wrong claims. Anything short of 7 of 7 with zero wrong claims stays
tracked in #683 until it is reached; of the band's three misses on beta.20,
#638 is fixed in beta.21, #639 is parked as an idea, and R03 has no issue of its own.

## v1.0.0-beta.21: Shorter Replies and the v1 Gate

The twelfth SemEngine release. It closes the gaps the v1 gate measured on beta.20
and fixes faults in sources, status, setup and the workbench. The tag and its image
digests will be recorded on #959. The SemEngine pin moves from `v0.1.0-beta.1` to
`v0.1.0-beta.3` (#938, #962). Go and the bundled NATS server stay at 1.27.5 and
2.15.4.

**To upgrade from beta.20 or earlier**

1. **Put every source you want to keep in the config file the stack mounts,** then
   run the new release's `semsource validate` on it. It refuses some `url` and `s3`
   pairs that beta.20 started ([below](#sources-that-get-the-same-name)).
2. **Change programs that read [MCP replies](#mcp-replies-by-field) by field, and
   monitors that read [`error_count` or `healthy`](#error-counts-and-health).**
   Agents need to do nothing.
3. **Reset the graph storage and re-ingest.** Follow items 1 to 3 of the
   [beta.13 adoption note](docs/integration/beta13-adoption-note.md), reading
   beta.21 for every `beta.13` in its recipe. The recipe is for the bundled NATS: it
   validates the config, then removes only the project's `nats-data` volume. With an
   external NATS, give SemSource fresh, empty storage there instead.
4. **Wait** for `/source-manifest/status` to report `phase: "ready"` and
   `index.ready: true`. With search on, which is the default, wait for
   `embedding.ready: true` too: at Tier 0 it is the word index, and until it is ready
   `doc_context`, `code_search` and `graph_search` can answer with nothing. With
   `graph.lexical_search: false`, as in `tier0-foundation.json`, it never turns true
   and its `state` is `disabled`: do not wait for it.
5. **Look up every saved entity handle again.** The fresh store has a new platform
   identity, the second segment of every full ID.

Coming from beta.19 or earlier, the same single reset is enough; also read
[v1.0.0-beta.20](#v100-beta20-java-rust-and-remote-branches), which refuses two git
sources of one repository on different branches.

### Why a reset

Document passages are divided at 2,000 bytes again (#847), so many documents have
fewer of them than beta.20 stored. A kept beta.20 store starts in place, but each
such document keeps its last old passages, which repeat text and take places in
`doc_context`. A filesystem `docs` source with `watch: false`, as in the shipped
`configs/mvp.json`, serves them as current. Other document sources mark them stale,
which only lowers their rank. Measured at Tier 0: 66 of the 486 passages of each
source were leftovers, and 8 of the 40 rows of one question
([record](docs/testing/beta21-kept-store/README.md)). Nothing else in this release
needs a reset.

### MCP replies by field

In replies of `code_context`, `code_impact`, `code_search` and `doc_context` (#935):

- `class` is gone, and so is `fragment` from `doc_context` nodes; `name` holds the
  same heading.
- `code_impact` returns no `body` or `body_reason`. `code_context` returns the body.
- `handle` and the keys of `dependents` are usually short, such as
  `golang.function.main-go-Start` or `docs/guide.md#12`. **Accept full IDs too:** some
  stay full, such as a passage of a file with a space in its name.
- Keep a row's `repository` with its short handle. Pass a code handle to
  `code_context` or `code_impact` and a passage handle to `doc_context`. When several
  repositories have it, the call is an error naming them until you send
  `repository`. `code_search` does not look handles up.
- A `dependents` block whose `note` repeats an earlier one says "Same as" and that
  block's key.

`graph_search` still returns full IDs. HTTP and NATS replies did not change for #935.

### Sources that get the same name

Two `url` sources, or two `s3` sources, with the same component name and different
locations are refused (#500). Before, the second silently replaced the first. The
message names the component and both locations.

- *URLs:* the name comes from an entry's first URL, without its query string and with
  `/` and `-` alike. So `/page?id=1` and `/page?id=2` clash, as do `/api/v1` and
  `/api-v1`. List the URLs together in one `url` source; each stays its own page.
- *S3:* prefixes `docs` and `docs/` on one bucket clash. Keep `docs/` for that folder
  only. Keep `docs` for every key that starts with it, `docs-old/b.md` included.
- `validate`, `run` and adding a source at runtime (HTTP, MCP or NATS) check both
  kinds. `semsource add` checks `url` only, so run `validate` after adding an `s3`
  source.

### Error counts and health

Capabilities and health now follow the `phase` in `/source-manifest/status` (#452). One
file that does not parse no longer marks the service degraded until restart, or hides
the workbench's source list.

- **`healthy` stays true while a seeded source's polls fail.** Watch that source's
  `last_error` or health's `Sources` row instead.
- **A `url` source's `error_count` now also goes down.** It includes the pages that
  cannot be fetched now. Publish errors and lost entities still count until restart.
- **`last_error` is set to `WATCH_FAILED` in three new cases,** and clears on recovery:
  an `s3` poll fails (#462), none of a `url` source's pages can be fetched, or a code
  folder cannot be reindexed. One dead page among working ones is only counted.

**Answers an agent reads**

- **Replies are 22 to 40% smaller on the inventory and OSH relationship questions,
  and 4 to 8% on the other sets, with no answer lost** (#935). SemSource still
  costs more than searching the files: 2.0 to 2.1 times the bytes on the sem\*
  inventory, down from 2.8 to 2.9. The gate now publishes that cost instead of
  claiming to be cheaper (#923).
- **`graph_search` answers a question about dependency versions** (#638). When the
  question is about versions or dependencies, up to 12 dependencies it names
  follow the ranked matches, each with its repository, version and manifest.
  `dependency_matches` says how many matched, or that the list could not be read.
- **`doc_context` finds two decision records at Tier 0 that beta.20 lost** (#847).
  The passage size goes back from 1,500 to 2,000 bytes. The cost is at Tier 1:
  5 to 7% of Markdown passages are longer than the default embedding model reads,
  up from 1 to 2%, and semantic search can miss their ends. Word search does not.

**Sources**

- **Dependencies in applied Gradle scripts are read** (#845): every `*.gradle`
  file except `settings.gradle`. A script not named `build.gradle` gets its
  dependencies and a manifest entity, but no project, and nothing says which
  module applies it. On osh-core this adds six declarations. Version-catalog
  aliases (#952) and Kotlin build files (#844) are still not read.
- **An `s3` source whose polls fail says so** (#462): one warning in the log, the
  failures in `error_count`, and the cause in `last_error` as `WATCH_FAILED`. The
  next good poll clears both. The cause is fixed text, so no token or signed URL
  reaches the log or status.
- **An `s3` source with watching off no longer holds status back** (#957). The source
  now reports `idle` after its first ingest, so the overall `phase` can reach
  `ready`. Before, a consumer waiting for that waited forever.
- **Status counts the objects an `s3` source skipped** (#954): `objects_skipped`,
  new in the source's status entry, gives a count per reason for the last completed
  poll, such as an unsupported format or an unreadable object. An object that
  becomes readable leaves the count. Skips are not logged one by one.

**Setup and operation**

- **`semsource version` prints one version and the full commit** (#470):
  `semsource v1.0.0-beta.21 (<commit>)`, the same from the published image, a Compose
  build and a native build of a checkout. The published image used to leave out the
  `v`, and a Compose build could add `-dirty` to an unchanged checkout. The startup
  log gains a `commit` field. `go install ...@v1.0.0-beta.21` prints no commit, and an
  image built from a tarball or a linked git worktree prints `dev`. Image tags do not
  change.
- **The setup wizards check the repository where you type it** (#498). `git` and
  `repo` both take a URL or an existing directory and ask again otherwise.
  `github.com/acme/widgets` is no longer written as a local path, and a path with
  `~` is refused.
- **The workbench keeps your page while it refreshes** (#475). A background check no
  longer replaces the sources with "Loading…", and a backend restart or a file save
  no longer clears your search results and graph. A failed check shows a banner
  over the last loaded data, and overall readiness reads "Unknown". The page now
  keeps checking once everything is ready, every 30 seconds, so a later outage
  shows. Results are not refreshed by a check, and a label says so.
- **The workbench says when an answer is incomplete** (#477). Agents already got
  these limits; the page dropped them, so a partial answer could read as a plain
  miss. Search and graph now list them beside the answer: matches that could not be
  read, damaged entities skipped, text the word index lacks, entities left out for
  containing excluded terms, and when only one kind of search contributed. A note is
  not always a fault: missing text is normal while indexing.
- **Each graph query replaces the graph in the workbench** (#478) and selects its own
  entity. A reply that was cut short used to mix in the earlier query's entities and
  keep the earlier one selected. It now adds the note "Some facts, relationships or
  evidence may be missing." A miss, an error or a background check leaves the graph
  as it is.
- **The workbench's search panel runs all six agent read tools** (#925):
  `code_search`, `code_context`, `doc_context`, `code_impact`, `graph_search` and
  `code_changes`. The page calls the MCP endpoint agents use, `/mcp-gateway/mcp`,
  with the same arguments, and shows every field of the reply, its exact text and its
  limits in plain sentences. It used to run code search only. A tool can now be run
  while an index is catching up; the panel names the index. This one view replaces
  the list of search results with its detail pane. "Open in graph" beside a code,
  document or configuration result shows that one entity in the graph view; commits,
  media, folders and repositories have no such button. A dependency's graph shows its
  own facts, not who uses it.
- **Every external image in the shipped Compose files is pinned by digest** (#471).
  Caddy, in the `ui` profile, is now `2.11.9`. The NATS command that `semsource init`
  and the "cannot connect to NATS" error print starts 2.15.4 with the `max_pending`
  SemSource needs.
- **Switching a kept Tier 0 store to Tier 1 needs no reset** (#938, #962): in one run
  on each SemEngine version, beta.2 and beta.3, all 25,761 stored entities got an
  embedding, with a restart in the middle. Raise `config_revision` with the switch.
- **From SemEngine `v0.1.0-beta.2`:** a key listing no longer leaves out an entity
  that is overwritten while it runs; it can now fail with an error where it used to
  return a short list. Reading a whole prefix is faster, and large Tier 1 seeds no
  longer overflow the embedding watches
  ([release notes](https://github.com/C360Studio/semengine/releases/tag/v0.1.0-beta.2)).
- **From SemEngine `v0.1.0-beta.3`:** a crash (Go panic) while SemSource answers a
  NATS request no longer stops the process. The log gets an error with the subject
  and stack, and the caller gets an error reply. This was not provoked on SemSource.
  Most of the release is about rule packs, which SemSource does not run
  ([release notes](https://github.com/C360Studio/semengine/releases/tag/v0.1.0-beta.3)).
  Neither SemEngine release needs a change to your config.

**Checked before the tag**

- *The gate's questions, on the build made for #935* (`739c279d` on SemEngine beta.2,
  not a release; the mini, 2026-12-31 UTC, one run per leg). It scored 61 of 74 at
  Tier 0 and 60 at Tier 1 on the sem\* inventory (mark 60), 5 of 7 on the
  relationship band at both (mark 5) and 11 of 13 on the OSH inventory at both
  (mark 11), with no wrong claim.
  [Record](scripts/scorecard/results/SUMMARY-935-short-replies.md). OSH's last
  entry came from one more step in the question set, chosen with the answer key
  known, not from the product (#931).
- *SemEngine beta.3* (#962, on the mini, 2026-12-31). The known-answer corpus at
  both tiers, an outage of the embedding service, and SemEngine's own repository
  through Compose passed, in single runs. So did a separate 11-entity beta.2 store
  started twice in place. The build predates the changes of #452, #475, #477, #478,
  #925, #954 and #957. SemEngine's own Tier 1 search test scored the same as on
  beta.2. [Record](docs/testing/semengine-beta3/README.md).
- *A beta.20 store kept in place* (the mini, 2027-01-01, Tier 0, 1,037 entities, three
  runs). A build of `main` on SemEngine beta.3 started on it twice in each, with no
  error logged and the same code answer and entity ID. It was ready in 6 to 10
  seconds, and in 35 on one start (see the known limits).
  [Record](docs/testing/beta21-kept-store/README.md).

**Known limits** (states checked 2027-01-01; all open except #936, whose
measurement is finished)

- The released image has not been graded, and no gate question was asked on SemEngine
  beta.3 before the tag; the gate table above is beta.20's. #959 regrades it.
- On 12 questions that name no symbol, an agent with SemSource found as much as one
  with a shell (95 and 94 of 101 entries) at 1.76 times the price and 2.14 times
  the bytes, on a build of `main` at Tier 0 before the reply cut (#936).
  [Record](scripts/scorecard/results/SUMMARY-936-no-name-questions.md).
- On a start with a kept store, `embedding.ready` can come about 30 seconds late. SemSource
  stores every document passage again at each start, and a read by the word index that
  overlaps such a write waits 10 seconds and is repeated later. The status says not
  ready until then. It is not new in SemEngine beta.3. Fixed on `main` after this tag (#969).
  [Record](docs/testing/beta21-kept-store/README.md#a-slow-first-start).
- A Gradle file saved half-finished, with a block, comment or quote left open, can
  mark live dependencies removed until the next good save.
- TypeScript calls do not link across repositories (#803).

## v1.0.0-beta.20: Java, Rust and Remote Branches

The eleventh SemEngine release, and the first on a SemEngine beta. It carries
milestone O (the rest of the v1 gate's features) and the staleness and discovery
work of milestones F, F2 and G. The tag and its image digests are recorded on
#921. The SemEngine pin moves from `v0.1.0-alpha.18` to `v0.1.0-beta.1` (#862,
#917, #920), Go from 1.26.12 to 1.27.5, and the bundled NATS server from 2.14.10
to 2.15.4.

**Move to it with a clean reseed, not in place.** Wrong Java and Python links
already stored are cleared only by a fresh store (#804), and nothing refuses a
kept one.

**A deployment with two git sources of one remote repository on different
branches stops booting** (#911, OpenSpec `single-branch-checkout-sharing`). Run
the new release's `semsource validate` on your config before you upgrade. The
reset recipe below does so before it stops or removes anything.

- **What is refused.** Two `git` or `repo` entries of one URL, without a `path`,
  whose `branch` differs (unset differs from set), or one with a `branch` beside
  a multi-branch source of the same URL. SSH and HTTPS spellings of one URL, or a
  different host case, count as one repository. Such a pair used to share one
  checkout and one ID space, and only one branch was ingested. `semsource
  validate`, `semsource add` and `semsource run` name both entries and branches.
- **How to fix it.** Remove the redundant entry. Or keep the default branch's
  entry with no `branch`, and list only the other branches in one `repo` source's
  `branches`; listing the default there too is refused (#349). Branches in
  `branches` get branch-scoped entity IDs. No manual git step is needed: boot
  puts SemSource's own checkout back on the default branch.
- **How to reset.** Follow items 1 to 3 of the
  [beta.13 adoption note](docs/integration/beta13-adoption-note.md), reading
  beta.20 for every `beta.13` in its recipe: the checkout, the image check and
  the image you name. First put every source you want to keep in the mounted
  config file. Then remove only the project's `nats-data` volume, start again,
  and wait for `/source-manifest/status` to report `phase: "ready"` and
  `index.ready: true`.
- **Re-resolve every saved entity handle.** The fresh store mints a new platform
  identity, the second segment of every entity ID.
- **Coming from beta.18 or earlier,** the same single reset is enough. Read the
  sections of the releases you skipped for their client changes.

**If you start it on a kept store anyway,** it boots, and the stored
configuration still applies: the composition generation stays 11. Besides the
wrong links that stay, the first boot renames every discovered submodule
component and indexes its content once more under the same entity IDs (#914).
Dockerfile image entities that were never images are marked stale. Going back
from beta.20 to beta.19 on one store was not checked.

**What an operator must know**

- **A NATS server with restricted users needs new grants.** SemSource must be
  able to publish to `$JS.API.DIRECT.GET.KV_INCOMING_INDEX`, or `code_impact` and
  other incoming-link reads fail after 5 seconds. On NATS 2.15.4 a user who may
  subscribe to `x.*` can no longer subscribe to `x.>`. The bundled NATS restricts
  nobody. The rest of SemEngine's changes are in its
  [upgrade guide](https://github.com/C360Studio/semengine/blob/v0.1.0-beta.1/docs/upgrade-to-beta.1.md):
  skip the entries up to alpha.18.
- **GraphQL requests have limits:** 1 MiB for a body, 250 tokens for a query and
  16 MiB for an answer. A number sent for a `String` argument, or `null` for a
  required one, is now refused with HTTP 400.
- **At Tier 1, `graph_search` waits at most 4 seconds for the embedding
  service.** After that it answers from the word search alone.
- **One metric has a new name:** `semengine_datamanager_entities_updated_total`
  is now `semengine_graph_ingest_entities_updated_total`.
- **Example alert rules** tell slow, stalled and data-losing ingest apart, per
  source (#578):
  [`ingest-progress.yml`](configs/prometheus/rules/ingest-progress.yml). They
  only report, and no Prometheus server has evaluated them in a test.
- **A restart with an unchanged file no longer warns** that `source-manifest`
  differs (#601).
- **An entity that failed for good after NATS accepted it is not sent again** by
  an unchanged source. Restart SemSource once NATS is reachable (#746).

**Git branches and submodules**

- **A remote source with `branches` finds its branches** (#303, OpenSpec
  `remote-branch-discovery`). Its shallow clone holds only the default branch,
  and discovery used to look no further. It now asks the remote, at boot and then
  every `branch_poll_interval` (5 minutes when unset). A branch that appears
  while SemSource runs is reported as pending and ingested at the next restart.
- **Those branches follow the remote** (#909, OpenSpec
  `remote-worktree-refresh`). Each is brought up to date at boot and at every
  poll. Before, it stayed at the commit first fetched.
- **A submodule removed at runtime stays removed when its pin moves** (#305), and
  two parents that link one submodule no longer share a component (#914). A
  higher `config_revision`, or an upgrade that changes the composition
  generation, still brings a removed branch or submodule back (#307).

**Fewer stale answers**

- **A dependency removed from a manifest that still exists goes stale** (#421,
  OpenSpec `cfgfile-manifest-stale`). A dependency, Maven module or Dockerfile
  base image that its file no longer declares is kept and marked
  `entity.lifecycle.stale` with reason `declaration_removed`. It clears if
  declared again. So does a module, package or project the file was renamed away
  from. Each manifest is now one `config.manifest` entity that lists what its
  last successful parse declared; a file that fails to parse changes nothing. A
  watching source also catches what was removed while SemSource was stopped.
- **Deleted S3 objects stay marked** (#449, #496, #891). A later request used to
  clear the marker of an earlier deletion. Deletions made while SemSource was
  down are now caught too, and a request the staleness pass missed is sent again.
  A bucket with more than 200,000 documents is not covered.
- **A replaced checkout is followed** (#751, #881). When a deploy swaps the whole
  directory, docs, config and media sources watch the new one within about a
  minute (docs roots at their own check). A file missing after a swap by renames
  can stay current until the next restart.
- **C++ members that leave a file go stale** (#595), and so do code files deleted
  inside a nested repository that appeared later (#445).

**Java**

- **Calls into another indexed repository link** (#682, OpenSpec
  `java-cross-repository-calls`), as Go's have since beta.16. The imported type
  must be declared by exactly one other source, and the argument count must pick
  one method. A call through a parent class from another repository is not linked
  (#838). In four unusual cases a link can still be wrong; they are listed on
  [PR #837](https://github.com/C360Studio/semsource/pull/837).
- **More is indexed:** nested records, types nested in an interface and
  annotation types (#812), and what records, enums, interfaces and annotations
  declare (#819). Enum constants are not. What Java supplies without a
  declaration, such as a record's accessors or `values()`, gives no link.
- **Parents resolve as Java reads them.** An interface links to the interfaces it
  extends (#813). A parent links when it is written `Outer.Inner` (#825), imported
  as a nested type (#826) or named in full (#828).
- **Calls follow overrides.** A call links to an override of a generic parent's
  method (#824), and a superclass's method wins over an interface's.
- **A test links to the code it tests** in the same package of its module (#808).
  On osh-core this adds 361 test calls. A source set other than `test`,
  `testFixtures` and `main` gives no such link.
- **A type named like a `java.lang` one is its own type** (#834): a package's own
  `Error` or `String` is no longer read as Java's.
- **When a nearer meaning is possible, there is no link.** A type or parent that
  could come from code outside the index gives none, so some links beta.19 had
  are gone.

**Rust, Python, TypeScript and Svelte**

- **Rust is a code language** (#681, OpenSpec `rust-parser`). Name `rust` in a
  source's `languages`; an existing config never gains it by itself. A call links
  only where its path names the function, such as `f()`, `module::f()` or `Type::f()`, or is
  `self.m()` on the type's own method, across the crates of one workspace. Links
  into another repository are not made.
- **Cargo's output folder is skipped** by every code source: a `target`
  directory that holds Cargo's `CACHEDIR.TAG`.
- **Python annotations link to the right class** (#804): only when the module
  binds the name once.
- **A Svelte component lists the components that render it** (#851), when they
  import it by default from a path ending in `.svelte`.
- **TypeScript calls stop linking past a local name** (#341): a value in a
  namespace or module no longer lets the call reach a function or import of the
  same name outside it.
- **TypeScript parameter and return types link to an imported type** (#850). The
  links are in the graph, but `code_impact` and `code_context` do not show them
  yet.

**Answers an agent reads**

- **`code_impact` is faster** (#730). Two questions that took about 5 and 7
  seconds on beta.18 took 0.5 and 0.7 on SemEngine alpha.21, with the same
  answers.
- **`code_impact` on a Java or Python type lists its methods and signature
  users** as `receiver_of`, `parameter_of` and `returned_by`, as Go's has since
  beta.18 (#804). A Java signature counts only when it names a type of the same
  file or a nested type in scope. Lists are longer, and a type's own methods come
  after its outside dependents (#848).
- **`code_impact` says what it cannot see** for Java, Python, TypeScript,
  JavaScript, Svelte and Rust too (#805, #681). C and C++ have no such note.
- **`code_search` finds TypeScript, JavaScript and Svelte symbols by an exact
  string** (#796), as it does Go's. Text in Svelte markup is not covered.
- **`graph_search` no longer fills its list with commits** (#809). It ranks up to
  100 matches and shows 25, at first at most 12 of one kind.
- **Document passages are shorter** (#787): prose is divided at 1,500 bytes, not
  2,000, so about 1% of passages exceed what the default embedding model reads,
  down from 5%. Most of those are long tables.
- **Doc passages record more file names** they mention: paths with a space (#626)
  and names such as `Dockerfile-dev` (#627).

**Config files**

- **Gradle dependencies are read under any configuration name** (#807), when each
  is on its own line in a `dependencies` block. Kotlin build files (#844) and
  applied scripts (#845) are not read.
- **Dockerfiles are read as Docker reads them** (#890): `FROM` flags, build
  stages and continued lines no longer produce images that do not exist. `FROM
  ${BASE}`, where the whole image is a variable, gives none.

**Checked before the tag**

- *SemEngine beta.1* (#917, on the mini, 2026-12-28). A local build passed the
  known-answer corpus at both tiers, an outage of the embedding service, and
  ingest, edits, deletes and restarts over SemEngine's own repository through
  Compose. A store written on SemEngine alpha.21 started twice on beta.1 in
  place. The commits since then change documents and the name of the pin, not the
  code. [Record](docs/testing/semengine-beta1/README.md).
- *OSH at Tier 0* (2026-12-25, a build of `fb8903dc`). 13 of 13 checks, as on
  beta.19; the relationship questions found 19 of 24 entries, up from 17, and the
  inventory 10 of 13, unchanged.
  [Record](scripts/scorecard/results/SUMMARY-osh-t0-main-fb8903dc.md).

**Known limits** (states checked 2026-12-29, all open)

- The released image does not pass the v1 gate; the table above has its scores
  (#922).
- At Tier 0, `doc_context` misses two decision records in the sem* inventory that
  beta.19 found, most likely because passages are now divided differently (#847).
  Tier 1 missed both on beta.19 already.
- On SemEngine's repository, a watched Go edit took about 2 minutes to reach the
  answers. In a small corpus it shows at once.
- TypeScript calls do not link across repositories (#803).
- An image built from a checkout with Compose can report a version ending in
  `-dirty` (#470).
- Two `url` sources that differ only in scheme, query or fragment replace each
  other (#500).

## v1.0.0-beta.19: Stale Answers and First Run

The tenth SemEngine release. It carries milestones M (stale and missing
answers) and N (an agent's first run, and the contracts around it). The tag and
its image digests are recorded on #789. The SemEngine pin moves from
`v0.1.0-alpha.8` plus untagged `b4def72` to `v0.1.0-alpha.18`, and Go to 1.26.12
(#772).

**Move to it with a clean reseed, not in place.** A method of a generic Go type
now carries the type's name in its entity ID, like any other method (#759). On a
kept store nothing refuses to start, but the old entities stay. In the upgrade
check a lookup of `Get` returned the new `Box.Get` and `Crate.Get` and also the
old merged `Get`, which still listed what both of them call.

- **How to reset.** Follow items 1 to 3 of the
  [beta.13 adoption note](docs/integration/beta13-adoption-note.md), reading
  beta.19 for every `beta.13` in its recipe: the checkout, the image check and
  the image you name. First put every source you want to keep in the mounted
  config file. Then remove only the project's `nats-data` volume, start again,
  and wait for `/source-manifest/status` to report `phase: "ready"` and
  `index.ready: true`.
- **Re-resolve every saved entity handle.** The fresh store mints a new platform
  identity, the second segment of every entity ID.
- **Coming from beta.12 or earlier,** the same single reset is enough. Read the
  client changes in the adoption notes you skipped.
- **An upgraded store cannot go back in place.** The composition generation
  moves from 7 to 11. Beta.18 started on an upgraded store exits at
  `graph-ingest` ("at least one output port required") and restarts in a loop.
  To go back, reset again on the older image.

**If you start it on a kept store anyway,** the first start rewrites the stored
configuration once:

- Sources added only at runtime are dropped. One log line names them: `removed
  retained components the configuration file no longer defines`. What they had
  ingested stays stored, but nothing refreshes it.
- Sources in the file that were turned off at runtime come back on. Remove them
  from the file if they must stay off.
- The `GRAPH` stream is narrowed to `graph.ingest.entity`. Old broadcasts still
  in it expire within the hour.

**What an operator must know**

- **`source_roots` applies at every restart, to HTTP and MCP alike** (#505,
  OpenSpec `one-source-roots-list`). It needs no `config_revision` change.
  Before, MCP `add_source` kept the old list until the revision was raised.
- **Sources added over HTTP or MCP are checked again at every start** (#506,
  OpenSpec `recheck-admitted-sources`). One that `source_roots` no longer admits,
  or whose directory is missing, is left out of that start. The service still
  reports ready, so the log warning `source left out of this start` is the main
  sign. The source stays registered and runs again at a later start once it
  passes, and facts already in the graph stay answerable. Sources in the file are
  not checked.
- **A relative path over HTTP or MCP is refused** (#506). Send an absolute one.
- **The manifest, status and predicate broadcasts on `GRAPH` are gone** (#468,
  OpenSpec `drop-unread-graph-broadcasts`). Nothing in C360 read them. A
  subscriber to `graph.ingest.manifest`, `.status` or `.predicates` now hears
  nothing: request `graph.query.sources`, `graph.query.status` or
  `graph.query.predicates`, or use HTTP. The `status_subject` in an add reply is
  now `graph.query.status`, which answers.
- **A NATS server with restricted users needs new grants** (#772). SemEngine's
  `max-delivery-observer` service, which logs messages a consumer gave up on, is
  on by default, and the boot fails after a timeout if its subjects are denied.
  The SemSource user must be able to publish to the subjects in
  [SemEngine's list](https://github.com/C360Studio/semengine/blob/v0.1.0-alpha.18/internal/maxdelivery/README.md#nats-permissions).
  The bundled NATS restricts nobody.
- **Exported predicate IRIs have a new base** (#444). SemSource's own terms move
  from `https://semspec.dev/ontology/` to `https://w3id.org/c360/semsource/`,
  and `code/`, `agentic/`, `source/` and `convention/` keep their names under
  it. `code.relationship.calls`, for example, now exports as
  `https://w3id.org/c360/semsource/code/calls`. Update anything that matches the
  old IRIs in RDF made from SemSource facts. Terms mapped to BFO, Dublin Core,
  PROV or schema.org keep their IRIs. Predicate names and stored facts do not
  change.

**Fewer stale answers while it runs** (milestone M)

- **Documents deleted while SemSource was down are marked stale** (#456, #457,
  OpenSpec `doc-source-stale-sweep`). Each root of a watched doc source is swept
  after its first index and every 2 hours, and a missing root no longer holds
  back the others. Doc sources with `watch: false` are unchanged.
- **Config, image, video and audio files too** (#741, OpenSpec
  `seed-sweep-boot-race`). Their one sweep at startup could run before the graph
  could answer, and was then lost.
- **A large checkout loses no change** (#461, OpenSpec `watch-burst-loss`). The
  file watcher dropped changes past about 500 files at once, and never read files
  already inside a new folder.
- **Everything read at startup is watched** (#501, #739, #466, OpenSpec
  `watch-what-is-seeded`): hidden and `vendor` folders, a root that is a single
  file such as `README.md`, and a `Dockerfile`. A docs root whose directory is
  replaced keeps its watch on Linux (#768). This covers docs, config and media
  sources; media in `node_modules` or a nested repository is still read only at
  startup (#757).

**Better Go and version answers** (milestone M)

- **`code_impact` links more across repositories** (#731, #755, OpenSpec
  `link-cross-repo-go-uses` and `link-peer-generic-methods`). In type-checked
  code, uses of another indexed repository's types, interfaces, constants,
  variables and generic functions are now linked, and so are calls to methods of
  its generic types. Struct fields and build-tagged files are not.
- **One wrong cross-repository caller is gone** (#765, OpenSpec
  `skip-pinned-interface-receivers`). A call on an interface in the version an
  app pins is no longer linked to a concrete type's method in the indexed
  version. In code that was not type-checked it still can be (#767).
- **`code_impact` reads large answers whole, and says when it could not** (#732,
  OpenSpec `split-oversized-batch-reads`). A batch over the NATS payload limit
  used to lose up to 50 dependents silently. It is now read in parts, and `note`
  opens with anything still left out.
- **`code_changes` compares a method with the same type's method** (#761,
  OpenSpec `same-named-methods`). Same-named symbols of one file are separate
  entries: tell them apart by `from_id` and `to_id`, not by name and path. A Java
  or C++ method whose parameter code changes now shows as one removed and one
  added.
- **The version-lineage pass runs only on request** (#467). It always did; the
  docs no longer promise otherwise, or that the current version is listed first
  (#756).

**A first run that works** (milestone N)

- **MCP `add_source` registers a `url` source** (#464). Every such call was
  refused before.
- **A miss means absent only when `phase` is `"ready"` and the index signal is
  ready** (#474). The MCP quickstart named only the second.
- **`lag` is a revision watermark, not work remaining** (#447). It can hold still
  and then close at once, so wait for `ready`.
- **`semsource remove` refuses the only source** (#465). It used to write a file
  no command could load.
- **No document passage is longer than the Tier 1 embedding cut** (#779, OpenSpec
  `bound-doc-passages`). A passage is at most 3,500 bytes; the cut is 4,000
  characters. Text beside a code fence used to skip the limit, so its end was
  never embedded.
- **Images are published only after CI's `Required` check,** and the published
  core image is then run on amd64 and arm64 (#469). This tag is the first to go
  through it.

**Checked before the tag, at `fe3584a`,** with a locally built amd64 image on the
mini:

- *Upgrade.* A store seeded by the released beta.18 image was started on the
  candidate, then on beta.18 again, with the results above. The reset recipe on
  fresh storage then reached `phase: "ready"` with the index ready. This was a
  small made-up corpus of 22 entities. The recipe's `git checkout` and image pull
  could not run before the tag exists.
- *Tier 1.* With semembed 0.2.1 over this repository (14,910 entities, semembed
  allowed 6 CPUs), `phase: "ready"` came after about 1.6 minutes and
  `embedding.ready` after about 15. Every entity had an embedding, and
  `code_search` merged word and embedding hits. On a separate small corpus,
  `doc_context` and `graph_search` both put the end of a document section of over
  6,000 characters first for a question that shares no word with the document;
  at Tier 0 the same question finds nothing. After a restart of the larger stack everything was
  ready in 68 seconds, with no new embedding stored. This shows that Tier 1
  works on alpha.18; its answer quality was measured after the release
  ([`SUMMARY-tier0-vs-tier1-beta19.md`](scripts/scorecard/results/SUMMARY-tier0-vs-tier1-beta19.md)).

**Known limits** (states checked 2026-12-17, all open)

- No scorecard ran before the tag. The released image was scored on 2026-12-18,
  at both tiers, with no change from beta.18 at Tier 0 (#678).
- The default embedding model reads 512 tokens, so about 5% of Markdown passages
  are still cut by the model (#787, O). The 4,000-character cut still applies to
  long code bodies: 111 entities in the Tier 1 check. Tier 0 word search is not
  affected by either.
- In two rare layouts a Markdown code fence can be split early. No text is lost
  (#788, H).
- At Tier 1, a clean seed of a large store logs `nats: slow consumer, messages
  dropped` as an error: 16 times on OSH and 49 on sem* in the #678 runs, none
  at Tier 0. The lines come from two of SemEngine's embedding watches falling
  behind (#795, C360Studio/semengine#1098). On OSH the two watches recovered:
  after seeding, the semantic index caught up to revision 28,474 and all 13
  checks passed. No loss was observed. Wait for both `phase` and `embedding` to
  report ready. Large stores have seen a long wait for
  `index.ready` after a restart (C360Studio/semengine#750,
  C360Studio/semengine#765).
- A repository that needs a newer Go than the image's 1.26.12 is not
  type-checked (#729, F). SemEngine alpha.18 itself no longer hits this.
- `code_impact` is still slower than on beta.17 (#730, O).
- Replacing a whole checkout directory while SemSource runs leaves the watch on
  the old one (#751, F). A type that implements another repository's interface
  without naming it is not linked (#740, Backlog).
- Beta.18's other open items are unchanged; see its section below.

## v1.0.0-beta.18: The Inventory Question

The ninth SemEngine release. It carries milestone L: an agent asks what a
change touches across code, docs and specs, and gets a list it can trust. The
tag, the mini's move to it and the scorecard regrade on it are recorded on
#674. The SemEngine pin is unchanged from beta.12 to beta.17: `v0.1.0-alpha.8`
plus untagged commit `b4def72`. `go.mod` adds one direct dependency,
`golang.org/x/tools` v0.52.0, for Go's package loader.

**Move to it with a clean reseed, not in place.** Entity IDs keep their form,
the composition generation stays at 7, and nothing refuses a kept store. The
reason is which declaration a name binds to (#718). Earlier betas stored edges
from a type-parameter name, a Go receiver or a Go signature to an unrelated
declaration of the same name. SemEngine keeps a predicate that a new payload
omits, and the first index after a start does not reconcile, so some of those
edges survive an upgrade until their file is edited. Beta.18 also starts
following Go receiver, parameter and result edges, so a kept store would serve
old wrong ones as dependents.

- **How to reset.** Follow items 1 to 3 of the
  [beta.13 adoption note](docs/integration/beta13-adoption-note.md), reading
  beta.18 for every `beta.13` in its recipe: the checkout, the image check and
  the image you name. Put every source you want to keep in the mounted config
  file, remove only the project's `nats-data` volume, start again, and wait
  for `/source-manifest/status` to report `phase: "ready"` and
  `index.ready: true`.
- **Re-resolve every saved entity handle.** The fresh store mints a new
  platform identity, the second segment of every entity ID.
- **Coming from beta.12 or earlier,** the same single reset is enough. Read the
  client changes in the adoption notes you skipped.

**The image and the first index cost more.** The runtime image carries the Go
toolchain and a C compiler, because ast-source now runs the `go` command on
each Go module it indexes. In the trial (#712, one run each) the image grew
from 77.6 MB to 708 MB, `phase: ready` moved from 82 to 144 seconds, and the
container's own layer grew by 2.49 GB of build and module caches while
seeding. Plan disk for that. The `go` command downloads each module's
dependencies. `GOPROXY`, `GOPRIVATE`, `GONOSUMDB` and `GOMODCACHE` pass through
the repository's Compose file, and private modules also need git credentials in
the container. There is no switch to turn the checker off.

- **Go's type checker links uses at ingest** (#712, OpenSpec
  `go-type-checked-uses-trial`). In a package that type-checks, `calls` and
  `implements` come from the checker, and a new `uses` edge records every other
  use: a constant in a body, a type built in a body, a function passed as a
  value. `code_impact` lists those as `used_by`. Edges the older hand resolver
  guessed and the checker does not confirm are dropped there. A package that
  does not load or check keeps its hand-resolved edges, with one WARN per
  pass, and nothing fails; offline, that is every module whose dependencies are
  not cached. Each Go answer's note says which of the two answered. A watched
  edit re-checks its own package only, so code in another package can point at
  the wrong target until it is edited or reindexed. This closed #671, #702 and
  #703.
- **Type-parameter names and Go receivers bind correctly** (#718, OpenSpec
  `type-param-binding`). A type parameter (`T` in `type Box[T any]`) no longer
  links to a declared type `T`, in Go, Java, TypeScript and Python. A bare Go
  type name binds to its own file first, then to the one declaration in its
  package under the same build constraints, and otherwise gets no edge. A Go
  type's methods, and the functions that take or return it, are now its
  dependents (`receiver_of`, `parameter_of`, `returned_by`). Java and Python
  still store such edges, but the code tools do not follow them (#717).
- **Exported Go struct fields are entities** (#705, OpenSpec
  `go-field-entities`). `code_impact SourceRoots` finds the config field and
  the code that reads it. Only exported, named fields of top-level structs get
  one, and only the type checker links their uses, within one repository. The
  IDs are new (type segment `field`). A lookup of a common name such as `Name`
  now also returns the fields so named.
- **`code_search` finds Go string literals and struct tags** (#706, OpenSpec
  `go-literal-search`). Search `graph.query.entity` or `json:"index_interval"`
  and the symbols holding exactly that text follow the name hits. The match is
  whole and case-sensitive. Each symbol keeps up to 64 distinct values of 1 to
  200 bytes. The lookup added 0.42 to 0.52 seconds to a search on the mini, and
  about 0.9 for a very common value. If it fails, the search fails.
- **`code_impact` no longer claims a list is whole** (#670, #711, OpenSpec
  `dependents-coverage-table`). `dependents.complete` is `true` only when the
  read was healthy and a test shows the index records every use for that
  language and kind. No kind qualifies yet, so **every answer says
  `complete: false`**. A client that waited for `true` must stop doing so;
  page with `next_offset` and read `note`.
- **TypeScript path aliases resolve** (#704, OpenSpec `ts-path-aliases`).
  Imports through `compilerOptions.paths` of the nearest `tsconfig.json` or
  `jsconfig.json`, or through SvelteKit's `$lib`, now link to their file.
  `extends` is not followed, and a moved `lib` directory is not read.
- **OpenSpec capability specs are indexed** (#640, OpenSpec
  `index-openspec-specs`). The default docs walk takes `openspec/specs` and
  still skips `openspec/changes`, which a watched source now also ignores.
- **A merged passage names every heading it holds** (#707, OpenSpec
  `merged-passage-headings`). Short sections folded into one passage appear in
  its title, joined with ` · `. Passage IDs are unchanged.
- **Status reports doc links** (#673, OpenSpec `doc-links-status`).
  `/source-manifest/status` and `source_status` carry `doc_links`, whose
  `state` is `pending`, `retrying`, `reconciled`, `gave_up` or
  `none_requested`. It covers sources indexed once (`watch: false`, and for
  code no `index_interval`), whose links land after `ready`. `phase` keeps its
  meaning.
- **Scorecard, on the released image.** On the inventory's 52 key entries (set
  2005), SemSource finds **42 with 0 wrong assertions**; `grep` plus `gopls`
  finds 43 with 0 wrong. SemSource's answers cost 138,971 bytes against 63,590.
  Beta.17 scored 10 of 52 with 6 wrong on set 2002, which asked the same key
  with fewer SemSource calls, so part of the gain comes from better questions.
  Relationship is 4/7 and dogfood 33/36, both unchanged
  ([regrade](scripts/scorecard/results/SUMMARY-beta18-regrade.md)).
- **A repository that needs a newer Go than 1.26.11 is not type-checked**
  (#729). The image never downloads another Go version, so every package in
  such a repository keeps hand-resolved edges, and its answers' notes say so.
  SemEngine's `main` is one: it needs 1.26.12.
- **`code_impact` is slower** (#730): 5 to 7 seconds on the two relationship
  questions that use it, against 1 to 2.4 on beta.17.
- **Known open items** (states checked 2026-12-15, all open). Type-checked uses
  beyond Go, and Java and Python signature binding (#717, O); cross-repository
  calls for Java and TypeScript (#682, O); the relationship band's remaining
  misses (#683, Backlog); following a value through a table row or field (#715)
  and a TypeScript consumer to its Go route (#708), both Backlog: ideas. An
  exact literal lookup reads every holder in its partition until SemEngine
  offers an index for it (C360Studio/semengine#1001). Carried from beta.17 with
  the same placement: #662, #611, #625, #630, #635, #647, #648, #585, #562
  (Backlog); #626, #627, #567 (F); #628, #629, #636, #643 (H3); #595 (F2);
  #638, #639 (Backlog: ideas); C360Studio/semengine#899.
- **Evidence.** The acceptance proofs are the per-PR tests and gates. For #712,
  gopls v0.20.0 reported all 78,544 edges the checker emitted over three
  repositories
  ([trial report](scripts/scorecard/results/SUMMARY-712-go-uses-trial.md)).

## v1.0.0-beta.17: One-Shot Sources Link

The eighth SemEngine release. It carries one fix, #660 (PR #661; OpenSpec
`one-shot-relationship-links`), found by the beta.16 regrade (#657, PR #659):
a source indexed once got neither of milestone K's links. A Go caller linked
across repositories only if the target's declaration view existed when the
caller's only walk began, so with parallel seeds none did, and `code_impact`
still answered `complete: true`. No pass ever linked its passages, so every
mention stayed in `unlinked_mentions`. The tag, the mini's move to it and the
scorecard regrade on it are recorded on #663. The SemEngine pin is unchanged
from beta.12 to beta.16: `v0.1.0-alpha.8` plus untagged commit `b4def72`.
`go.mod` and `go.sum` are unchanged.

**It upgrades in place from beta.16.** No entity ID changes, the composition
generation stays at 7, and nothing under `config/`, `cmd/` or `entityid/`
changed, so start the beta.17 binary or image on the existing storage. The
lifecycle request gains one optional field, `links_only`, which the sources
send to the staleness service; a request without it is handled as before.
There is no beta.17 adoption note. Coming from beta.12 or earlier, do the
[beta.13 reset](docs/integration/beta13-adoption-note.md) first, then move to
beta.17 in place. From beta.13 to beta.16, each later tag's in-place notes
apply too.

- **"Indexed once" (frozen, below) means** an AST source with `watch: false`
  and no `index_interval`, or a document source with `watch: false`, including
  those `add_source` creates with `watch: false`. An explicit `index_interval`
  makes an AST source swept. Watched and swept sources keep beta.16's
  triggers.
- **What a store gains, and when.**
  - *A fresh one-shot snapshot* gets both kinds of link during its first run,
    under the conditions below.
  - *A kept store whose sources are indexed once* gets them at the first
    beta.17 start. Such a source seeds again at every start, as before, so
    the re-link and the links-only request below run then, and at every later
    start. The seed still republishes without reconciliation.
  - *A kept store whose sources all watch or sweep*, such as the mini's,
    gains no link and no trigger: its links come from sweeps, watched edits
    and the 30-minute recovery, as in beta.16. It does see the longer
    `code_impact` note and the health status below.
  - *A mixed deployment*: only a frozen source sends the links-only request,
    but the pass it starts links every passage it lists, so a watched
    source's passage can link to code a frozen source just seeded before any
    watched edit or sweep asks.
- **A frozen Go path walks again when a peer's first view arrives late** (D1,
  D2). The event is another Go path in the same authority installing its first
  declaration view, after its first fully accepted pass, when this path's last
  walk did not see that view. The other path can be another source's, a
  sibling path of the same source, or one added at runtime. Marks made during
  the seed wait for it to end. Then one worker walks each marked path again,
  and loops while new marks arrive. A path whose walk saw every view, or that
  has no other path, walks once. A re-link publishes only when its walk
  resolved against what the seed did: the same parsed files and contents, the
  same files failing to parse, a root `go.mod` that is either confirmed absent
  (a caller with only nested modules re-links) or read and parsed without
  error, and every module, workspace and package input the re-link read, also
  read by the seed with the same value. It then republishes, reconciled, each
  file whose resolved calls changed, so the target the seed published for a
  call it now links goes (for a package function, for example, an
  `external:<import path>.<name>` target). Otherwise it publishes nothing,
  keeps the seed's call targets and view, and logs a WARN. A checkout edited
  after the seed refuses, for example, and so can a type declared in a file
  the walk never parses, such as one under `vendor/`. A frozen caller links to
  the first view it sees; a later change to that view does not re-link it. A
  file the re-link does not republish keeps what earlier publishes left on a
  kept store, as the beta.16 notes describe. Go calls only.
- **A frozen source asks for its doc links once its seed is visible** (D4).
  The event is the source's own seed settling in its publisher. It then lists
  its own systems every 30 seconds until, for every entity it offered, the
  graph holds exactly the values it offered of each link-relevant statement
  set it offered (per subject, predicate and source): a code entity's name,
  path, type, language, receiver, parent and package, and a passage's
  mentions. On a kept store, an earlier write of the same statement counts,
  and a set the new seed does not offer is not compared: graph-ingest keeps
  it. For example, a passage that mentioned `C` before the restart and now
  offers no mentions still holds `C`, is counted visible, and its link to `C`
  can stay. Once visible, it sends one links-only request, retrying a failed
  send every 30 seconds. If 30 minutes pass first, it sends nothing, enters
  the source's failing condition (a WARN, logged on entering it, with the
  count still unseen, which is zero when the statements were visible but no
  send was accepted) and reports degraded health, which stays after the
  statements are later applied.
- **The links-only pass** (D4, D5). The staleness service accepts a
  links-only request carrying only the org; a reason or any scope refuses it.
  The pass judges no entity, so a frozen source still never goes stale. It
  lists the whole authority and runs the doc linker over every passage it
  lists, whichever source wrote it, and counts only when two reads of the
  store's head around its listing are equal. All links-only requests share one
  retry:
  - A failed pass runs again 30 seconds later. Index lag alone, or a pass cut
    at the stop time, waits without entering the failing condition. Any other
    failure enters it at once, degrading the service's health: for example
    a listing the store wrote under, which is likely while other sources are
    still writing, a lookup error, or an authority larger than
    `max_entities`.
  - A success covers every request accepted before its pass left the queue.
    One accepted while it ran stays owed from its own arrival.
  - 30 minutes after the oldest request no success has covered, the service
    enters the failing condition and degrades its health, whatever is
    running; a later request does not postpone it. 30 minutes after the
    newest such request, retrying stops until another request arrives. The
    next successful lifecycle pass, ordinary or links-only, clears the
    service's condition.
  - The failing condition logs a WARN only on entering it. An alarm or a stop
    while the service is already degraded, for example after a lookup error,
    logs nothing more; health stays `degraded` until a successful pass clears
    it.
  - Per passage: it links at the first successful pass whose listing holds its
    mentions and their one live target. Each frozen source asks only once its
    own statements are listed, so a pass taken from the queue after the last
    of them asked lists what every one offered. A passage whose target comes
    from a source that never asked (its wait ran out) or a watched source not
    yet applied waits for a later pass. A pass writes each passage separately,
    so one that fails part way can leave some passages linked and others not.
    If no pass succeeds before retrying stops, the links stay unwritten until
    a later request; on a store where every source is indexed once, that is
    the next start.
- **Health shows the failing condition.** ast-source, doc-source and the
  staleness service now report component health `Status: "degraded"`, with a
  `LastError`, while their lifecycle failing condition is active. `Healthy`
  stays true, so readiness is unchanged. This applies to every deployment: a
  watched source's failing lifecycle trigger or a failing ordinary pass, which
  beta.16 reported only as a WARN, now shows there too.
- **Clients see one more sentence; nothing is added, removed or renamed.**
  `code_impact`'s `dependents.note` for a Go function or method seed, on every
  deployment, ends with "A caller indexed once may be missing if its walk
  began before the target repository’s declarations were available and its
  original checkout could not be verified for re-linking." (180 bytes with its
  leading space). `complete` keeps its meaning. No tool description changes.
- **Scorecard and the mini.** PR #659 moved the mini to beta.16 and regraded
  both bands on the released beta.16 image: dogfood 33/36, relationship 1/7,
  inventory 2/11, unchanged from beta.15, because both bands index each
  source once. That run found #660. The regrade on beta.17 is step 4 of #663,
  the run that should show #660's effect on R01, R02 and R07.
- **Known open items** (states checked 2026-12-09, all open). In Backlog: a
  links-only retry could leave health degraded after a covering success
  (#662). It was filed against the per-request retry that the shipped shared
  retry replaced; replayed against the shipped design, its two histories end
  with the link present and health `running`, and closing it is the owner's
  decision. Recorded in PR #661 without an issue: the re-link guard reads a
  scanned file other than a parsed `.go` file as unchanged when its size and
  modification time are (`// shortcut:` in `source/ast/golang/inputs.go`); a
  re-link counts its parse failures in `ErrorCount` again; and an ordinary
  pass's success clears the service's failing condition while links-only work
  is still owed. Carried from beta.16 with the same placement: #655, #611,
  #625, #630, #635, #647, #648, #585, #562 (Backlog); #626, #627, #567 (F);
  #628, #629, #636, #643 (H3); #595 (F2); #638, #639, #640 (Backlog: ideas);
  C360Studio/semengine#899.
- **Evidence.** The acceptance proofs are PR #661's tests (the re-link and its
  guard, the visibility wait, the shared retry's histories and a public
  `Stop`), non-destructive mutation checks with every mutant detected, and a
  live run on the mini in isolated compose projects, on images built from the
  branch rather than the released image, with the #657 one-shot relationship
  config. There all three re-links were accepted, all six sources requested
  the links-only pass, and the pass retried index lag for about 11 minutes
  before it linked 1,674 passages. R01's `code_impact` listed a SemSource
  caller with `linked_by: import_path_and_symbol`, and R07's
  `buildPayloadRegistry` nodes carried `mentioned_in`. Latency was not
  compared.

## v1.0.0-beta.16: Relationship Questions

The seventh SemEngine release. It carries milestone K, the work that answers
what a language server cannot: questions across repositories, languages and
kinds of thing (code, docs, config, commits). Language-server parity inside one
repository is a non-goal (#607); for Go structure in one checkout, use `gopls`.
The tag, the mini's move to it and the scorecard regrade on it are recorded on
#657. The SemEngine pin is unchanged from beta.12 to beta.15: `v0.1.0-alpha.8`
plus untagged commit `b4def72`. `go.mod` adds two direct dependencies:
`github.com/yuin/goldmark` v1.8.7 reads Markdown for doc mentions, and
`golang.org/x/mod` v0.42.0 parses `go.mod` files.

**It upgrades in place from beta.15.** No entity ID changes, the composition
generation stays at 7, and the config schema is unchanged, so start the beta.16
binary or image on the existing storage. There is no beta.16 adoption note.
Coming from beta.12 or earlier, do the
[beta.13 reset](docs/integration/beta13-adoption-note.md) first, then move to
beta.16 in place. From beta.13 to beta.15, each later tag's in-place notes apply
too.

- **#645 changed no published ID.** Code entities carry the system segment
  `SystemSlug(ScopedSystemSlug(project, version))`, which differs from
  `ScopedSystemSlug` alone when a long project and version are cut at the
  80-byte slug cap on a hyphen. The new `entityid.CodeSystemSlug` brings the
  staleness scope, the code tools' query scope and the source collision key in
  line with the IDs already published; neither slug function changed. A kept
  store whose project hits that cut is judged by the staleness pass again from
  its first pass, with no re-ingest.
- **A kept store gains the new facts only as SemSource re-ingests.** Nothing
  in storage is rewritten. The first boot of beta.16 republishes every file and
  passage, without reconciliation, as before.
  - *Doc-to-code links.* That boot gives each Markdown and AsciiDoc passage
    its mention strings (`source.doc.mention`, #620). The links themselves
    (`doc.link.mentions`) are written only by the lifecycle pass (#621), and
    boot runs none. A pass links passages across the whole authority,
    whichever source asked for it. The AST source asks at its first periodic
    sweep (`index_interval`), after each accepted watched create or edit of a
    code file, and every 30 minutes while it watches. The doc source asks only
    when a watched document is deleted or loses passages, so a passage whose
    mentions change while its document keeps its passage count waits for the
    next pass another trigger starts. A pass writes each passage's links
    separately, so one that fails part way can leave some passages linked and
    others not until the next successful pass. A passage with no links written
    yet shows none in `doc_context` or `code_context`.
  - *Cross-repository Go calls* (#587), on any store. Whether a call links
    depends on whether the other repository's declaration view is installed
    when the caller's file is parsed. The boot seed links it when the other
    repository's seed finished first. Otherwise the call has no edge to the
    other repository until an eligible parse of the caller sees that view: the
    caller's next periodic sweep, or an accepted watched create or edit of
    that file. What the earlier parse published instead depends on the call: a
    package function call can get `external:<import path>.<name>`, while a method
    call can get its spelled form or no target at all. A caller with neither
    `index_interval` nor watching stays without the edge until its file is
    parsed again.
  - *Statements beta.16 no longer emits.* A publish that does not reconcile
    adds statements and removes none. So a `calls` edge that #641 or #642 now
    refuses stays on a kept store, and a target that an earlier parse
    published for a call a later parse links across repositories (such as an
    `external:` target for a package function) stays on any store, beside the
    new answer. Each goes only once a reconciled publish of the entity that
    emitted it succeeds. A periodic sweep requests one for a file whose
    content or resolved call targets differ from what this run last published
    there. An accepted watched create or edit requests one directly, even for
    a rewrite with unchanged bytes, the first time after startup. The boot
    seed never reconciles. A fresh store inherits no beta.15 edges.
- **Clients see new relation roles, fields and notes; nothing is removed or
  renamed.** `doc_context` gains the relation role `mentions` and the field
  `unlinked_mentions`; `code_context` gains `mentioned_in`; `code_impact`
  dependents gain `linked_by` on a caller from another repository and new or
  longer `dependents.note` text; `did_you_mean` suggests fewer names; and
  `graph_search` can join several values of one fact in `properties`. Each is
  described below. The `code_context` and `doc_context` tool descriptions name
  the new fields, and `tools/list` is 10,141 of its 10,240-byte budget.

- **Go calls into another indexed repository link to its symbol** (#576,
  #581, PR #587; OpenSpec `go-cross-repository-call-edges`). Each Go path
  publishes a read-only view of the declarations its index admitted, installed
  only after a pass the publisher fully accepted. A call in another path under
  the same authority, as a package function or as a method through fields and
  typed locals, links to the exact ID that view admitted, once its qualifier
  binds through exactly one import and its module path has exactly one
  eligible owner. There is no second ID builder, alias or writer. A
  `code_impact` caller from another repository carries
  `linked_by: import_path_and_symbol`. Go calls only; other relations and
  languages are not linked across repositories.
- **The Go local fallback honours a covering `replace` or a `go.work`**
  (#641). An import the caller's `go.mod` replaces, or any import under a
  `go.work`, gets an in-repository ID only when its package is directly in the
  caller's module, whether or not another repository is registered. The ruled
  cost: a call into a nested module replaced with its own directory, or reached
  through a `go.work`, is `external:` in single-source deployments too.
- **The Go function lookup binds a qualifier by its declared package name**
  (#642). It refuses a pick that the import provably does not bind (an
  unaliased import declaring another name, an import other than the one an
  alias names, a blank or dot import). A refused call keeps its spelled form
  and gets no edge; the parity corpus loses 11 wrong answers across 7 trees.
- **Doc passages link to the code they mention** (#608, #620, #621, #622;
  OpenSpec `doc-code-mention-links`). A passage records up to 64 mentions:
  inline code spans of identifier or path form, in Markdown and AsciiDoc, and
  relative link targets: Markdown links, and AsciiDoc `link:`, `xref:` and
  `<<...>>` targets. Code
  blocks, literal blocks, prose and `.txt` documents give none. The lifecycle
  pass is the only writer of links: a mention links to the one unmarked code
  entity whose name and every written qualifier match, first in the passage's
  own system, else across the authority, after a complete index lookup
  confirms it. An ambiguous name stays unlinked. `doc_context` shows a
  passage's links as `mentions` and `code_context` shows them as
  `mentioned_in`, in the relations facet only, so `code_impact` neither walks
  nor counts a passage. A link is hidden both ways while either end carries a
  stale marker. With relations asked for, `doc_context` lists each passage's
  `unlinked_mentions`, marked `complete: false` when a lookup was incomplete.
- **`code_impact` says what a Go seed's dependents can omit** (#605, #637,
  #641). `complete` keeps its meaning; only the `dependents.note` text is new.
  A Go function or method note says uses as a value and calls in
  package-level initializers are not linked, and that callers in another
  module can be missing under a `go.work` or a covering `replace`. A Go struct
  or named type note says only type declarations and package-level variable
  and constant types in the same module link to it. The Go interface note's
  last clause now reads "references in function signatures and bodies".
- **A miss suggests only names the same request would answer** (#606). On
  `code_context`, `code_callers`, `code_callees` and `code_impact`,
  `did_you_mean` leaves out the spelling that missed, a name only removed code
  (`symbol_removed`) carries, a name outside the request's repository, and one
  the code lens would route as a path, handle or query. `search` is unchanged.
- **`graph_search` shows every value of a multi-valued fact** (#385): every
  distinct value, sorted and joined by ` | ` in the existing `properties`
  string, under the existing caps.
- **Scorecard, tests and docs.** The grader and the first-hit ranker read
  `code_impact`'s `dependents` block (#598, #618), so dogfood totals from
  `questions.json` version 8 and OSH totals from version 1004 do not compare
  with earlier ones. A multi-repository relationship band (#610) runs the
  inventory question both ways against `grep` and `gopls`. `code_changes`
  compares two values of a source's `version` setting; git tags are not
  versions (#609). Two flaky tests are fixed (#632, #651), and harness work
  pins ateam v0.4.18 (#612).
- **Known open items** (states checked 2026-12-09). In Backlog: a Go type's
  dependents omit functions that take, return or build it (#655); a function
  used as a value has no dependent edge (#611); two refs of one remote
  repository share a checkout, so tag-to-tag `code_changes` needs separate
  local checkouts (#625); the module cache misses a `go.mod` rename that keeps
  its size and mtime (#630); the doc linker's exact-case decision (#635);
  `lifecycle_scope.go` has no production caller (#647); the inventory script's
  reply check (#648). Doc mention limits: #626 and #627 (milestone F), #628
  and #629 (H3). Lifecycle pass follow-ups #636 and #643 (H3). The
  relationship band's first result found #638, #639 and #640 (Backlog: ideas).
  Carried from beta.15: C360Studio/semengine#899, #595 (F2), #585 and #562
  (Backlog), #567 (F).
- **Evidence.** The acceptance proofs are the PR-level tests: PR #587's
  two-repository acceptance, the `TestFunctionParity` exceptions for #641 and
  #642, the end-to-end tests `TestE2E_LifecyclePassLinksDocMentions` and
  `TestE2E_DocCodeLinksReadBothWays` over the binary, and non-destructive
  mutation checks on each PR. The relationship band's first result, on
  released beta.15, is the baseline: 1 of 7, and 2 of 11 inventory entries
  against 11 of 11 for `grep` and `gopls`. The regrade on beta.16 is step 4
  of #657.

## v1.0.0-beta.15: Removed Symbols Go Stale

The sixth SemEngine release. It carries one fix, #458 (PR #594), found on the
mini as #593, and is cut so the scorecard regrade (#387) runs on it. The tag is
recorded on #387. The SemEngine pin is unchanged from beta.12 to beta.14:
`v0.1.0-alpha.8` plus untagged commit `b4def72`.

**It upgrades in place from beta.14.** No entity ID changes, the composition
generation stays at 7, and the config schema is unchanged, so start the beta.15
binary or image on the existing storage. There is no beta.15 adoption note.
Coming from beta.12 or earlier, do the
[beta.13 reset](docs/integration/beta13-adoption-note.md) first, then move to
beta.15 in place. From beta.13, beta.14's in-place notes apply too.

- **Symbols already removed on a kept store are marked once their stored
  parent stops listing them.** The first boot republishes every file without
  reconciliation. A file or class that still declares at least one member
  carries `contains`, which replaces its stored list, so a later staleness pass
  marks every symbol it no longer lists. A file or class that lost its last
  member while SemSource was down carries no `contains` at all, so its old
  list is kept and its removed symbols still read as live until a reconciled
  publish of that file, such as its next watched edit (the known gap in
  `entity-publish-integrity`). To check one, make a
  watched edit to the affected file, then look for `symbol_removed` after the
  next pass. Boot itself runs no pass: the first comes with the first periodic
  sweep (`index_interval`), the first watched edit, or the 30-minute recovery
  pass while watching. A source with neither watching nor `index_interval` is
  not re-judged. A pass that read the graph before the republish applied is
  corrected by the next one.
- **Clients see one new stale reason and fewer stale answers.**
  `entity.lifecycle.stale` can carry `symbol_removed`; no field is added,
  removed or renamed. The results that leave such a symbol out are described
  below; a name that only matches removed code now reads as not found.

- **A symbol removed from a file that still exists is marked stale** (#458,
  OpenSpec `symbol-removed-staleness`, owner ruling 2026-12-07). The staleness
  pass follows a code symbol's declared parents (`belongs`) up to its file. A
  parent that no longer lists it in `contains` gives it, and everything under
  it, the new reason `symbol_removed`, replacing a filesystem reason it already
  carried. A complete chain of parents that list their child makes it live
  again and clears any marker except `source_removed`. A parent missing from
  the pass, or a cycle, changes nothing. If the file later goes missing, the
  symbol takes the filesystem reason. Files, folders and repositories keep the
  path rule. Nothing is retracted and no new state is stored; the symbol comes
  back live if the code returns.
- **Edits are re-checked right away, with a 30-minute backstop.** A watched
  create or edit runs the pass once the publisher settles. While watching, a
  recovery pass runs every 30 minutes whatever `index_interval` is.
- **`code_impact` and the exact symbol matches leave a removed symbol out.**
  `code_impact`'s dependents (entries and `total`) and the exact symbol seeds
  of `code_context`, `code_callers`, `code_callees` and `code_impact` exclude
  entities marked `symbol_removed`. Other stale reasons keep today's
  visibility: a symbol whose whole file was deleted stays findable and ranked
  lower. A full handle still resolves either, and search keeps ranking stale
  entities lower, as before.
- **Known open items.** Callers/callees relations and impact counts computed
  inside SemEngine can still include a removed caller
  (C360Studio/semengine#899). C++ namespace and class members declare no
  parent, so they stay on the path rule (#595). Cross-repository linking
  (#576, #581) is still deferred to milestone F, and beta.14's other known
  items (#585, #562, #567) stand.
- **Evidence.** The acceptance proofs are PR #594's tests: the staleness pass
  repros, a parser guard over all seven languages, the reader tests, and two
  integration tests on the ast-source and graph stack, one of which reads the
  answer through code-context's exact lookup over NATS, plus non-destructive mutation checks and the Tier 0 known-answer corpus
  (`deleted_query_visibility` included). The post-release mini check is task
  4.2 on #458.

## v1.0.0-beta.14: Dogfood Fixes

The fifth SemEngine release. It carries the fixes from dogfooding beta.13
(milestone J) and is tracked on
[#579](https://github.com/C360Studio/semsource/issues/579). The SemEngine pin is
unchanged from beta.12 and beta.13: `v0.1.0-alpha.8` plus untagged commit
`b4def72`.

**It upgrades in place from beta.13.** No entity ID changes, the composition
generation stays at 7, and the config schema is unchanged, so start the beta.14
binary or image on the existing storage. There is no beta.14 adoption note.
Coming from beta.12 or earlier, do the
[beta.13 reset](docs/integration/beta13-adoption-note.md) first, then move to
beta.14 in place.

- **New Go edges appear on the first boot.** The initial index republishes
  every file without reconciliation, and SemEngine applies each entity's
  payload per predicate: a predicate the payload carries replaces that
  entity's previous values, and a predicate it omits keeps them until a
  reconciled publish of that entity, such as its file's next edit. New `calls`
  and `implements` facts therefore arrive on the first boot.
- **A few facts can drop out, and a kept store may hold them.** Some files
  beta.13 read as unconditional are now build-constrained (below): for
  example, one that imports cgo through a raw-string or escaped path, or a
  production file named like `override_linux_test.gen.go`. Their declarations
  no longer count as evidence, so an `implements` edge, a method call or a
  type reference that only they supported is no longer produced. The type's
  `implements` list can come out empty, a call can be kept as its literal text
  or dropped, and the type reference can become an external marker. Under the
  rule above, the old value goes on the first boot when that entity's payload
  still carries the predicate, and otherwise stays until a reconciled publish
  of the entity. This can happen wherever beta.14 newly classifies a
  supporting file as build-constrained; a fresh store has none of them.
- **Clients see one additive field.** A Go interface's `dependents` object can
  carry `note` (#575, below). Nothing is removed or renamed.

- **Go method calls on typed locals produce caller edges** (#577, OpenSpec
  `go-local-receiver-call-edges`). A short-declared local initialised by one
  call to a package function now types its method calls, in production code and
  tests. The function can be in the same package or in an in-repo import that
  exactly one import of the caller's file binds. It must be declared once,
  unconstrained and non-generic, and return a named type at the local's
  position. In a same-package internal test, `c := tc.c`, with `tc` an
  explicitly typed parameter, types `c` too. The method resolves against
  production declarations. On semengine the acceptance resolved all 13
  sites #577 named and added 68 production edges (38 same-package, 30 imported),
  with 0 dangling and no real edge removed. External test packages type no
  local, and other local initialisers stay dropped.
- **Build-constrained files are classified as go/build does** (part of #563,
  in #577's PR). A trailing `_test` is dropped before the GOOS/GOARCH suffix
  check, so `helper_linux_test.go` is Linux-only, and a raw-string or escaped
  `import "C"` counts as cgo. #563 stays open for its method-edge test.
- **`code_impact` lists test-file implementers of a Go interface** (#588,
  OpenSpec `go-test-implementers`). A type declared in a same-package internal
  test file gets `implements` edges by the Go rule, shown under
  `implemented_by` with `test: true`. Its candidates also include the direct
  importers of its package, which reaches, for example, a `message` test type
  implementing `graph.Graphable`. A test type or method declared twice or in a
  constrained file gives no edge. On #589's acceptance corpus no production
  `implements` edge changed. Importers are discovered once per module per seed or sweep walk;
  Go's `ParseDirectory` took a median 21–27% longer across #589's three
  acceptance comparisons (2,798 to 3,376 ms, 2,471 to 3,126 ms, and 2,681 to
  3,344 ms).
- **A Go interface's `dependents` names what the index can omit** (#575,
  OpenSpec `go-interface-dependents-disclosed`). `code_impact` adds `note` to
  the `dependents` of a Go interface handle, including when the neighbours
  read fails. Since #588 it names external test packages and build-constrained
  files. The note is fixed per kind: it says what can be missing, not whether
  anything is for that interface. `complete` keeps its meaning, and no other
  seed carries a note.
- **Fixes that need no action.**
  - #490: the image build retries a transient `go mod download` failure, with
    up to three attempts 5 s apart; a persistent failure still fails the build.
  - #573: the `ast-source` partial-enqueue test no longer refuses on a 1 ms
    timer under load.
- **Known open items.** Callers in another indexed repository are not linked
  (#576, #581; deferred to milestone F). On the mini, `source_status` showed the new
  `head_commit` and `last_fetch_at` only 20–30 s after the fetch, while the
  graph already answered within 8.4 s of it (#585, one measured fetch), so an
  agent reading them can under-report freshness. Go method edges can still be
  misattributed when two files fold onto one ID (#562), and concurrent local
  checkout changes can be observed out of step (#567).
- **Evidence.** The acceptance proofs are the per-PR tests and gates, with the
  semengine acceptance runs on PRs #586 and #589. The mini, on released beta.13
  (#544), follows `main`: semsource commit `51f250b` (PR #584) answered in
  `code_context` 4 m 38 s after it landed, 4 m 29.6 s of it waiting for the
  5 m git poll and at most 8.4 s for the index (#544, DoD 3).

## v1.0.0-beta.13: Critical Dogfood Fixes

The fourth SemEngine release. It carries the fixes from dogfooding beta.12
(milestone I) and is tracked on
[#543](https://github.com/C360Studio/semsource/issues/543). The SemEngine pin is
unchanged from beta.12: `v0.1.0-alpha.8` plus untagged commit `b4def72`.

**It cannot be upgraded in place.** Upgrading from beta.12 means resetting
SemSource's own NATS storage and re-ingesting on the beta.13 binary. The
[beta.13 adoption note](docs/integration/beta13-adoption-note.md) has the
Compose recipe: check the rendered model with `docker compose config`, build or
pull beta.13 and validate the mounted config file before anything is removed,
then remove only the `nats-data` volume (`down -v` would also take the Caddy
and clone volumes) and start again. Consumers should read it first.

- **Every saved entity handle must be re-resolved.** The fresh store mints a
  new platform identity, the second segment of every full local entity ID, so
  a handle saved before the reset misses afterwards even when its other
  segments are unchanged.
- **Some git branch instances changed** (#558). The branch name is now read
  with `git symbolic-ref` instead of `git rev-parse --abbrev-ref` plus
  `strings.TrimSpace`: Git no longer abbreviates a branch whose short name is
  ambiguous with another ref to `heads/<name>`, and whitespace at either end of
  the name is no longer trimmed. For example, `main` with a tag `main` moves
  from `heads_2fmain` to `main`, `origin/release` beside a remote-tracking ref
  of that spelling from `heads_2forigin_2frelease` to `origin_2frelease`, and
  `release` followed by U+00A0 from `release` to `release_c2_a0`. An ordinary
  branch and a detached HEAD keep their instances. IDs are never aliased or
  rewritten, so a kept store would hold both.
- **The reseed clears every old false Go call edge.** Beta.12 linked `a.b.M()`
  to an unrelated package function named `M` (#532). On a kept store some of
  these would survive: the initial index republishes without reconciliation,
  so a caller left with no call keeps its old `calls` fact until a later
  reconciled edit, while a caller with a real call loses the false one. New
  caller and implementer edges (#532, #533) appear on the first boot either
  way.
- **Put runtime-added sources in the mounted config file first.** They live in the
  retained configuration, which the reseed empties with the rest of NATS. A
  store kept anyway loses them too: the composition generation moves from 6 to
  7 (#540), so the first beta.13 boot replaces the retained configuration with
  the file's, and the existing newer-file rule deletes retained-only
  components the file does not declare. The file also wins the other way: a
  source the file declares but that was disabled at runtime comes back on, so
  remove it from the file first if it must stay off.
- **MCP discovery returns headings by default** (#539, below). A
  `code_search` or `doc_context` search that needs node bodies passes
  `bodies: true`; those are the only two tools that take it. An exact handle
  passed to MCP `doc_context` still returns its body.
- **`code_impact` nodes no longer carry `relations`** (#534, below). A client
  that read `nodes[].relations` reads the paged `dependents` object instead.

- **A remote repo source follows its remote** (#540, OpenSpec
  `remote-repo-follows-upstream`). Each poll of a source configured by URL
  fetches and fast-forwards its checkout, so a pushed commit produces the git
  change event within one poll; how soon each index built from the checkout
  becomes queryable is not bounded by this change. Before, the checkout stayed at
  the boot pull until a restart. A failed fetch counts on the source's
  `error_count` every poll and logs one `Warn` when it starts failing and one
  `Info` when it recovers. A repo source's `poll_interval` now reaches its git
  source, which polled every 60 s whatever was declared.
- **A commit landing during startup is published** (#549, OpenSpec
  `git-watch-starts-from-seed`). A git source's first poll now compares
  against the HEAD its startup ingest built from, so a commit made or pushed
  between that ingest and the watch start produces its git change event within
  one poll instead of waiting for the next commit. Starting the watch no longer
  contacts the remote: a remote that is down at that moment is a counted,
  retried poll failure, where before the source ran with no poll loop until a
  restart.
- **`code_changes` reads only the two versions it compares** (#535, OpenSpec
  `versiondiff-scoped-enumeration`). A version diff lists only the two
  version-scoped systems instead of every entity in the deployment, so an
  unknown project answers after at most two empty listings instead of running
  into the 30 s deadline; a very large version can still use most of it. When a
  version has nothing indexed, the note names the configured versions to retry
  with: versions are a source's `version` setting, never git tags or commits.
- **MCP read tools name and scope a repository** (#529, OpenSpec
  `mcp-read-tool-contract`, specified in #542 for this item and the next two).
  Every `code_search`, `code_context`, `code_impact` and `doc_context` node with
  a handle, and every `graph_search` match, carries
  `repository`: the source system of its entity ID, for example
  `github-com-c360studio-semsparql`. Those four tools take an optional
  `repository` argument with the same value, which limits where the question
  starts. It is applied before the engine keeps its 40 best candidates, so a
  `Start` ranked 41st overall is still found in its repository. Dependents in
  other repositories are still named. An unknown repository (an explicit empty
  value included), or one sent with a `scope`, is refused as `invalid_request`;
  the unknown-repository refusal lists the configured source systems. The HTTP
  `code-context` and `doc-context` routes take the same field. Requests without
  it are unchanged.
- **`code_impact` pages every direct dependent, production first** (#534, OpenSpec
  `mcp-read-tool-contract`). Each resolved symbol's direct dependents come back in
  `dependents`, keyed by its handle, one entry per distinct role and dependent
  handle: production code before tests, then by repository, path and line,
  each with `role`, `path`, `line`, `handle`, `repository` and `test`. `code_impact` takes `offset` and `limit` (1-100,
  default 25), `next_offset` names the next page, and `complete: false` says a
  read left a dependent out. There is no cutoff: dependents are hydrated in
  batches of at most 50, so a symbol with thousands of callers still pages.
  `code_impact` nodes no longer carry the 12-per-role `relations`. The HTTP
  `code-context/impact` route answers as before unless a request carries a
  `dependents` page.
- **`source_status` shows how fresh each repository's graph is** (#541, OpenSpec
  `source-status-freshness`). Each `git-source-*` entry on `source_status` and
  `/source-manifest/status` reports `head_commit`, the full SHA its states were
  last built from and handed to publication, and, for a source configured by
  URL, `last_fetch_at`. A failed poll sets `last_error` (`WATCH_FAILED`, with
  the cause) until a poll succeeds. `status.phase` keeps its meaning.
- **MCP discovery returns headings unless asked for bodies** (#539, OpenSpec
  `mcp-read-tool-contract`). MCP `code_search` and `doc_context` take `limit`
  (1–50, default 20) and `bodies`; a search without `bodies` keeps each node's
  name, path, lines or section, handle, and every truncation and failure
  signal, but not its body. Pass `bodies: true` for the beta.12 reply. Exact
  reads differ: a node's full handle passed as the query answers that one
  entity. MCP `doc_context` returns a passage handle's body with `bodies`
  omitted and only `bodies: false` suppresses it; MCP `code_context` has no
  `bodies` option and returns the body, as do the HTTP `code-context` and
  `doc-context` routes. A body that cannot be read leaves `body_reason`.
- **Go method calls produce caller edges** (#532, OpenSpec
  `go-method-call-edges`). No Go method call produced an edge before, though
  the coverage contract claimed method calls. A call on the enclosing receiver or an
  explicitly typed parameter, including through fields declared on its type, now
  links to the method when the method is declared directly on that type in the
  same package or an in-repo import. A call through an interface, a promoted
  method, a local variable, a generic function or type, or an external type
  still gives no edge, and `code_impact`'s description says so. `a.b.M()` and
  `f().M()` no longer link to an unrelated package function named `M`. On
  SemEngine's own repository this gives 2,365 method edges, none dangling.
- **Go interfaces carry `implemented_by`, partially** (#533, OpenSpec
  `go-interface-implementers`). A concrete named type gets an `implements` edge
  to an in-repo interface, in its own package or one its package imports, when
  it declares each of the interface's methods directly and every parameter and
  result type is a supported form that compares equal: a named type declared
  once, a predeclared type, a type behind an explicit alias or an in-repo
  package name, or a slice of one of those. Pointers, maps, channels, function
  types, variadics and unaliased external types such as `context.Context` give
  no edge, so a type with `P(*Box)` or `Start(ctx context.Context)` is not
  matched; nor are embedding, type sets, generics or build variants. An empty
  `implemented_by` is not proof that an interface has no implementers. A
  package-qualified type reference (`pkg.Type`) in a field, `var`, alias,
  embed, parameter or result resolves to its in-repo definition when the
  package declares the name once in a published file every build compiles, so
  some cross-package `referenced_by` is filled in too. The exact coverage is in
  `docs/design/code-edges-by-language.md`.
- **Fixes that need no action.**
  - #557, #561: CI apt installs recover from a stalled or orphaned `apt-get`
    and install from a cached archive; the NATS test container retries a slow
    start.
  - #569: the git freshness tests wait for the watcher to stop before their
    temporary directory is removed.
  - Also internal: CI end-to-end ports moved out of the ephemeral range (#531),
    the mini dogfood deploy defaults to the released beta.12 image with LAN
    agent access (#528), and ateam is pinned at v0.4.13 (#538).
- **Known open items.** When the remote is rewound or diverges from the
  checkout, as after a force-push, each poll fails while the checkout cannot
  fast-forward to the upstream tip; the poll recovers by itself once the
  upstream tip again contains the checked-out commit. Per-branch git sources of a
  multi-branch repo read a local worktree and do not fetch. An edit that changes
  only an interface leaves stale `implements` edges until the next periodic
  reindex. Go method edges can be misattributed when two files fold onto one
  ID (#562), and a raw-string cgo import is not treated as conditional (#563).
  Concurrent local checkout changes can be observed out of step (#567).
- **Evidence.** The acceptance proofs are the per-PR tests and gates. The
  move of the mini to the released beta.13 image, with a check that its sources
  follow `main`, follows the tag (#544).

## v1.0.0-beta.12: Dogfood Hardening

The third SemEngine release, on SemEngine `v0.1.0-alpha.8` plus three graph-index
fixes, pinned at untagged commit `b4def72` (#428, #437). It carries the
fixes from dogfooding beta.11 (#391) and is tracked on
[#408](https://github.com/C360Studio/semsource/issues/408). Like beta.11 it
cannot be upgraded in place. Consumers should read the
[beta.12 adoption note](docs/integration/beta12-adoption-note.md) first.

- **A third clean storage break: config-file, git, document and media IDs.**
  Config dependency and image IDs no longer carry a version or tag (#393). A
  version bump updates one entity in place, several versions or tags in one
  manifest fold into one entity with multi-valued facts, and a Gradle
  `:classifier` or `@ext` stays in the ID so a jar and its natives variant
  remain two entities. Git commit IDs carry the full SHA (#453). Document,
  passage, git author, git branch and media instances use a reversible
  encoding, so names that differ only in punctuation no longer share an entity
  (#455). Media IDs come from the file's path rather than its content, and
  deleted media files and keyframes an edit drops are marked stale (#454). IDs
  are never aliased or rewritten, so upgrading from beta.11 means fresh NATS
  storage, an emptied media `file_store_root`, and a re-ingest:
  `docker compose down -v`, then `docker compose up -d`. Code and url IDs are
  unchanged.
- **The `streams` config key is removed** (#395). A `semsource.json` that sets
  it fails to load with `unknown field "streams"`. `graph_stream` replaces it:
  `{"posture": "durable"|"ephemeral", "max_bytes": <optional>}`. Subjects,
  workqueue retention, discard `new`, the one-hour age bound and one replica are
  fixed for both postures.
- **GRAPH uses file storage by default.** Under `durable`, a NATS restart no
  longer loses facts that were published but not yet applied; `ephemeral` keeps
  beta.11's memory storage. An integration test restarts the same NATS container:
  graph-ingest applies every message after the restart under `durable`, and the
  messages are lost under `ephemeral`. Measured cost on an 8,439-entity
  self-seed: the median drain is +0.5 s (+3.8%) against `ephemeral`, on one
  machine with three seeds per posture and a run-to-run spread larger than the
  difference. A NATS server still holding the beta.11 memory GRAPH stream
  refuses boot on the storage drift; `docker compose down -v` (already required)
  or `nats stream rm GRAPH` clears it.
- **Config-file entities go stale with their manifest** (#393). Deleting a
  manifest marks every entity it declared stale and re-creating it clears the
  mark; this runs for `watch: true` sources only. A dependency a manifest stops
  declaring is kept and not yet marked stale
  ([#421](https://github.com/C360Studio/semsource/issues/421)).
- **Fixes that need no action.**
  - #399: a full GRAPH stream at boot no longer crash-loops; the manifest and
    predicate broadcasts retry in the background.
  - #400: a `repo` source's `index_interval` reaches its `ast` child.
  - #401: the periodic reindex skips unchanged folder and repo publishes.
  - #402: the core image is also tagged `v1.0.0-beta.N`, as the UI image is.
  - #405: ADR-0003 no longer says runtime add/remove republishes the manifest.
  - #406: an index backlog no longer overruns the stop deadline
    (semengine#768), and Compose gives semsource a 40 s stop grace period.
  - #403: a warm restart reaches `index.ready` in 3 min 24 s at about 42k
    entities, down from about 45 min (semengine#774).
  - #438: idle instances stop re-running staleness passes that never finish
    (#441, #448).
  - #439: a graceful stop at idle exits 0 (#448).
  - #481, #450, #451: publishers share one stop-flush cutoff, leaving 10 s of
    the 30 s stop to later components; a cancelled seed stops at once (#484).
  - #487: the remaining sources stop at the next entity once cancelled (#488).
  - #419: watched paths flush once they go quiet, capped at five delays.
  - #424: a config-file lifecycle pass retries on `revision_mismatch`.
  - #377: the fusion tools expose the substrate's `merge` answer.
  - Also internal: the `task verify` target (#410) and an image-source test
    fixture race (#412).
- **Source intake stays inside its trust boundary** (OpenSpec
  `source-intake-hardening`). A git source URL must be `https://host/path`,
  `ssh://[user@]host/path` or `git@host:path`; every other form, a URL with no
  scheme included, fails validation and every add route before git runs, and
  git commands end option parsing before the URL. `SEMSOURCE_GIT_TOKEN` is sent
  over https only, to the hosts in `SEMSOURCE_GIT_TOKEN_HOSTS` (default
  `github.com`), and a fetch carrying it no longer follows redirects. A symbolic
  link that resolves outside its source root is skipped in every walk and watch
  path, `source_roots` resolves links before comparing, and
  `POST /source-manifest/sources` requires `Content-Type: application/json`.
  A `git` or `repo` source at a subdirectory of a repository is refused instead
  of ingesting the enclosing repository's history (#507): register the
  subdirectory as `ast` and the top level as `git`. Over HTTP and MCP the
  repository's git data must also lie inside `source_roots`. Discovery at such
  a source reports `refused`, and the sources it discovered there earlier stop
  starting at the next boot.
  `semsource init` in a repository with no remote now records it by `path`
  instead of `url`, so such an install's git system slug becomes the directory
  name: it gets new commit, author and branch entity IDs and re-ingests its
  history once.
- **A git commit lists only the files it changed, within a bound** (#523,
  OpenSpec `git-commit-touches-bounded`). A shallow clone's first commit, whose
  parent git does not have, used to list its whole tree as touched; on
  semengine that overflowed NATS `max_payload` and held the manifest at
  `degraded`. It now carries no `source.git.commit-touches`, and neither does a
  commit with more than 1,000 changed paths or 262,144 bytes of path text; each
  carries one `source.git.commit-touches-omitted` (`shallow-boundary` or
  `over-limit`). A commit that lists touches lists all of them, as git stores
  them; a name that is not valid UTF-8, or holds a quote, backslash or control
  character, is written in git's C-quoted form (`"\376"`).
- **`SEMSOURCE_API_TOKEN` guards every HTTP route** (#504, OpenSpec
  `api-token-guards-every-route`). One check runs before routing, so status,
  the source list, code and doc context, version diff and GraphQL need the
  bearer header too; only `/health`, `/healthz` and `/readyz` stay open. The
  `/ws` export does not start while the token is set, including from retained
  configuration. The compose file now passes the token into the container (it
  never did) and its healthcheck sends it.
- **Known open items.** A stop that cuts off undelivered entities still exits
  1, by design; the next start reseeds them.
  The pin adds a `GRAPH_INDEX_RECORDS` bucket (about 1,980 B per entity) that a
  restart trusts: after hand edits, two processes on one store, or a NATS power
  loss, stop SemSource and delete that bucket before restarting (see the
  adoption note's "Index records and their reset").
  Marking a removed dependency stale is #421.
- **Evidence.** The acceptance proofs are the per-PR tests and gates. The
  scorecard regrade on the released beta.12 image (#387) and the dogfood
  measurement on the mini (#407) follow the tag.

## v1.0.0-beta.11: Identity Hardening

The second SemEngine release, on SemEngine `v0.1.0-alpha.8` (#378). Like beta.10
it cannot be upgraded in place. Published 2026-11-25 and tracked on
[#389](https://github.com/C360Studio/semsource/issues/389). Consumers should
read the [beta.11 adoption note](docs/integration/beta11-adoption-note.md)
first.

- **A second clean storage break.** Entity IDs change again and the GRAPH
  stream's retention changes, so upgrading from beta.10 means fresh NATS storage
  and a re-ingest: `docker compose down -v`, then `docker compose up -d`. IDs are
  never aliased or rewritten. The identity breaks since beta.10: one ID per code
  declaration (#329, then Python, C and C++ in #338); TypeScript
  `declare module` members keyed by their raw specifier (#340); config-file
  entities keyed by their declaring file (#348), one entity per same-coordinate
  declaration within a manifest with image IDs that hash the raw reference
  (#375), and POM `<module>` IDs that hash the raw name (#384). The
  [migration note](docs/migration/ast-entity-identity.md) covers the code IDs.
- **Configs whose sources share an entity-ID system no longer boot.** ast, docs
  and object-store roots (#349), media roots of one kind (#366), git sources
  (#354) and config-file roots (#348) that would mint IDs under one org and
  system are refused by `semsource validate`, `semsource run`, boot and runtime
  `add_source`. The error names both sources and the remedy. A persisted entry
  that blocks boot comes out with `semsource remove --manifest <instance>` while
  the service is stopped.
- **Substrate.** SemEngine `v0.1.0-alpha.8` at Tier 0. Tier 1 neural search was
  qualified on alpha.7 with semembed 0.2.1 (#327) and stays opt-in
  (`graph.semantic_search`). alpha.8 requires NATS `max_pending` 512 MiB: the
  bundled Compose NATS sets it (#357), and an operator running their own NATS
  must too (`configs/nats.conf`).
- **A GRAPH stream that drains.** GRAPH uses workqueue retention, so a message
  goes once graph-ingest has applied it (#160). A SemSource-only restart within
  the hour no longer refills the stream and leaves a large corpus `degraded`;
  the OSH warm-restart proof passed on #394's build (#388). A NATS server still
  holding the beta.10 stream refuses boot and names the retention drift. GRAPH
  is transport only, and external JetStream consumers on it are unsupported.
- **Re-ingest removes what a source stopped emitting** (#336). The ast, doc, url,
  image, audio, video, object-store and config-file sources opt in (#346, #384);
  git does not. It acts only on content the process knows changed, never on the
  first pass after a start.
- **Consumer contracts.** Natural-language resolves are refused as
  `not_enabled`, HTTP 501, when no search index runs, on every fusion verb and
  lens (#291). Source status gains a per-source `id_collisions` count (#329).
  Ast sources accept `index_vendored_js` (#329).
- **Evidence.** The acceptance floor is still the graded scorecard. After the
  AST identity change, Tier 0 on alpha.6 scored R1 36/36 rank-stable and OSH
  13/13, with every dogfood verdict equal to beta.10 (#324,
  [record](scripts/scorecard/results/SUMMARY-fix329-tier0.md)). The Tier 1 arm
  on alpha.7 with semembed 0.2.1 scored dogfood 33/36, OSH 13/13, setup03a's
  neural lane 72/72 and provider faults 15/15
  ([record](scripts/scorecard/results/SUMMARY-tier1-alpha7.md)). The regrade
  moved to the beta.12 image (#387).
- **Also in this tag.** Java calls inside anonymous and local class bodies no
  longer bind to the enclosing class (#339); AST folder `contains` sets stay
  complete under watch edits (#347); a git source keeps its configured URL when
  it re-ingests after a HEAD change (#350), and a failed re-ingest is retried
  (#355); media collision refusals name the media remedy (#369); the summary
  status no longer races on its degraded flag (#278).

## v1.0.0-beta.10: The First SemEngine Release

This is the substrate cutover from SemStreams to SemEngine
([ADR-0013](docs/adr/0013-substrate-cutover-to-semengine.md), tracked on
[#237](https://github.com/C360Studio/semsource/issues/237)). Unlike beta.9 it
cannot be upgraded in place. Consumers should read the
[SemEngine adoption note](docs/integration/semengine-adoption-note.md) first.

- **A clean storage break.** Entity IDs reorder to
  `{org}.{platform}.{system}.{domain}.{type}.{instance}` and SemEngine mints and
  retains the platform authority, so existing IDs are never aliased or
  rewritten. Upgrading means fresh NATS storage and a re-ingest from source;
  for Compose, `docker compose down -v` then `docker compose up -d`. SemSource
  refuses to boot over a populated `semstreams_config_<org>_<stem>` bucket. Do
  not delete that bucket by hand to get past the refusal.
- **Tier 0 on SemEngine `v0.1.0-alpha.6`, embeddings off.** Structural queries
  plus tier 0 word search (`graph-lexical`, on by default through
  `graph.lexical_search`). Neural search (Tier 1,
  [#234](https://github.com/C360Studio/semsource/issues/234)) and LLM community
  summaries ([semengine#485](https://github.com/C360Studio/semengine/issues/485))
  qualify separately, after the tag.
- **Consumer contracts change.** The `/ws` export, status figures, MCP
  `graph_search`, the fusion envelope (contract v2), disabled-capability errors
  (`not_enabled`, HTTP 501), runtime `add_source`/`remove_source` (applied after
  the next restart), and git credentials (`SEMSOURCE_GIT_TOKEN` only) change.
  A deployment that ran `main` with `git_token` in `semsource.json` before #309
  should rotate the token: the config bucket keeps earlier revisions.
  Tool names, the `graph.query.*` verbs SemSource serves, the
  `/source-manifest/status` readiness gate (`phase: "ready"`), and the GraphQL
  route do not. The table in
  [ADR-0013](docs/adr/0013-substrate-cutover-to-semengine.md#consumer-contracts-v100-beta9--the-first-semengine-tag)
  is the before/after list.
- **Evidence.** The acceptance floor is the Tier 0 graded scorecard, not "tests
  pass". On alpha.6: dogfood 32/36, OSH 12/13, R1 36/36 rank-stable, and the
  setup03a BM25 lane passing
  ([port ledger](docs/upstream/semengine-port-ledger.md)). On the released
  beta.10 image the verdicts and bytes match, but R1 is 35/36: two tail results
  of one correctly answered question swap with ingestion order (#324;
  [record](scripts/scorecard/results/SUMMARY-beta10-tier0.md)). The question sets are
  newer than the ones behind the beta.9 numbers above, so the two are not
  comparable.
- **Also in this tag.** Boot-time branch and submodule discovery with a
  restart-required signal (#216); `semsource.json` edits apply on a retained
  store through an operator `config_revision` (#266); `semsource add <type>`
  applies its flags or fails (#267); a source's staleness sweep touches only
  its own entities (#286); file-path queries in the code and docs lenses
  (#299); S3-compatible document sources (#203); honest delivery figures and
  loss-aware readiness (#195); the workbench image now builds arm64 natively
  (#219).

## Current Release-Candidate Shape

- **Graph-first ingestion** of code (Go, TypeScript/JavaScript, Java, Python,
  Svelte), Markdown/docs, config files, git/repo metadata, URLs, and media
  metadata by reference.
- **Governed SemEngine publishing** with deterministic 6-part entity IDs,
  source provenance, indexing intent, ownership bootstrap, and semantic envelopes
  on graph writes.
- **Agent-ready query surfaces**: MCP source tools, HTTP/NATS source manifest
  status, GraphQL through the UI profile, and deterministic fusion tools
  (`code_context`, `code_search`, `code_impact`, `doc_context`, `code_changes`).
- **An executable onboarding quickstart**: the documented zero-to-first-query
  path ([docs/QUICKSTART.md](docs/QUICKSTART.md)) is extracted and run
  verbatim by CI against public fixtures — single-repo and multi-repo with
  explicit identity and submodule dedup — with troubleshooting keyed only to
  signals the status surface actually serves.
- **Passage-level document retrieval**: documents are ingested as a navigational
  parent entity plus one entity per structural passage, each with its own
  verbatim body. A question about one paragraph matches that paragraph instead of
  an averaged whole file, and no document text is silently dropped for sitting
  past the substrate's embedding truncation limit.
- **Domain-scoped retrieval and ontology-aware ranking** so code, docs, versions,
  and public API signals are ranked by source role and graph semantics, not only
  lexical match.
- **Versioned source retention** with `code_changes` diffs for added, removed,
  and changed symbols. Versions are linked to each other only on request (see
  [Known Limits](#known-limits)).
- **Optional SemSource workbench implementation**: the repurposed `ui` profile
  layers the SemSource-owned source/readiness/search workbench and an explicit
  Caddy allowlist over the unchanged core. Its first immutable multi-platform image
  and released-profile compatibility evidence are published.
- **Independent core and workbench proof**: `task core:smoke` proves the default
  profile never resolves UI artifacts; `task ui:smoke:dev` exercises the local
  workbench through Caddy with containerized Playwright at desktop and narrow
  widths. The released profile also passed browser smoke 6/6 against its exact first registry digest.
- **UI image publication mechanism**: pull requests validate UI/browser/clean-image and release
  verifier contracts without publishing. Trusted `main` and release-tag pushes can publish
  multi-platform `ghcr.io/c360studio/semsource-ui` images, then verify an exact immutable manifest
  through the released profile. The first trusted `main` workflow passed all six jobs for revision
  `25b2816d14a147c1d6eb7b54e40668b51ba3574a` and manifest
  `sha256:43edacf62e7908681e7bedd193d1b18f3ebe8f3de438d417c6c091517020ea20`.
- **Live-state WebSocket export** (`/ws`) remains available in standalone mode for
  live-state consumers such as live UI updates. It watches `ENTITY_STATES` and
  emits convergent `put`/`delete`/`poisoned`/`synced` frames, not the raw event
  stream ([ADR-0001](docs/adr/0001-websocket-exports-raw-entities.md), amended by
  ADR-0013). The primary governed read contract is still graph query/MCP/GraphQL.
- **Governed workbench graph drill-down integration** uses `want: ["graph"]` on the existing
  `POST /code-context/context` route. It preserves explicit typed facts, directed edges, supplied
  evidence, graph-local truncation, opaque handles, and coherent revision semantics without adding a
  SemSource graph endpoint or GraphQL dependency. The local WebGL/Sigma renderer has synchronized
  keyboard and screen-reader surfaces.

## Recently Shipped

- `v1.0.0-beta.21` (**reset and re-ingest**; breaking for programs that read MCP
  replies by field, #935; two `url` or two `s3` sources that get one name for
  different locations no longer start, #500): the twelfth SemEngine release, on
  SemEngine `v0.1.0-beta.3`. MCP replies are shorter and mostly use short IDs (#935),
  `graph_search` lists the dependencies a version question names (#638),
  `doc_context` finds two lost decision records again (#847), applied Gradle
  scripts are read (#845), a failing S3 poll is reported (#462), an S3 source with
  watching off no longer keeps status from `ready` (#957), one file that does not
  parse no longer marks the service degraded (#452), the workbench keeps its page
  while it refreshes (#475), lists an answer's limits (#477), replaces the graph on
  each query (#478) and runs all six agent read tools (#925), stamped builds print
  one version and the full commit (#470), and the wizards check a repository where it
  is typed (#498).
- `v1.0.0-beta.20` (**reset and re-ingest**; a config with two git sources of one
  remote repository on different branches no longer starts, #911): the eleventh
  SemEngine release, on SemEngine `v0.1.0-beta.1`. Rust is a code language
  (#681), Java calls link across repositories (#682) and Java types, parents and
  overrides resolve as Java reads them (#804 to #834), remote branches are found
  and followed (#303, #909), dependencies a manifest drops go stale (#421),
  deleted S3 objects stay marked (#449), `code_impact` is faster (#730) and names
  what it cannot see in more languages (#805), and `code_search` finds TypeScript
  and Svelte string literals (#796).
- `v1.0.0-beta.19` (**reset and re-ingest**; an upgraded store cannot go back to
  beta.18): the tenth SemEngine release, on SemEngine `v0.1.0-alpha.18`.
  Milestones M and N: methods of generic Go types carry their type in the entity
  ID (#759), documents and config files deleted while SemSource was down go stale
  (#456, #741), large checkouts lose no change (#461), `code_impact` links more Go
  uses across repositories (#731, #755) and says when a read left something out
  (#732), `code_changes` keeps same-named methods apart (#761), `source_roots`
  applies to HTTP and MCP alike and is checked again at every start (#505, #506),
  MCP `add_source` takes a `url` source (#464), no document passage exceeds the
  embedding cut (#779), and the unread `GRAPH` broadcasts are gone (#468).
- `v1.0.0-beta.18` (**reset and re-ingest**; a kept store boots but keeps wrong
  edges): the ninth SemEngine release, on the beta.12 pin. Milestone L, the
  inventory question: Go's own type checker links uses, calls and implementers
  at ingest (#712), exported Go struct fields are entities (#705),
  `code_search` finds Go string literals and struct tags by exact match
  (#706), type-parameter names and Go receivers stop binding to unrelated
  declarations (#718), `code_impact` no longer claims a list is whole (#670,
  #711), TypeScript path aliases resolve (#704), OpenSpec capability specs are
  indexed (#640), merged passages name every heading they hold (#707), and
  status reports doc links (#673). The image now carries the Go toolchain.
- `v1.0.0-beta.17` (in place from beta.16; no reseed): the eighth SemEngine
  release, on the beta.12 pin, with no entity ID change. A source indexed once
  (`watch: false`, no `index_interval`) now gets milestone K's links (#660):
  its Go paths walk again when another path's first declaration view arrives
  after their walk began, and republish only if the checkout still matches
  the seed; once its seed is visible in the graph it asks for a links-only
  pass, which the staleness service retries every 30 seconds for up to 30
  minutes after the newest request. Component health now reports `degraded`
  while lifecycle work is failing, and the Go function note on `code_impact`
  admits the re-link it could not verify. Only a frozen source sends the
  request, but the pass links every passage in the authority, watched ones
  included. A kept store of frozen sources gains the links at its first
  beta.17 start; a deployment whose sources all watch or sweep gains none.
- `v1.0.0-beta.16` (in place from beta.15; no reseed): the seventh SemEngine
  release, on the beta.12 pin, with no entity ID change (#645 aligned scopes
  with the published IDs). Milestone K: Go calls into another indexed
  repository link to its symbol (#576, #581), doc passages link to exactly one
  live code entity they mention and both lenses show the links (#620-#622),
  `code_impact` notes say what Go dependents can omit (#605, #637, #641), the
  Go call resolver stops minting two kinds of wrong edges (#641, #642), a miss
  suggests only names the request would answer (#606), and `graph_search`
  shows every value of a multi-valued fact (#385). A kept store gains links
  and edges as SemSource re-ingests and runs its lifecycle pass.
- `v1.0.0-beta.15` (in place from beta.14; no reseed): the sixth SemEngine
  release, on the beta.12 pin, with no entity ID change. A function or method
  deleted from a file that still exists is marked stale with the new reason
  `symbol_removed` once a staleness pass reads its file's new `contains`, and
  `code_impact` dependents and the code tools' exact symbol matches leave it out
  (#458, found on the mini as #593).
- `v1.0.0-beta.14` (in place from beta.13; no reseed): the fifth SemEngine
  release, on the beta.12 pin, with no entity ID change. Go method calls on
  locals typed by an in-repo function's result, or in same-package tests by a
  typed parameter's field, produce caller edges (#577); build-constrained files
  are classified as go/build does (part of #563); `code_impact` lists
  same-package test-file implementers of a Go interface (#588) and adds a
  `dependents.note` naming what the index can omit (#575); the image build
  retries a transient `go mod download` failure (#490); and the mini, on
  beta.13, followed `main` within one poll (#544).
- `v1.0.0-beta.13` (breaking; fresh storage and re-ingest): the fourth
  SemEngine release, on the beta.12 pin. The fresh store re-mints the platform
  identity, so every saved handle is re-resolved; git branch instances change
  where Git abbreviated an ambiguous name or `TrimSpace` cut whitespace at
  either end (#558); the reseed clears every old false Go call edge; and
  runtime-added sources belong in the mounted config file first (composition
  generation 6 to 7, #540). Remote repo sources fetch on each poll and
  honour `poll_interval` (#540), and a commit landing during startup is
  published (#549); `source_status` reports each repository's `head_commit` and
  `last_fetch_at` (#541); Go method calls and interface implementers produce
  partial edges (#532, #533); `code_changes` reads only the two compared versions
  (#535); MCP read tools name and scope a repository (#529), `code_impact`
  pages every direct dependent in place of per-node `relations` (#534), and
  MCP `code_search` and `doc_context` searches return headings unless asked for
  bodies (#539).
- `v1.0.0-beta.12` (breaking; fresh storage and re-ingest): the third
  SemEngine release, on `v0.1.0-alpha.8` plus untagged `b4def72` (graph-index
  stop and warm-restart fixes, #406/#403), plus the stop-path and idle-CPU
  fixes (#438, #439, #481). Config dependency and image IDs
  drop the version or tag (#393); deleting a manifest marks its entities stale
  (#393); git commit IDs carry the full SHA and document, author, branch and
  media IDs are injective, with media staleness (#453, #454, #455); the `streams` config key is replaced by `graph_stream` and GRAPH is
  file-backed by default (#395); a full GRAPH stream no longer crash-loops the
  boot (#399); a repo source's `index_interval` reaches its ast child (#400);
  the periodic reindex skips unchanged folder and repo publishes (#401); the
  core image is also tagged with the `v` prefix (#402); and the fusion tools
  expose `merge` (#377). See the
  [adoption note](docs/integration/beta12-adoption-note.md).
- `v1.0.0-beta.11` (breaking; fresh storage and re-ingest): the
  second SemEngine release, on `v0.1.0-alpha.8` (#378). One entity ID per code
  declaration (#329): Java methods and constructors carry a signature
  discriminator, locals and Go `init`/blank declarations are no longer
  entities, same-arity Java overload calls emit no edge, IIFE/AMD-wrapped JS
  and vendored twins index as files only, and the AST source reports any
  remaining duplicate as `id_collisions`. Python, C and C++ follow (#338):
  C/C++ prototypes, `#if` twins and redefined macros fold onto one entity,
  Python setters/deleters get distinct IDs, and `@overload` stubs give way to
  the implementation. TypeScript `declare module` members are keyed by their raw
  specifier (#340); config-file entities by their declaring file (#348, #375,
  #384). Sources that share an entity-ID system are refused (#349, #354, #366).
  GRAPH removes consumed messages (#160) and the NATS `max_pending` 512 MiB
  setting is required (#357). Re-ingest removes dropped predicates (#336);
  Tier 1 is qualified on alpha.7 (#327); nl resolves answer `not_enabled`
  without a search index (#291); R1 is rank-stable again (#324). See the
  [adoption note](docs/integration/beta11-adoption-note.md) and the
  [migration note](docs/migration/ast-entity-identity.md).
- `v1.0.0-beta.10`: the first SemEngine release (breaking; fresh storage and
  re-ingest) — Tier 0 on SemEngine `v0.1.0-alpha.6` with embeddings off, the
  reordered entity ID, `/ws` as `ENTITY_STATES` KV-watch frames, and the consumer
  contract changes listed in ADR-0013 and the
  [adoption note](docs/integration/semengine-adoption-note.md).
- `v1.0.0-beta.9`: the onboarding release (non-breaking; no reseed) — the
  executable quickstart (#184: `docs/QUICKSTART.md` command blocks run
  verbatim by CI against public fixtures, single- and multi-repo tracks
  incl. the submodule dedup demo; path-filtered Quickstart CI workflow;
  README walkthrough replaced by the link; D5 recorded: Compose is the v1
  launcher), the shared status-report contract (#188: nine duck-typed
  report copies collapsed into `internal/sourcestatus` with strict decode;
  `backpressure` + `boundaries_skipped` now on every status surface;
  signal-keyed troubleshooting), and CLI identity flags (#189:
  `add ast|repo --project/--version`).
- `v1.0.0-beta.8`: git submodule support (#185, ADR-0012) — recursive
  materialization on clone/pull with non-tip shallow fallback and per-source
  opt-out; canonical submodule identity (resolved-URL project + 12-hex
  gitlink-SHA version; cross-repo dedup by construction); per-path submodule
  states on every status surface; git-boundary skipping at every ingest walk;
  runtime expansion of per-submodule ast/docs/config components with
  parent+link-scoped instance names; host-scoped git auth header. Verified by
  hermetic + e2e + compose acceptance against a public dual-pin fixture;
  surfaced and defended against semstreams#986.
- `v1.0.0-beta.7`: SemStreams beta.161 cutover (breaking; fresh storage;
  caller-owned shutdown contexts; `websocket_path` restored), asset ingestion
  guards (#175: minified detection + symbol cap; plateau eliminated), typed
  publish-error classification with idempotent retries (#176: zero-loss broker
  pause and stream-constriction inductions), pre-publish seed liveness
  counters, attributed slow-consumer errors, and archived
  `ingest-observability` at 35/35 with live evidence.
- `v1.0.0-beta.6`: SemStreams beta.160 cutover (breaking; fresh storage +
  `/ws`), call-graph completeness across Go/TS/Svelte/Java/Python/C with the
  README coverage matrix, CI determinism gate, red-main alerting + PR-side UI
  smoke gate, MCP schema budget gate (7 KB measured, 8 KB cap), and the
  committed two-corpus three-arm retrieval scorecard at the RC commit.
- `v1.0.0-beta.5`: the audit-hardening release (2026-07-19 top-to-bottom
  audit) — no silent entity loss, honest readiness on every surface,
  verifiable source removal, a first-run wizard whose defaults actually
  ingest, and role-aware NL retrieval ranking.
- `v1.0.0-beta.4`: SemTeams UI profile, backend-owned health envelope, Playwright
  UI smoke, and SemStreams `v1.0.0-beta.144`.
- SemStreams [#490](https://github.com/C360Studio/semstreams/issues/490) was
  resolved and adopted; the full SemSource e2e gate now passes against the
  restart-safe WebSocket metrics fix.
- SemStreams [#533](https://github.com/C360Studio/semstreams/issues/533) was resolved by
  [PR #577](https://github.com/C360Studio/semstreams/pull/577), released in `v1.0.0-beta.153`, and
  adopted by SemSource through the existing code-context HTTP contract.
- README/product docs now describe WebSocket as a useful raw stream, not as the
  main query contract.

## Known Limits

- **Same-LAN deployment focus.** No built-in TLS/reverse-proxy hardening yet; run
  exposed deployments behind your own gateway.
- **Released workbench use is exact-pin only.** The first verified pin is
  `ghcr.io/c360studio/semsource-ui:sha-25b2816d14a147c1d6eb7b54e40668b51ba3574a@sha256:43edacf62e7908681e7bedd193d1b18f3ebe8f3de438d417c6c091517020ea20`.
  Mutable `latest` remains forbidden as release evidence. Local development uses the explicit
  `docker-compose.ui-dev.yml` override or `task ui:smoke:dev`.
- **Graph drill-down is bounded and capability-gated.** It is offered only when the structural index
  and graph contract are ready. Each graph reply replaces the graph, and a truncated one says so;
  results do not add up across queries.
- **GraphQL capabilities are not advertised.** The beta.153 graph-facet adoption uses the existing
  code-context HTTP route and does not claim or require GraphQL projection coverage.
- **Large-corpus query readiness is still being hardened.** Real dogfooding found
  graph-index scale and readiness gaps on SemStreams; the Tier 0 graded runs on
  SemEngine alpha.6 (OSH, 29,422 entities) are the current scale evidence.
  SemSource files substrate gaps as SemEngine issues instead of hiding them
  locally.
- **Media sources are alpha.** `image`/`video`/`audio` ingestion is
  metadata-by-reference and functional, but has not been exercised recently
  and sits outside the current hardening focus; media bytes are also still
  local-filestore backed (not shared ObjectStore payloads). The hardened,
  continuously verified paths are code/docs/config/git/url.
- **Passage chunking requires a graph rebuild, not a reindex.** The substrate
  cannot clear a stored body reference in place, so parents would keep their old
  whole-file bodies through an in-place reindex. See
  [`docs/migration/doc-passage-chunking.md`](docs/migration/doc-passage-chunking.md).
- **The raw WebSocket path default is `/ws`.** `websocket_path` is honored
  again since beta.7 (SemStreams #945 restored the surface); `/ws` remains the
  default and documented contract path, and the ui profile's Caddy config
  assumes it.
- **C++ call edges are deliberately absent.** C is supported with a
  corpus-unique binding rule; C++ resolution was deferred whole rather than
  shipping guessed edges (see the README coverage matrix — a wrong edge is
  worse than a missing one).
- **Parent document entities are still embedded from their title.** The framework
  offers no way for a producer to opt an entity out of embedding (ADR-054 Phase 1
  is deliberately lenient), so a body-less navigational node still carries a
  title-only vector.
- **Only documents are split into passages.** Code is already indexed per symbol;
  web, config, and media sources are still one entity per artifact.
- **Version diffs do not detect renames.** A renamed or moved symbol currently
  appears as a removal plus an addition.
- **No version of a symbol is guaranteed to be listed first.** The pass that links
  versions runs only on a `graph.supersession.run` request, can write wrong links
  ([#497](https://github.com/C360Studio/semsource/issues/497)), and does not
  settle the order
  ([#756](https://github.com/C360Studio/semsource/issues/756)).
- **Submodule expansion covers boot-configured sources.** Repo/git sources
  added at runtime via `add_source` materialize their submodules and report
  per-path states, but are not yet auto-expanded into per-submodule scoped
  components — visibly unexpanded on status, never misattributed.
- **Runtime source changes apply at the next restart.** `add_source` and
  `remove_source` persist desired state and reply with `restart_required`; the
  source starts or stops on the next boot, not live
  ([ADR-0013](docs/adr/0013-substrate-cutover-to-semengine.md)).
- **The graph is retention-first.** Safe, reference-complete deletion for genuine
  mistakes/churn is a future lifecycle feature, not the default behavior.

## After v1

These items were this page's "Next" before the v1 gate was written. None is on
the path to the gate; each stays planned.

### Workbench Release Discipline

- Carry each verified immutable workbench pin into the matching SemSource release notes and keep
  future tag publications subject to the same registry/local/Compose/runtime evidence gate.
- Keep the former SemTeams profile note as historical evidence only; it creates
  no current SemSource compatibility obligation.

### Query Reliability And Scale

- Re-check graph-index write amplification and query-index readiness on
  SemEngine (first found on SemStreams), and file what remains as SemEngine
  issues, so `phase: ready` means consumers can reliably query large repos.
- Track the GraphQL capabilities route/responder mismatch until the substrate
  contract is aligned, then advertise the surface.
- Validate Tier 2 LLM community summaries and local/global/summary search as
  first-class options, once SemEngine ships them
  ([semengine#485](https://github.com/C360Studio/semengine/issues/485)).

### Packaged Local Experience

- Keep the UI-free backend/MCP stack as SemSource's default deployment for
  embedded use by SemTeams, SemSpec, SemDragon, SemOps, and other consumers.
- The zero-to-first-query path is documented and continuously proven: the
  [quickstart](docs/QUICKSTART.md) is executed verbatim by CI
  (`onboarding-quickstart` capability, beta.9).
- **Decided (#184, 2026-08-17): Docker Compose is the v1 launcher.** A
  bespoke one-action launcher (`add-one-action-local-start`) is deferred
  past v1, not rejected — the quickstart's CI-proven command sequence is its
  executable skeleton whenever it is picked up.
- Make the released path independent of sibling repository checkouts and a local
  JavaScript toolchain; UI activation remains explicit.

### Project Knowledge Workbench

- Complete the opt-in SemSource workbench under this repository's `ui/`; do not
  add a second browser profile or a runtime/build dependency on a sibling UI.
- Keep the selectively ported search, evidence, responsive, and accessibility
  behavior locally owned and guarded by SemSource tests. Donor UIs are reference
  evidence, not canonical dependencies.
- Lead with source status, readiness, search, evidence, and bounded materialized
  project views; keep whole-graph visualization as investigation drill-down.
- Preserve a complete UI-free path: every workbench action must use a SemSource
  backend contract also available to non-UI automation.
- Planning is active under
  [`add-opt-in-source-workbench`](openspec/changes/add-opt-in-source-workbench/);
  governed graph drill-down is implemented against the adopted SemStreams #533 contract.

### Project Knowledge Interoperability

- Consume authored OKF as provenance-qualified explanatory knowledge without
  rewriting externally owned content.
- Export bounded materialized project views as OKF with source revision, graph
  watermark, evidence hash, producer/profile version, and derived classification.
- Preview and validate OKF bundles in the workbench; evaluate a self-contained
  offline HTML viewer after the bundle contract is stable.
- Keep materialized-view, OKF, workbench packaging, and one-action activation as
  coordinated but independently verifiable OpenSpec changes.
- Proposed follow-ons are `materialize-project-views` and `add-okf-interop-mvp`,
  neither created nor approved. OKF work follows the materialized-view contract.

### Code And Version Intelligence

- **Commit-level changesets**: connect commits/PRs to the symbols they edited,
  complementing today's version-to-version `code_changes`.
- **Rename/move detection**: correspond a symbol across versions instead of
  reporting remove plus add.
- **Dependency-version lifecycle**: refresh on dependency bumps, add supersession
  edges, and keep retention bounded by policy.

## Later

- **Multi-instance federation validation**: prove multiple SemSource instances
  produce identical `public.*` IDs that merge cleanly across deployments.
- **Sidecar branch lifecycle**: dynamic repo registration and branch-aware cleanup
  for tools that index many short-lived worktrees.
- **ObjectStore backing for media**: move image/video/audio payloads from local
  filestore to shared ObjectStore references.
- **Safe retraction/deletion**: referentially complete removal for mistakes and
  churn, depending on SemEngine index cleanup and cascade primitives.
- **Beyond same-LAN**: packaged TLS and deployment hardening for exposed
  deployments.

## Tell us what matters

Early-adopter feedback reorders this list. If a capability here (or one that isn't)
would unblock you, open an issue on
[GitHub](https://github.com/C360Studio/semsource/issues) — real consumer pressure
is how we prioritize.

## Release detail by tag (agent reference)

Moved verbatim from `CLAUDE.md` when the repository adopted ateam (#238); the
narrative above is the public summary, this list keeps the per-tag mechanics.

The list below is the shape up to the latest public tag, beta.21:

1. `v1.0.0-beta.21` is the twelfth SemEngine release — **clean reseed, not in
   place**: the beta.13 reset (remove only `nats-data`, re-ingest, re-resolve
   handles). SemEngine `v0.1.0-beta.3`, Go 1.27.5, nats-server 2.15.4, composition
   generation still 11. A kept beta.20 store boots; passage ordinals past a
   document's new count are marked stale, except under a `watch: false` `docs`
   source (filesystem only; `s3` always sweeps). #847: passage target back from
   1,500 to 2,000 bytes, hard max still 3,500. #935: MCP replies drop `class`,
   `fragment` and `code_impact`'s `body` and `body_reason`; `handle` is
   `{domain}.{type}.{instance}`, `{path}#{n}` or, when neither fits or two nodes of
   an impact reply share it, the full ID. HTTP and NATS replies unchanged. #638:
   `dependency_matches` and up to 12 unranked rows in `graph_search`. #500:
   `CheckSourceCollisions` covers `url-source`; URLs and S3 prefixes compare
   literally. #845: `*.gradle` but `settings.gradle`; no `config.project` for a
   script. #462: `WATCH_FAILED` for `s3`; `error_count` holds the poll failures
   since the last good poll. #957: an unwatched `s3` source reports `idle`, not
   `ready`. #954: `objects_skipped` per source in status. #475: the workbench polls
   every 30 s when ready, 10 s otherwise. #477: it reads `unhydrated`,
   `damaged_entities`, `bodies_not_indexed`, `excluded`, `merge` and `body_reason`.
   #478: one reply, one graph; `view_revision` is ignored. #925: the page
   calls `/mcp-gateway/mcp`, advertised as `queries.agent_tools`; a
   `code_search`, `code_context`, `code_impact` or `doc_context` call with
   `_meta: {"semsource/full_ids": true}` also gets the full IDs in the result's
   `_meta`, and the reply text is unchanged. #452: capabilities and
   `healthy` follow the aggregate phase; `last_error` only flags; `source_inventory`
   is always ready. #470: version and commit come from Go's own VCS stamp; the
   ldflags variable and the Docker `VERSION` argument are gone. Open: #803, #838,
   #844, #952, #639.
2. `v1.0.0-beta.20` is the eleventh SemEngine release — **clean reseed, not in
   place**: the beta.13 reset (remove only `nats-data`, re-ingest, re-resolve
   handles). SemEngine `v0.1.0-beta.1`, Go 1.27.5, nats-server 2.15.4,
   composition generation still 11, so a kept store boots on its retained
   configuration but keeps #804's wrong Java and Python edges. #911:
   `CheckDeclaredBranches` refuses two path-less git sources of one checkout with
   different declared branches in `validate`, `add` and `run`. #914: submodule
   instance names gain a per-parent slug, renamed once at boot. #303, #909: remote
   `branches` are listed with `ls-remote` and fast-forwarded at boot and per poll.
   #421: `config.manifest` entities, `source.config.declares`, stale reason
   `declaration_removed`. #891: lifecycle requests gain optional `changes_only`
   and `present`. #335: `source.meta.status` and `source.meta.error`, never
   written, are gone from the vocabulary. #787: passage target 2,000 to 1,500
   bytes, hard max still 3,500. #850: TypeScript signature edges are stored but
   filtered from the code lens. New entity types `trait`, `impl` and `module`
   (Rust). A restricted NATS user needs
   `$JS.API.DIRECT.GET.KV_INCOMING_INDEX`. No scorecard on this tag (#922). Open:
   #847, #803, #838, #844, #845, #470, #500.
3. `v1.0.0-beta.19` is the tenth SemEngine release — **clean reseed, not in
   place**: the beta.13 reset (remove only `nats-data`, re-ingest, re-resolve
   handles). SemEngine `v0.1.0-alpha.18`, Go 1.26.12, composition generation 7 to
   11 (8: graph-ingest without `ports.outputs`, #772; 9: source-manifest without
   ports, #468; 10: mcp-gateway without `allowed_roots`, #505; 11: clears retained
   sources with no recorded admitting route, #506). A beta.18 binary on a
   generation 11 store fails at graph-ingest. #759: a generic receiver's type name
   joins the method ID, without type parameters. `GRAPH` captures
   `graph.ingest.entity` only; `status_subject` is `graph.query.status`.
   `GET /source-manifest/sources` gains optional `admitted_over` and
   `operator_paths`. New default service `max-delivery-observer` needs its NATS
   subjects granted. #456: watched doc roots sweep after the seed and every 2 h;
   #741: lifecycle requests gain optional `seed_sweep`. #779: passage hard max
   6,000 to 3,500 bytes. #444: own predicate IRIs under
   `https://w3id.org/c360/semsource/`. No scorecard on this tag. Open: #787, #788,
   #729, #730, #767, #751, #740, #757.
4. `v1.0.0-beta.18` is the ninth SemEngine release — **clean reseed, not in
   place**: the beta.13 reset (remove only `nats-data`, re-ingest, re-resolve
   handles). Same SemEngine pin, composition generation still 7, no existing ID
   changes form, and a kept store boots, but #718's wrong type-parameter,
   receiver and signature edges survive there: the first index does not
   reconcile and SemEngine keeps an omitted predicate. `go.mod` adds
   `golang.org/x/tools`. The runtime image is `golang:1.26.11-alpine` plus gcc
   and musl-dev. #712: after the hand pass, ast-source loads each Go module
   (`./...`, 10 min bound per load) and, in packages that check cleanly,
   replaces hand edges with checked `calls`, `implements` and
   `code.relationship.uses` (`used_by`); other packages keep hand edges and
   WARN once per pass; a watch edit re-checks only its package. #718: bare Go
   type names bind by file, then by equal build constraint, else no edge;
   `receiver_of`, `parameter_of` and `returned_by` are walked from Go sources
   only. #705: `golang.field` entities for exported named fields of top-level
   structs, uses from the checker only. #706: literals (1-200 bytes, 64 per
   symbol) and tag keys under `code.literal.p000`-`p255`, read by `code_search`
   only; a failed lookup fails the search. #670/#711: `dependents.complete`
   comes from a coverage table with no complete row, so it is always `false`.
   #704: nearest tsconfig/jsconfig `paths`, then `$lib`; no `extends`. #640:
   docs index `openspec/specs`, never `openspec/changes`. #707: merged headings
   join the passage title. #673: `doc_links.state` on both status surfaces.
   Inventory on the released image (set 2005): 42/52, 0 wrong; relationship 4/7,
   dogfood 33/36. Open: #729 (a module needing Go above 1.26.11 gets no type
   check), #717, #682, #683, #715, #708, C360Studio/semengine#1001.
5. `v1.0.0-beta.17` is the eighth SemEngine release — **in place from
   beta.16**: the beta.12 SemEngine pin, no entity ID change, composition
   generation still 7, no `go.mod`, `config/`, `cmd/` or `entityid/` change,
   no reseed (from beta.12 or earlier, the beta.13 reset first). It fixes #660
   for frozen sources (AST: `watch: false` and no `index_interval`; doc:
   `watch: false`). D1/D2: a path's first view install marks each other frozen
   Go path in the authority whose last registry read missed it; after the
   seed, one coalesced worker re-walks marked paths and republishes,
   reconciled, files whose resolved calls changed, only if parsed files,
   contents, parse failures, a root `go.mod` confirmed absent or read and
   parsed without error, and every module, workspace and package input the
   re-link read match the seed's; otherwise nothing, plus a WARN. A lone path
   walks once; a peer's later view change does not re-link. D4: after
   settlement a frozen source lists its systems every 30 s until each link
   statement set (`doclink.IsLinkPredicate`; per subject, predicate and
   source) the new seed offers is held with exactly its values; sets the seed
   no longer offers are not compared, so a kept passage that mentioned `C`
   and now offers no mentions at all still holds `C` (one going from `A`, `C`
   to `A` loses `C`). Then it sends one `links_only` request (org
   only), retrying a failed send; past 30 min it sends nothing, enters the
   failing condition (unseen can be 0 when only the send failed) and stays
   degraded. D5: supersession keeps one owed record and one clock; a
   links-only pass marks nothing, lists the authority between two equal head
   reads and runs the linker; failures retry at 30 s (index lag quietly,
   others enter the failing condition at once), a success covers requests
   accepted before its dequeue, the alarm is 30 min after the oldest uncovered
   request and retrying stops 30 min after the newest. ast-source, doc-source
   and supersession health report `Status: "degraded"` with `LastError` while
   `lifecycleFailing` is active (`Healthy` stays true); `Enter` WARNs only on
   the transition, so the alarm or stop while already degraded logs nothing.
   The Go function and method `dependents.note` gains the one-shot sentence
   (D3). Kept frozen stores gain at each start; a deployment whose sources all
   watch or sweep gains no link, while in a mixed one a frozen source's pass
   also links watched passages. Open: #662 (Backlog, replayed against D5 for
   the owner's closure decision). Acceptance is PR #661's tests and live run;
   the regrade is #663.
6. `v1.0.0-beta.16` is the seventh SemEngine release — **in place from
   beta.15**: the beta.12 SemEngine pin, no entity ID change, composition
   generation still 7, no `config/` change, no reseed (from beta.12 or
   earlier, the beta.13 reset first). `go.mod` adds only `goldmark` and
   `x/mod`. #645 adds `entityid.CodeSystemSlug` so staleness and query scopes
   and collision keys match the published code IDs at the slug cap; no
   published ID changes. Each Go path installs a declaration view after a
   fully accepted pass, and another path's call links to the exact admitted ID
   (`linked_by: import_path_and_symbol` on the caller; Go calls only; #587).
   The local fallback honours a covering `replace` or `go.work` with no peer
   registered (#641), and the function lookup binds a qualifier by declared
   package name (#642). Passages record up to 64 `source.doc.mention` strings
   (#620); only the lifecycle pass writes `doc.link.mentions`, to exactly one
   live match, and a pass links passages across the authority whichever
   source asked for it, writing each passage separately, so a failed pass can
   leave some linked (#621); `doc_context` shows `mentions` and
   `unlinked_mentions`, `code_context` `mentioned_in`, relations facet only
   (#622). Go function, method and type `dependents.note` text is new (#605,
   #637, #641); `did_you_mean` is filtered (#606); `graph_search` joins
   multi-valued facts (#385). A kept store gains mentions at the first boot's
   unreconciled republish and links at the first pass after it. Boot runs no
   pass; the AST source asks at its first sweep, after an accepted watched
   code create or edit, and every 30 minutes while watching; the doc source
   only on a watched delete or passage loss, not on a same-count mention edit.
   On any store, a cross-repository call links only if the peer's view is
   installed when the caller's file is parsed; otherwise it has no edge to
   the peer until an eligible caller parse sees the view (the next sweep or
   an accepted watched create or edit; never, with neither), and what it
   carries meanwhile depends on the call (for example, a package function can carry `external:`;
   a spelled form or nothing for a method). A non-reconciling publish removes
   nothing, so edges #641/#642 refuse (kept store) and an earlier parse's
   target for a now-linked call (any store) stay until a reconciled publish of the emitting entity succeeds: a
   sweep whose fingerprint differs from this run's last publish, or an
   accepted watched create or edit directly (even unchanged bytes, first time
   after startup). Open: #655, #611, #625 (Backlog).
   Acceptance is the PR-level proofs; the regrade is #657.
7. `v1.0.0-beta.15` is the sixth SemEngine release — **in place from
   beta.14**: the beta.12 SemEngine pin, no entity ID change, composition
   generation still 7, no reseed (from beta.12 or earlier, the beta.13 reset
   first). The staleness pass follows a code symbol's `belongs` chain to its
   file: a parent in the pass that omits it from `contains` marks it and its
   descendants `symbol_removed` (replacing a filesystem reason); a complete
   reciprocal chain clears any marker but `source_removed`; a missing parent or
   a cycle changes nothing; a later missing file gives the filesystem reason.
   Files, folders and repos keep the path rule; C++ members stay on it (#595).
   A watched edit triggers the pass once the publisher settles, and a recovery
   pass runs every 30 minutes while watching. Boot runs no pass. After boot,
   the first sweep, watched edit or recovery pass can mark a phantom once its
   stored parent no longer lists it. If a file or class lost its last member
   while SemSource was down, its old edge can survive startup until a
   reconciled edit to that file. `code_impact` dependents (entries and `total`) and exact
   symbol seeds exclude `symbol_removed`; other reasons keep their visibility.
   SemEngine-computed relations and impact counts can still count a removed
   caller (semengine#899). Acceptance is PR #594's tests (#458).
8. `v1.0.0-beta.14` is the fifth SemEngine release — **in place from
   beta.13**: the beta.12 SemEngine pin, no entity ID change, composition
   generation still 7, no reseed (from beta.12 or earlier, the beta.13 reset
   first). New Go `calls` (#577) and `implements` (#588) facts reach a kept
   store on the first boot's republish (SemEngine replaces a carried
   predicate per entity and keeps an omitted one until reconciliation). Locals short-declared from one call
   to a uniquely declared, unconstrained, non-generic in-repo function
   (same package or one bound import) type method calls in production and
   tests; in same-package internal tests `c := tc.c` from a typed parameter
   does too (#577). `buildConstrained` drops `_test` before the GOOS/GOARCH
   check and decodes the cgo import path (part of #563), so an `implements` edge,
   call or type reference supported only by a newly constrained file (for
   example a raw-string cgo import, or `x_linux_test.gen.go`) is no longer
   produced; a kept store keeps the old value where the entity's
   payload omits that predicate, until a reconciled publish. Same-package internal test
   types get `implements` edges, with importers of their package as
   candidates, discovered once per module per walk (#588; `ParseDirectory`
   median +21–27% across three acceptance comparisons). A Go interface's `dependents` carries `note`, additive (#575).
   #490 retries `go mod download` in the image build; #573 fixes a test timer.
   Acceptance is the PR-level proofs plus the semengine runs on #586 and #589;
   the mini followed `main` in 4 m 38 s (#544 DoD 3). Cross-repository
   linking (#576, #581) is deferred to F.
9. `v1.0.0-beta.13` is the fourth SemEngine release — **breaking**: the
   beta.12 SemEngine pin (`v0.1.0-alpha.8` plus untagged `b4def72`), fresh
   storage and a reseed of the owned NATS volume only. The fresh store
   re-mints the platform identity (second ID segment), so every saved handle
   is re-resolved. Git branch instances change where `--abbrev-ref` gave
   `heads/<name>` for an ambiguous name or `TrimSpace` cut whitespace at either
   end, for example `heads_2fmain` → `main`, `heads_2forigin_2frelease` →
   `origin_2frelease`, `release` → `release_c2_a0`; ordinary and detached
   branches keep theirs (#558). Some old false Go call edges would survive a
   kept store; the reseed clears them all (#532). The composition generation
   moves 6 to 7 (#540), so a kept store's first boot deletes retained-only
   (runtime-added) components the file does not declare. Remote repo sources
   fetch on each poll and honour
   `poll_interval` (#540); the first poll compares against the seed's HEAD
   (#549); `source_status` reports `head_commit` and `last_fetch_at` (#541);
   Go method calls and interface implementers produce partial edges (#532,
   #533); `code_changes` reads only the two compared versions (#535); MCP read
   tools carry and accept `repository` (#529); `code_impact` pages `dependents`
   in place of `nodes[].relations`, a client change (#534); MCP `code_search`
   and `doc_context` searches default to headings, while an exact handle still
   returns its body (#539; contract #542).
   Acceptance is the PR-level proofs; the mini moves to the tag in #544. See
   `docs/integration/beta13-adoption-note.md`.
10. `v1.0.0-beta.12` is the third SemEngine release — **breaking**:
   semengine `v0.1.0-alpha.8` plus untagged `b4def72`, version-free config
   dependency and image IDs, injective commit, document and media IDs, the
   `streams` config key replaced by `graph_stream` (file-backed GRAPH by
   default; a beta.11 memory GRAPH stream refuses boot), and stale-marking of a
   deleted manifest's entities. Acceptance is the PR-level proofs (#393, #395,
   #399–#402, #406, #419, #424, #377); the scorecard regrade (#387) and the mini
   dogfood measurement (#407) follow the tag. See
   `docs/integration/beta12-adoption-note.md`.
11. `v1.0.0-beta.11` is the second SemEngine release — **breaking**: semengine
   `v0.1.0-alpha.8`, one entity ID per declaration across code and config files,
   refusals for sources that would share an entity-ID system, and GRAPH workqueue
   retention (a beta.10 GRAPH stream refuses boot). Acceptance was the OSH
   warm-restart proof on alpha.8 (#388); the scorecard regrade moved to the
   beta.12 image (#387). See `docs/integration/beta11-adoption-note.md`.
12. `v1.0.0-beta.10` is the first SemEngine release — **breaking**: Tier 0 on
   semengine `v0.1.0-alpha.6` (embeddings off; `graph-lexical` word search on
   by default), a substrate cutover with zero SemStreams imports, and a clean
   storage break (reordered entity IDs, `semengine_config_<org>_<stem>`, boot
   refusal over the old bucket). Acceptance was the Tier 0 graded scorecard on
   alpha.6 (dogfood 32/36, OSH 12/13, R1 36/36). Neural search (04C, #234)
   qualifies after the tag. See ADR-0013 and
   `docs/integration/semengine-adoption-note.md`.
13. `v1.0.0-beta.9` is the onboarding release — the first **non-breaking**
   tag in the beta line (still SemStreams `v1.0.0-beta.161`; no fresh
   storage, no reseed). It closes v1-blocker #184: `docs/QUICKSTART.md` is
   executable truth — CI extracts its `quickstart:single|multi`-marked
   command blocks and runs them verbatim against the public semdev-test
   fixtures (`test/e2e` doc-driver; path-filtered Quickstart workflow), so
   doc drift fails a build. D5 recorded on #184: Docker Compose is the v1
   launcher; `add-one-action-local-start` deferred past v1. It also ships
   the shared status-report contract (#188: `internal/sourcestatus.Report`
   replaces nine duck-typed copies, strict aggregator decode; per-source
   `backpressure` + `boundaries_skipped` now on every status surface) and
   `semsource add ast|repo --project/--version` (#189). New capability
   `onboarding-quickstart`; modified `ingestion-readiness` and
   `cli-onboarding`.
14. `v1.0.0-beta.8` is the git-submodule release (#185, ADR-0012), still on
   SemStreams `v1.0.0-beta.161` (no substrate cutover). Repos with submodules
   ingest completely (clone/pull materialize declared trees at their gitlink
   pins, shallow-first with full-fetch fallback; `submodules: false` opts out),
   loudly (per-path states — materialized / unmaterialized /
   excluded_by_config / declared_but_absent / beyond_cap — on every status
   surface), and with canonical identity (project = resolved-URL slug,
   version = 12-hex gitlink SHA riding `WatchPathConfig.Version`; same pin
   from any parent → byte-identical entity IDs; instance names are
   parent+link-scoped). Ingest walks never cross nested git working trees
   (`internal/gitboundary`); expansion runs at the composition root
   (`internal/subwatch`, boot-configured sources only — runtime adds are
   loud-but-unexpanded). Breaking only for graphs that had accidentally
   ingested submodule code under parent identity (fresh reseed). Known
   upstream dependency: semstreams#986 (config-watcher burst race; SemSource
   defends with a confirm re-put).
15. `v1.0.0-beta.7` targeted SemStreams `v1.0.0-beta.161` — the post-beta.160 reliability and
   lifecycle-control slice on top of
   the intentionally breaking graph/foundation refactor checkpoint (no
   upstream shims; fresh NATS storage mandated on adoption, so deployments upgrade via
   `docker compose down -v` + reseed — the graph re-derives from source). beta.161 makes
   shutdown caller-owned-context: `LifecycleComponent.Stop(ctx)` replaces `Stop(timeout)`,
   `StopAll` takes a bounded context created at the composition root, and stored lifecycle
   contexts are prohibited. It also restores WebSocket path configurability
   (`websocket_path` is honored again; `/ws` stays the default contract path) and attributes
   slow-consumer errors to the responsible subscription. beta.7 adds the asset ingestion
   guards (minified assets never parse into symbols; per-file symbol cap) and typed
   publish-error classification (transients retry idempotently via `Nats-Msg-Id` inside a
   90s budget; measured zero-loss on broker-pause and stream-constriction inductions).
   Ports use the strict
   `PortDefinition` envelope (typed `config` with `kind`); the ownership substrate is deleted —
   SemSource declares local `projection.Contract` intent (named reconcile groups `source` +
   `lifecycle` in `graph/contract.go`) and supersession mutates through the typed CAS client;
   framework component configs defer to beta.160 DefaultConfigs (a declared `ports` section
   replaces defaults wholesale); readiness stays on the `GRAPH_STATUS` KV bucket via
   `OpenCatalogReader`. The `graph.query.searchGraph` and `graph.query.summary` operations
   SURVIVE the query-contract closure (the removals were aggregate Go wrappers and shared
   agentic tool registrations).
16. Core ingestion, governed entity publishing, source manifest/status, fusion
   tools, version diffs, and consumer query integration are present.
17. The default Compose profile is UI-free: `docker compose up` resolves only
   NATS and SemSource (semembed sits behind the `semantic` profile). In deployment documentation, "headless" means
   this omitted workbench profile; it is not the removed `mode: "headless"`
   configuration value, which must continue to fail validation.
18. The opt-in `ui` profile now belongs to SemSource and serves the local `ui/`
   workbench. This is a breaking replacement for the former sibling SemTeams UI
   mapping; SemTeams owns its packaging and consumes unchanged SemSource HTTP,
   MCP, NATS, GraphQL, and governed graph contracts.
19. Release use requires `SEMSOURCE_UI_IMAGE=<tag>@sha256:<digest>` and no sibling
   checkout or host Node.js. Local development is explicit through
   `docker-compose.ui-dev.yml` or `task ui:smoke:dev`; `task ui:e2e` uses the
   lockfile-matched container runner.
20. OpenSpec task 7.3 is complete. Trusted `main` UI publish/smoke jobs verified
   revision `25b2816d14a147c1d6eb7b54e40668b51ba3574a` at manifest digest
   `sha256:43edacf62e7908681e7bedd193d1b18f3ebe8f3de438d417c6c091517020ea20`
   for `linux/amd64` and `linux/arm64`, including registry, local, Compose-rendered,
   and running-container pin proof in
   [Actions run 29693062800](https://github.com/C360Studio/semsource/actions/runs/29693062800),
   attempt 1. All six workflow jobs passed, including `build-and-push` and
   `ui-release-smoke`; the released browser profile passed 6/6. Graph drill-down
   uses the adopted SemStreams #533 facet in `v1.0.0-beta.153` through the existing
   code-context route, with local and real-profile acceptance; GraphQL is not part
   of that slice.
21. Active follow-ups are query-index readiness/scale, GraphQL capabilities
   alignment, code/version intelligence, and federation validation (#184
   easy-button onboarding closed in beta.9; both v1 blockers were done at
   beta.9, and the v1 gate then remaining was SemStreams reaching v1; the
   substrate is now SemEngine). The former upstream
   watches semstreams#986 and #977 are both CLOSED (verified 2026-08-27);
   #977 was fixed structurally in SemStreams `v1.0.0-beta.162`, which deletes
   `internal/lifecyclejoin`. SemSource saw that race locally under
   `go test -race -tags=integration` only while pinned to beta.161; the
   SemEngine cutover retires that pin (`go.mod` requires no SemStreams module,
   ADR-0013).
