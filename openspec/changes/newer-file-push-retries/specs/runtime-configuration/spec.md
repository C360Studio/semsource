## MODIFIED Requirements

### Requirement: A newer file replaces the retained components

When the file's version is newer than the retained store's, the push of that file SHALL delete every
retained component its composition lacks, so that a dropped component does not return on a later boot.
An engine deletion error SHALL fail the start. A push interrupted before it stores the file's version
SHALL be retried at the next boot with the same file. A failure of SemSource's own later cleanup SHALL
be logged and SHALL NOT fail the boot.

#### Scenario: A source removed with the CLI stays removed

- **GIVEN** a deployment that has booted once from a file with two sources
- **WHEN** `semsource remove` removes one and the application restarts twice on the same store
- **THEN** the removed source's component is absent on both boots
- **AND** no configuration-difference warning is logged on either

#### Scenario: A corrected source path does not bring the old source back

- **GIVEN** a deployment that has booted once with a source at one path
- **WHEN** the operator changes that source's path, bumps `config_revision`, and restarts twice
- **THEN** only the component for the new path is present on both boots

#### Scenario: The deletion is interrupted

- **GIVEN** a newer file that drops a component, and a push of it interrupted before the deletion
- **WHEN** the next boot with the same file succeeds
- **THEN** the push has been retried
- **AND** the component is absent from the retained store and from the running configuration
- **AND** no warning names it as retained-only
