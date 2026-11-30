## MODIFIED Requirements

### Requirement: Discovery failures are typed status and never fail boot

A discovery failure SHALL NOT fail boot. Each discovering source SHALL report a discovery `state`: `ok`, `awaiting_checkout` (no checkout yet), `listing_failed` (with the error), `refused` (its path is not a repository's top level), or `capped` (with matches left out). On `listing_failed` or `awaiting_checkout` the previously recorded discovery-owned components SHALL be kept; on `refused` those recorded for that parent alone MUST NOT start. Discovery SHALL NOT be reported only as a log warning.

#### Scenario: First boot of a remote multi-branch source

- **GIVEN** a remote multi-branch source whose checkout does not exist yet
- **WHEN** SemSource boots
- **THEN** boot succeeds, the clone component is admitted, and its discovery state is `awaiting_checkout`
- **AND** once the clone exists the runtime check reports the matching branches as pending

#### Scenario: A listing failure keeps admitted branches

- **GIVEN** a boot that admitted `feature/a`
- **WHEN** the next boot cannot list the repository's branches
- **THEN** `feature/a` stays admitted and the state is `listing_failed` with the error

#### Scenario: A refused parent's recorded children do not start

- **GIVEN** a store kept from an earlier boot whose record gives a multi-branch `repo` parent an enabled branch component, and the parent's path is now a plain subdirectory of a repository whose checkout that component reads
- **WHEN** SemSource boots
- **THEN** boot succeeds, the parent's discovery state is `refused` with an error naming the repository's top level, and the component is absent from the configuration the service manager starts
- **AND** the next ownership record no longer names it for that parent

#### Scenario: A refused parent leaves independently admitted components

- **GIVEN** a refused parent whose previous record names a component that the configuration file also generates, or that another parent's discovery admits or keeps
- **WHEN** SemSource boots
- **THEN** that component stays in the configuration in effect
