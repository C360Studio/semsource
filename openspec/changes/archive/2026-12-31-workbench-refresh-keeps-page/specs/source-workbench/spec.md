## MODIFIED Requirements

### Requirement: Readiness display refreshes

The open workbench SHALL re-check readiness, sources and project summary without a reload: every 10 seconds while not
ready or after a failed check, otherwise every 30 seconds. Checks SHALL retain same-project data and panel state for unchanged routes and contracts. A not-ready panel SHALL refuse new queries. The overall-readiness banner SHALL reflect (or name)
the dependencies it covers, never reporting blanket readiness while an advertised dependency is still building or the
last check failed.

#### Scenario: Panel unlocks on readiness

- **WHEN** the semantic index becomes ready while the page is open
- **THEN** the code search panel becomes usable without a manual reload

#### Scenario: A check runs during an investigation

- **GIVEN** the page shows sources, a project summary, search results and a graph
- **WHEN** a background check is in flight
- **THEN** all of them stay on screen with their selections, and no loading text replaces them

#### Scenario: The backend restarts

- **GIVEN** everything was ready and the page shows search results and a graph
- **WHEN** a later check fails
- **THEN** a banner says the workbench is disconnected and that the page shows the last loaded data
- **AND** overall readiness reads unknown
- **AND** the search and graph panels keep their queries, results and selections
- **AND** the banner goes away after the next successful check

#### Scenario: A file save leaves an index briefly behind

- **GIVEN** the search and graph panels show results
- **WHEN** a check reports their capabilities as `not_ready` with the same route and contract
- **THEN** each panel shows the supplied reason, disables submit and retry, and keeps its results
- **AND** submit is enabled again after a check reports the capability ready
- **AND** both panels always label displayed results “Query results. Readiness checks do not refresh these results.”

#### Scenario: Only one resource fails to refresh

- **GIVEN** the page shows a source inventory or project summary
- **WHEN** a check succeeds for readiness but that resource is not ready or fails
- **THEN** the last good data stays on screen together with the reason it could not be refreshed

#### Scenario: The backend comes back as another project

- **GIVEN** the page shows data for one project key
- **WHEN** a check reports a different project key
- **THEN** the earlier project's sources, summary, search results and graph are dropped
