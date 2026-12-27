## ADDED Requirements

### Requirement: Two git sources of one remote repository on different branches are refused

SemSource SHALL refuse, without contacting the remote, two enabled git-source components of one instance whose configured branches differ (unset differs from set), counting a remote multi-branch source's clone as a git source on its `branch`. It MUST refuse at `semsource validate`, at `semsource run` before NATS, at boot, and at an `add_source` against a discovery-owned name, naming both sources, both branches and the remedy. Checkout paths, instance names and entity IDs SHALL NOT change.

#### Scenario: Two single-branch sources of one URL on different branches are refused
- **GIVEN** a config with `repo` sources for one URL, one with `branch: main` and one with `branch: feature/b`
- **WHEN** `semsource validate` runs
- **THEN** it fails with an error naming both sources, `main` and `feature/b`
- **AND** `semsource run` refuses to start with the same error

#### Scenario: A single-branch source beside a remote multi-branch source of its URL is refused
- **GIVEN** a config with a remote multi-branch source for a URL with `branches` `main` and `feature/*` and no `branch`
- **AND** a `git` source for the same URL with `branch: feature/b`
- **WHEN** `semsource validate` runs, and when `semsource run` boots, on the first boot and on a later one
- **THEN** each fails with an error naming the clone and the `git` source and their branches, before any component is written

#### Scenario: One source listed twice is still one source
- **GIVEN** two `repo` sources for one URL with the same `branch`
- **WHEN** the config is validated
- **THEN** no collision is reported

#### Scenario: A default-branch source beside a multi-branch source of its URL is admitted
- **GIVEN** a remote multi-branch source for a URL with `branches` `feature/*` and no `branch`
- **AND** a `repo` source for the same URL with no `branch`
- **WHEN** the config is validated and boots
- **THEN** no collision is reported

#### Scenario: A runtime add on another branch under a discovered clone's name is refused
- **GIVEN** a running deployment whose remote multi-branch source's clone runs under the name boot discovery owns
- **WHEN** an `add_source` request adds a `git` source for the same URL with `branch: feature/b`
- **THEN** the reply carries error code `validation_failed` naming the clone and both branches
- **AND** the desired manifest is unchanged

#### Scenario: An admitted single-branch source keeps its checkout and identity
- **GIVEN** a deployment whose only source for a URL is a `repo` source with `branch: feature/b`, seeded before the upgrade
- **WHEN** the upgraded SemSource boots
- **THEN** no collision is reported, the source uses the same checkout without cloning, and its entity IDs are unchanged
