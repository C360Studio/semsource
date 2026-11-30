## ADDED Requirements

### Requirement: A confirmed refusal retires the refused parent's sole components

A discovering source SHALL report `refused` only when its path and the top level git reports for it both exist and are different directories; a lookup that cannot establish both SHALL report `listing_failed`. On `refused`, every previously recorded component owned by that parent alone MUST be absent from the configuration in effect before the service manager starts, while a component the configuration file generates or another parent admits or keeps SHALL stay.

#### Scenario: A refused parent's recorded children do not start

- **GIVEN** a store kept from an earlier boot whose record gives a multi-branch `repo` parent an enabled branch component, and the parent's path is now a plain subdirectory of a repository whose checkout that component reads
- **WHEN** SemSource boots
- **THEN** boot succeeds, the parent's discovery state is `refused` with an error naming the repository's top level, and the component is absent from the configuration the service manager starts
- **AND** the next ownership record no longer names it for that parent

#### Scenario: An unconfirmed lookup keeps the children

- **GIVEN** the same kept record and enabled component, and a top-level lookup that cannot be confirmed because the directory git reports cannot be found
- **WHEN** SemSource boots
- **THEN** the state is `listing_failed` and the component stays in the configuration in effect

#### Scenario: A refused parent leaves independently admitted components

- **GIVEN** a refused parent whose previous record names a component that the configuration file also generates, or that another parent's discovery admits or keeps
- **WHEN** SemSource boots
- **THEN** that component stays in the configuration in effect

#### Scenario: A parent refused while running asks for a restart only when one would change something

- **GIVEN** a running deployment whose multi-branch parent was admitted at boot
- **WHEN** the parent's path stops being a repository's top level and the runtime check runs
- **THEN** status reports `refused`, each branch boot admitted for it as a pending `removed` entry, and `restart_required: true`
- **AND** a parent for which boot admitted nothing reports `refused` without `restart_required`, and no configuration is written in either case

## MODIFIED Requirements

### Requirement: Discovery failures are typed status and never fail boot

A discovery failure SHALL NOT fail boot. Each discovering source SHALL report a discovery `state`: `ok`, `awaiting_checkout` (a remote source with no checkout yet), `listing_failed` (with the error), `refused` (with the error), or `capped` (with the number of matches not admitted). On `listing_failed` or `awaiting_checkout`, the previously recorded discovery-owned components SHALL be kept. Discovery SHALL NOT be reported only as a log warning.

#### Scenario: First boot of a remote multi-branch source

- **GIVEN** a remote multi-branch source whose checkout does not exist yet
- **WHEN** SemSource boots
- **THEN** boot succeeds, the clone component is admitted, and its discovery state is `awaiting_checkout`
- **AND** once the clone exists the runtime check reports the matching branches as pending

#### Scenario: A listing failure keeps admitted branches

- **GIVEN** a boot that admitted `feature/a`
- **WHEN** the next boot cannot list the repository's branches
- **THEN** `feature/a` stays admitted and the state is `listing_failed` with the error
