## ADDED Requirements

### Requirement: A caller can ask for the full IDs behind short ones

When a `tools/call` carries `_meta` with `"semsource/full_ids": true`, a fusion-backed read tool's result SHALL carry under
the same `_meta` key a map from repository to short ID to full ID, with one entry for every ID the reply shortened. The
text content SHALL be the same with and without the request. Without it the gateway SHALL add no `_meta`.

#### Scenario: An agent does not ask

- **WHEN** `code_search` is called without that `_meta` key
- **THEN** the result has no `_meta` and its text is unchanged by this requirement

#### Scenario: Two repositories share a short ID

- **GIVEN** a `code_search` reply lists `golang.function.main-go-Start` from `github-com-acme-a` and from
  `github-com-acme-b`
- **WHEN** the call asked for full IDs
- **THEN** each repository's entry maps that short ID to its own entity's full ID

#### Scenario: Dependents are included

- **WHEN** `code_impact` is called with the request and its entries carry short IDs
- **THEN** every shortened node and entry has its full ID in the map, and an ID the reply left full has no entry
