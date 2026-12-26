## MODIFIED Requirements

### Requirement: Source status reflects delivery truth

Per-source status SHALL count an entity as ingested only once it is confirmed onto the graph stream,
never at acceptance into the send buffer and never provisionally with a later correction. Parse
failures and publish rejections SHALL appear in `error_count` with `last_error` detail, and buffer
drops and terminal publish failures in `error_count` and the loss figures, so a healthy-looking
status implies entities reached the graph substrate.

#### Scenario: Parse failure is visible

- **WHEN** a source file fails to parse during seed or reindex
- **THEN** the source's `error_count` is greater than zero and `last_error` describes the failure

#### Scenario: Rejected entities are not counted as ingested

- **WHEN** entities are rejected by the publish gate or dropped by the publisher
- **THEN** they are excluded from the ingested/confirmed count and reflected in error/drop counts

#### Scenario: Acceptance is not confirmation

- **GIVEN** an entity accepted into the publisher's send buffer whose delivery is not yet confirmed
- **WHEN** the status surface is polled
- **THEN** the entity is absent from the confirmed count, and present in the offered count

#### Scenario: A terminal failure after acceptance is never counted

- **GIVEN** an entity that was accepted for publication and then failed terminally after retries
- **WHEN** the status surface is polled
- **THEN** the entity is absent from the confirmed count at every point in its lifetime, and is
  reflected in the loss figures

#### Scenario: A terminal failure after admission is resent only on an input change or a restart

- **GIVEN** an entity that was accepted for publication and then failed terminally, for example
  because NATS stayed unreachable past the delivery budget
- **WHEN** its source reindexes later and the entity's input is unchanged
- **THEN** the entity is not guaranteed to be published again, and stays reflected in the loss
  figures and the source's `error_count`
- **AND** it is published again when its input changes or the source restarts, and restarting the
  source is the remedy (an automatic resend is tracked in #894)

