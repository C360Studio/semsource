## ADDED Requirements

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
