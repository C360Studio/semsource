# graphrag-access Specification

## Purpose
Make the substrate's corpus-wide thematic search reachable by an agent over MCP, at every tier.
What an answer contains escalates with what the stack provides (entity hits, then community
summaries, then an LLM-synthesized answer), and every result discloses which rung it reached, so a
thinner answer is never mistaken for a richer one.
## Requirements
### Requirement: Corpus-wide thematic search is reachable over MCP

SemSource SHALL expose the substrate's corpus-wide thematic search through the MCP gateway, routing
to the existing semstreams subject `graph.query.searchGraph`, which delegates to
`graph.query.globalSearch` and returns its response unchanged when non-empty. Tool names and argument
shapes are fixed by design.

A tool SHALL NOT be routed to a subject that more than one live handler answers. Where SemSource and
the substrate both subscribe to a subject, the reply is a race between two payload shapes, and a tool
built on it would return a nondeterministic result. A subject SHALL be treated as eligible only once
SemSource has vacated any competing claim on it.

#### Scenario: The roster covers thematic search

- **WHEN** an MCP client lists the gateway's tools
- **THEN** corpus-wide thematic search is reachable through an advertised tool

#### Scenario: A contested subject is not routed to

- **GIVEN** a subject answered by both a SemSource component and a substrate component in the same
  deployment
- **WHEN** a graph-query tool is designed
- **THEN** that subject is not used, and the collision is recorded as a defect to resolve

#### Scenario: A call reaches the substrate handler

- **WHEN** an agent calls the thematic search tool with a query
- **THEN** the substrate's `graph.query.searchGraph` handler serves the request and its response is
  what the tool reports

### Requirement: The surface is available at every tier

No tool on this surface SHALL be gated on clustering. `graph.query.searchGraph` answers through
non-community retrieval paths when no community index exists. Capability differences between tiers
SHALL be disclosed in the result, never expressed by withholding the tool.

#### Scenario: Thematic search answers without clustering

- **GIVEN** a stack running with `enable_clustering` false
- **WHEN** an agent calls the thematic search tool
- **THEN** the call succeeds through a non-community retrieval path rather than being refused

### Requirement: An answer discloses how far it escalated

A thematic search result SHALL disclose which rung of the capability ladder produced it: entity hits
only, community-backed summaries, or an LLM-synthesized answer. The disclosure SHALL be derived from
fields the substrate returns, and SHALL NOT contradict a value the substrate reported.

The result SHALL be a bounded ranked list, not the substrate's payload in full. A search verb ranks
so the caller can follow up; transferring every matched entity's triples costs an order of magnitude
more than the deterministic tools and carries no readable content, since bodies are held by
reference. SemSource SHALL preserve the substrate's own values — entity IDs, community attribution,
answer text, model attribution, degradation — and SHALL invent none. Where the list is capped, the
result SHALL report the true total and that it was truncated.

#### Scenario: A non-community answer says so

- **GIVEN** a stack whose community index is empty
- **WHEN** an agent calls the thematic search tool and receives results
- **THEN** the result states that the answer is not community-backed, so the agent does not read
  semantic similarity hits as thematic community reasoning

#### Scenario: A community-backed answer says so

- **GIVEN** a stack with clustering enabled and a populated community index
- **WHEN** an agent calls the thematic search tool
- **THEN** the result states that the answer is community-backed and carries the community summaries
  the substrate returned

#### Scenario: The result is bounded and honest about it

- **WHEN** a thematic search matches more entities than the result cap
- **THEN** the result carries the capped list, the true total, and a truncation flag

#### Scenario: Substrate values are preserved, not restated

- **WHEN** the substrate reports an answer, a model attribution, or community summaries
- **THEN** those values appear in the result as the substrate gave them

#### Scenario: A ranked list survives a substrate response carrying no digests

- **GIVEN** the substrate returns matched entities without its own digest list
- **WHEN** an agent calls the thematic search tool
- **THEN** the result still carries a ranked match list derived from those entities, never an empty
  one

### Requirement: A template answer is never presented as an LLM answer

Where the substrate returns a synthesized answer, the result SHALL distinguish an LLM-synthesized
answer from the template floor. The presence of a model attribution is the discriminator; the
substrate's degraded flag SHALL NOT be treated as one, because a deployment with no LLM configured
returns a template answer with that flag false by design. The substrate's degraded flag and reason
SHALL still be preserved, since they carry the distinct meaning that an LLM-configured deployment
fell back.

#### Scenario: A template answer on a stack without an LLM

- **GIVEN** a stack with clustering enabled and no LLM community-summary capability
- **WHEN** an agent calls the thematic search tool and receives a synthesized answer
- **THEN** the result attributes the answer to no model, and does not present it as
  LLM-synthesized even though the substrate's degraded flag is false

#### Scenario: An LLM-configured deployment that fell back

- **GIVEN** a stack with an LLM configured whose synthesis failed or timed out
- **WHEN** an agent calls the thematic search tool
- **THEN** the result carries the substrate's degraded flag and its reason, so the caller can tell
  that per-query synthesis was expected and not delivered

### Requirement: Results are citable

A successful result SHALL carry the attribution the substrate provides: the entity identifier of
every returned entity, and — where the answer is community-backed — the community identifier
together with its level, since an identifier resolves only within its level. An agent SHALL be able
to follow any returned entity with a deterministic query.

#### Scenario: Community attribution survives the gateway

- **WHEN** a tool returns community-backed results
- **THEN** the result carries the community identifier and the level it belongs to

#### Scenario: Entity results are followable

- **WHEN** a tool returns entities
- **THEN** each carries its 6-part entity ID, so the agent can call a deterministic tool on that ID

### Requirement: The graph-query surface stays substrate-owned

SemSource SHALL NOT compute community membership, community summaries, or retrieval rankings
locally; its role is routing, disclosure, and truthful reporting. Dependency rows added by name are not
a ranking: they SHALL follow the substrate's matches and carry no score. Where the pinned semstreams version
does not offer a contract SemSource needs, the gap SHALL be raised as a semstreams issue,
and the affected tool SHALL
state only what it can derive from the substrate's own response.

#### Scenario: A missing substrate signal is not reimplemented

- **WHEN** a retrieval-path signal a tool needs is absent from the pinned semstreams version
- **THEN** the gap is recorded as an upstream ask and the tool derives its disclosure from the
  substrate's returned fields, with no locally computed substitute presented as a substrate signal

### Requirement: Matches carry bounded value properties when the substrate supplies triples

A `graph_search` match SHALL carry a bounded `properties` map of the entity's own value facts, drawn only from a predicate allowlist and only when the substrate response already carries its triples. Values SHALL be the substrate's triple objects; a predicate with several values SHALL render every distinct value, sorted and joined by ` | `. The map SHALL be capped in entries per match and bytes per value. A triple-less response path SHALL render no properties and issue no extra substrate query.

#### Scenario: Config dependency values are answerable in one call

- **WHEN** `graph_search` matches a config dependency entity on a response path that carries the entity's triples
- **THEN** the match's `properties` include the allowlisted config values present on the entity (such as dependency version and kind), so a value question is answerable without a follow-up call

#### Scenario: A multi-valued fact shows every value

- **GIVEN** a Maven dependency declared under both the `compile` and `test` scopes
- **WHEN** `graph_search` matches it on a response path that carries the entity's triples
- **THEN** its `source.config.dependency-scope` property reads `compile | test`, not `compile` alone

#### Scenario: Absence stays absence on triple-less paths

- **WHEN** the substrate response carries digests or bare entity IDs instead of entity triples
- **THEN** matches render without a `properties` map, and no substrate query is issued to fill it

#### Scenario: Rendering stays bounded

- **WHEN** a matched entity carries more allowlisted properties than the per-match cap, or a property value longer than the per-value byte cap
- **THEN** the rendered map is truncated to the caps deterministically, and the match otherwise renders normally

#### Scenario: Non-allowlisted predicates never render

- **WHEN** a matched entity carries triples whose predicates are not on the allowlist (relationship edges, bodies, timestamps)
- **THEN** none of them appear in `properties`, regardless of remaining cap headroom

### Requirement: One entity type does not fill the whole match list

`graph_search` SHALL fetch the substrate's maximum match count, then: "Select up to 25 matches in rank order, initially taking up to 12 per type. Fill remaining slots with the highest-ranked skipped matches regardless of type. Show the selected matches in original rank order." A type is the ID's type segment.
Total and truncation keep their meaning. The rule SHALL apply to every reply shape and SHALL add no tool parameter
or setting.

#### Scenario: A dependency is found among many matching commits

- **GIVEN** a substrate reply whose first 30 matches are commits and whose 31st is a config dependency
- **WHEN** an agent calls `graph_search`
- **THEN** the result holds 25 matches in substrate order: the first 24 commits, then the dependency, with `truncated` true and `total_matches` the substrate's count

#### Scenario: A question only commits match still shows 25 commits

- **GIVEN** a substrate reply of 40 matches, all commits
- **WHEN** an agent calls `graph_search`
- **THEN** the result holds the first 25 commits in substrate order

#### Scenario: A short list is shown whole

- **GIVEN** a substrate reply of 20 matches, 18 of them commits
- **WHEN** an agent calls `graph_search`
- **THEN** the result holds all 20 matches in substrate order and `truncated` is false when the substrate's
  count is 20

### Requirement: A dependency question lists the dependencies it names

When a `graph_search` question asks about versions or dependencies and holds a word that starts a word of a
dependency's name, the result SHALL also carry the matching dependency entities, after the ranked matches, with their
repository and value properties. At most 12 SHALL be added, without a relevance score, and no ranked match SHALL be
removed or repeated. The result SHALL state how many dependencies matched and how many are shown.

#### Scenario: A family name finds each repository's framework

- **GIVEN** one repository requiring `github.com/c360studio/semengine` and another requiring
  `github.com/c360studio/semstreams`
- **WHEN** an agent asks which version of the sem framework module each repository's go.mod requires
- **THEN** at every tier the matches include both dependencies, each with its repository and version, and the result
  names the words it looked for

#### Scenario: Two packages asked together are both listed

- **GIVEN** a manifest declaring `react` and `react-dom`
- **WHEN** an agent asks which versions of react and react-dom are required
- **THEN** the matches include both, each with its version

#### Scenario: The limit does not hide a package the question spells out

- **GIVEN** two repositories declaring `svelte`, and more than 12 dependencies whose names hold a word starting "svelte"
- **WHEN** an agent asks what version of svelte is used
- **THEN** both `svelte` dependencies are listed ahead of those the question does not spell out, and the result says
  more matched than are shown

#### Scenario: Another question is unchanged

- **WHEN** a question asks about neither versions nor dependencies, or names no word to look for
- **THEN** no dependency listing is read and the result is what it was without this rule

#### Scenario: A removed dependency is not reported

- **GIVEN** a dependency whose manifest no longer declares it, marked stale
- **WHEN** a question names it
- **THEN** the rule does not add it

#### Scenario: The dependency list cannot be read

- **WHEN** the listing fails, runs out of the call's remaining time, or is cut short
- **THEN** the ranked matches are still returned, and the result says the dependency list is missing or partial

### Requirement: A project's declared dependencies are listed on request

`graph_search` SHALL accept exactly one nonblank `query` or `dependencies_of`, otherwise return a tool error. `dependencies_of` SHALL list exact project matches across indexed repositories by name, relative manifest path or full project ID, subject to the reply limits. Each project SHALL include its ID, repository, path and direct dependencies from its stored edges with names and any stored versions and scopes. This mode SHALL bypass ranking.

#### Scenario: A Gradle project's dependencies

- **GIVEN** `h2/build.gradle` declares `com.h2database:h2-mvstore:1.4.200` under `implementation`
- **WHEN** `graph_search` is called with `{"dependencies_of": "h2"}`
- **THEN** one project returns with its repository, `declared_in` `h2/build.gradle`, and that dependency with version
  `1.4.200` and scope `implementation`

#### Scenario: Each manifest kind answers

- **GIVEN** a `go.mod`, a `package.json` and a `pom.xml`, each declaring one direct dependency
- **WHEN** each project is asked for by the last part of its name
- **THEN** each returns its one dependency

#### Scenario: Two repositories have the project

- **GIVEN** two repositories each hold a project named `core`
- **WHEN** `dependencies_of` is `core`
- **THEN** both return, each with its own repository, path and dependencies

#### Scenario: A file without a project

- **WHEN** an agent asks for a standalone `common.gradle` or Dockerfile
- **THEN** no project is returned

#### Scenario: Incomplete input

- **WHEN** a project listing still has a cursor at the read limit or a batch omits a required dependency
- **THEN** the tool returns an error without a list or totals

#### Scenario: Both arguments are sent

- **WHEN** `graph_search` is called with `query` and `dependencies_of`
- **THEN** the result has `isError: true` and its text says to send one of them

### Requirement: A dependency list says what it leaves out

The reply SHALL count all matches, show at most 10 projects and 100 rows overall, give direct totals and shown counts per project, count Go indirect dependencies separately and omit their rows. It SHALL state reader limits once per kind. A failed or truncated input listing, failed batch, missing target or declared dependency without its project edge SHALL return a tool error without a list. A project edge its manifest does not declare SHALL be left out.

#### Scenario: A long list is cut

- **GIVEN** a `package.json` declaring 130 dependencies
- **WHEN** its package is asked for
- **THEN** 100 are listed, with `total` 130 and `shown` 100

#### Scenario: Indirect Go dependencies are counted

- **GIVEN** a `go.mod` with 2 direct and 3 indirect requirements
- **WHEN** its module is asked for
- **THEN** the 2 are listed, `total` is 2 and `indirect` is 3

#### Scenario: A Gradle list does not claim to be whole

- **GIVEN** a `build.gradle` declaring `project(':core')` and `com.google.guava:guava:33.0.0-jre`
- **WHEN** its project is asked for
- **THEN** guava is listed, and the note says other modules of the build, version-catalog entries and applied scripts
  are not

#### Scenario: The list cannot be read

- **WHEN** the listing of projects or the read of their dependencies fails
- **THEN** the result has `isError: true` and carries no list

### Requirement: An unknown project and an empty one answer differently

Every reply with results or a miss SHALL describe the indexed state read and warn that ingest may be incomplete. A miss SHALL return `projects: []` and say no match was found in that read. A project with no recorded direct dependencies SHALL return `total: 0` and say none were recorded. Stale projects, Maven module placeholders and files without projects SHALL NOT be listed.

#### Scenario: A name nothing has

- **GIVEN** an indexed project named `sensorhub-core` and none named `sensorhub`
- **WHEN** `dependencies_of` is `sensorhub`
- **THEN** no project returns and the note says this read found no match

#### Scenario: A project with no dependencies

- **GIVEN** a `go.mod` with no requirement
- **WHEN** its module is asked for
- **THEN** the project returns with `total` 0 and a note that no direct dependencies were recorded

#### Scenario: A Maven module is not an empty project

- **GIVEN** a parent `pom.xml` listing `<module>api</module>`, and `api/pom.xml` with artifact `api` and one dependency
- **WHEN** `dependencies_of` is `api`
- **THEN** one project returns, with that dependency

#### Scenario: A removed dependency is not listed

- **GIVEN** a `go.mod` read again after one of its requirements was removed, so neither its manifest nor its project
  names that dependency, whose entity is marked stale
- **WHEN** its project is asked for
- **THEN** it is not listed

#### Scenario: A dependency put back is listed

- **GIVEN** a dependency that its manifest and its project both name again, still marked stale until the next staleness pass
- **WHEN** its project is asked for
- **THEN** it is listed, and the result is not an error

#### Scenario: A source that is not watched lost its last dependency

- **GIVEN** a `watch: false` source whose `go.mod` no longer declares its only requirement, and a stored project that
  still has the old edge
- **WHEN** its module is asked for
- **THEN** the project returns with `total` 0, and the result is not an error

