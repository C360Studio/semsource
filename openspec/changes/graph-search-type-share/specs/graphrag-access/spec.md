## ADDED Requirements

### Requirement: One entity type does not fill the whole match list

`graph_search` SHALL ask the substrate for its maximum match count and render at most 25 matches in the
substrate's order. One entity type (the ID's type segment) SHALL take at most 12 rows while a match of another
type is left out; rows no other type can fill go to the next matches by rank. Total and truncation keep their
meaning. The rule SHALL apply to every reply shape and SHALL add no tool parameter or setting.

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
