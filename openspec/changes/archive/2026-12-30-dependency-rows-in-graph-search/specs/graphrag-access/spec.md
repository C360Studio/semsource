## ADDED Requirements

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

## MODIFIED Requirements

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
