## ADDED Requirements

### Requirement: Status reports whether doc-to-code links have landed

`/source-manifest/status`, and so MCP `source_status`, SHALL carry a `doc_links` object whose `state` is
`pending`, `retrying`, `gave_up`, `reconciled` or `none_requested` for the links-only work owed by sources indexed
once, with a `reason` unless `reconciled` or `none_requested`. When the staleness service does not answer, the
object SHALL state `available: false` with a reason; the key SHALL NOT be omitted. `phase` SHALL keep its meaning.

#### Scenario: Links not yet landed at ready

- **GIVEN** a fresh store with a source indexed once whose links-only pass has not yet succeeded
- **WHEN** a consumer reads status after `phase` is `ready`
- **THEN** `doc_links.state` is `pending` or `retrying` with a `reason`

#### Scenario: The request not yet sent is still owed

- **GIVEN** a source indexed once whose seed has settled but whose links request has not been accepted
- **WHEN** a consumer reads status
- **THEN** `doc_links.state` is `pending`, not `none_requested` or `reconciled`

#### Scenario: Links landed

- **GIVEN** every source indexed once has had its links request accepted
- **WHEN** a successful links-only pass has covered every accepted request
- **THEN** `doc_links.state` is `reconciled` and `doc_context` answers carry the passages' links

#### Scenario: Retrying stopped

- **WHEN** the staleness service's links-only retrying passes its bound, or a source's visibility wait does
- **THEN** `doc_links.state` is `gave_up` with a reason until a later request is accepted

#### Scenario: Only watched sources

- **GIVEN** a deployment whose sources are all watched or swept
- **WHEN** a consumer reads status
- **THEN** `doc_links.state` is `none_requested`

#### Scenario: Staleness service unavailable

- **WHEN** the staleness service does not answer within the readiness timeout
- **THEN** `doc_links` reports `available: false` with a reason, and the rest of the status payload is returned
