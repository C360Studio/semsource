## ADDED Requirements

### Requirement: Status reports whether doc-to-code links have landed

`/source-manifest/status`, and so MCP `source_status`, SHALL carry a `doc_links` object whose `state` is
`pending`, `retrying`, `gave_up`, `reconciled` or `none_requested` for the links-only work owed by sources indexed
once, with a `reason` unless `reconciled` or `none_requested`. When the staleness service does not answer, the
object SHALL state `available: false` with a reason; the key SHALL NOT be omitted. `phase` SHALL keep its meaning.

#### Scenario: Links not yet landed at ready

- **GIVEN** a fresh store with a source indexed once whose links-only pass has not yet succeeded, and no source or
  retry bound has given up
- **WHEN** a consumer reads status after `phase` is `ready`
- **THEN** `doc_links.state` is `pending` or `retrying` with a `reason`

#### Scenario: The request not yet sent is still owed

- **GIVEN** a source indexed once whose seed has settled but whose links request has not been accepted, and no
  terminal failure has been reported
- **WHEN** a consumer reads status
- **THEN** `doc_links.state` is `pending`, not `none_requested` or `reconciled`

#### Scenario: Links landed

- **GIVEN** every source indexed once has had its links request accepted
- **WHEN** a successful links-only pass has covered every accepted request
- **THEN** `doc_links.state` is `reconciled` and `doc_context` answers carry the passages' links

#### Scenario: The service's retry bound gives up until the next accepted request

- **GIVEN** the staleness service's links-only retrying has passed its bound, and no source reports `gave_up`
- **WHEN** a consumer reads status
- **THEN** `doc_links.state` is `gave_up` with a reason
- **AND WHEN** a later links request is accepted
- **THEN** the state is `pending` or `retrying`, and becomes `reconciled` only once a pass covers it

#### Scenario: A source's terminal failure holds the aggregate

- **GIVEN** a source indexed once whose settlement failed or whose visibility or send wait ran out, so it reports
  `gave_up`
- **WHEN** another source's links request is accepted and its pass succeeds, and the staleness service answers
- **THEN** `doc_links.state` stays `gave_up` while that source reports it

#### Scenario: Only watched sources

- **GIVEN** a deployment whose sources are all watched or swept
- **WHEN** a consumer reads status
- **THEN** `doc_links.state` is `none_requested`

#### Scenario: Staleness service unavailable

- **WHEN** the staleness service does not answer within the readiness timeout
- **THEN** `doc_links` reports `available: false` with a reason, and the rest of the status payload is returned
