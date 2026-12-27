## ADDED Requirements

### Requirement: Two git sources of one remote repository on different branches are refused

SemSource SHALL refuse, offline over declarations, two path-less git sources that share one checkout or one git instance and declare different branches (unset differs from set), a multi-branch clone declaring none. It MUST refuse at `semsource validate`, at `semsource run` before expansion, and at `semsource add` before writing, naming both entries; runtime `add_source` SHALL replace an ordinary entry and refuse only over a discovery-owned clone. It SHALL NOT change checkouts, names or IDs.

#### Scenario: Two single-branch sources of one URL on different branches are refused
- **GIVEN** a config with `repo` sources for one URL, one with `branch: main` and one with `branch: feature/b`
- **WHEN** `semsource validate` runs
- **THEN** it fails with an error naming both entries, `main` and `feature/b`
- **AND** `semsource run` refuses to start with the same error

#### Scenario: A single-branch source beside a remote multi-branch source of its URL is refused before any remote call
- **GIVEN** a remote multi-branch source for a URL with `branches` `main` and `feature/*`, whose checkout exists from an earlier boot
- **AND** a `git` source for the same URL with `branch: feature/b`
- **WHEN** `semsource run` boots
- **THEN** it refuses with an error naming the clone and the `git` entry and their branches
- **AND** the remote received no request and the checkout and its worktrees are unchanged

#### Scenario: Two spellings of one repository on different branches are refused
- **GIVEN** a `repo` source for `https://host/acme/app` with `branch: main`
- **AND** a `git` source for `git@host:acme/app.git` with `branch: feature/b`, which builds another git instance but the same checkout
- **WHEN** the config is validated
- **THEN** it fails naming both entries, their branches and the shared checkout

#### Scenario: An explicit default branch beside a multi-branch clone is refused
- **GIVEN** a remote multi-branch source for a URL whose default branch is `main`
- **AND** a `repo` source for the same URL with `branch: main`
- **WHEN** the config is validated
- **THEN** it fails naming the clone with no declared branch and the `repo` entry with `main`

#### Scenario: Equal declared branches pass the branch guard
- **GIVEN** two `repo` sources for one URL with the same `branch`, or a remote multi-branch source and a `repo` source for its URL, both with no `branch`
- **WHEN** the config is validated
- **THEN** the branch guard reports nothing
- **AND** the other boot checks still apply: a multi-branch source listing the default branch beside an unbranched entry of its URL is refused for sharing the checkout's roots (#349)

#### Scenario: The upgrade note's layout boots over the pre-upgrade checkout
- **GIVEN** a checkout seeded before the upgrade that holds `feature/b`, from a `git` source on `feature/b` written after a `repo` source of its URL
- **AND** the config is changed as the upgrade note says: the `repo` source with no `branch`, and a `repo` source for the URL listing only the non-default branch `feature/b` in `branches`
- **WHEN** SemSource boots
- **THEN** no collision is reported, the clone pulls the default branch in the checkout, and `feature/b` is ingested from its own worktree

#### Scenario: semsource add refuses a second branch without writing the file
- **GIVEN** a config file with a `repo` source for a URL with no `branch`
- **WHEN** `semsource add` adds a `git` source for the same URL with `branch: feature/b`
- **THEN** it fails naming both entries and branches
- **AND** the file's bytes and `config_revision` are unchanged

#### Scenario: A runtime add on a branch under a discovered clone's name is refused
- **GIVEN** a running deployment whose remote multi-branch source's clone runs under a name boot discovery owns, stored with its resolved default branch
- **WHEN** an `add_source` request adds a `git` source for the same URL with `branch: main` or `branch: feature/b`
- **THEN** the reply carries error code `validation_failed` naming the clone, and the desired manifest is unchanged
- **AND** the same request with no `branch` is admitted as today

#### Scenario: A runtime add with another branch updates an ordinary source
- **GIVEN** a running deployment with a `git` source for a URL on `main` that boot discovery does not own
- **WHEN** an `add_source` request adds a `git` source for the same URL with `branch: feature/b`
- **THEN** it replaces that source's git component as today

#### Scenario: An admitted single-branch source keeps its checkout and identity
- **GIVEN** a deployment whose only source for a URL is a `repo` source with `branch: feature/b`, seeded before the upgrade
- **WHEN** the upgraded SemSource boots
- **THEN** no collision is reported, the source uses the same checkout without cloning, and its instance names and entity IDs are unchanged
