# Spec delta: advertised-surface-coverage

## MODIFIED Requirements

### Requirement: Published envelopes decode through the bootstrap registry

Every payload type SemSource publishes as a typed message envelope MUST be registered in the
payload registry `buildPayloadRegistry()` returns, so the envelope decodes to its concrete type.

#### Scenario: A published payload's registration is removed

- **WHEN** the registration for the entity payload is removed
- **THEN** a test decoding a published entity envelope through the bootstrap registry fails
