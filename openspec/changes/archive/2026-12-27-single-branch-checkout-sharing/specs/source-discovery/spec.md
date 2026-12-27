## ADDED Requirements

### Requirement: Boot returns a remote multi-branch source's checkout to the default branch before discovery

For a remote multi-branch source with no `path` whose checkout exists, boot SHALL, after reconciling its origin and before admitting branches, resolve the remote's default with `git ls-remote --symref`; when the checkout holds another branch or none, fetch the default if absent and check it out; and move a lone fetch mapping of another head to the default. A failure SHALL be `listing_failed` with the error, keeping prior components and creating no worktree.

#### Scenario: A checkout left on a feature branch returns to the default branch
- **GIVEN** a remote multi-branch source matching `feature/b` whose checkout, seeded on `feature/b`, holds `feature/b` and not the default branch `main`
- **WHEN** SemSource boots
- **THEN** the checkout holds `main` before any branch is admitted
- **AND** `feature/b` is admitted from its own worktree and the clone's pull of `main` succeeds

#### Scenario: The clone keeps pulling the default after its former head is deleted
- **GIVEN** a remote multi-branch source whose checkout, cloned on `feature/b`, an earlier boot returned to `main`
- **WHEN** `feature/b` is deleted on the remote, a commit is added to `main` and SemSource restarts
- **THEN** boot succeeds and the clone's pull of `main` reaches that commit
- **AND** a fetch mapping the operator configured (a wildcard, several mappings) is kept

#### Scenario: An operator's own clone given as `path` keeps its branch
- **GIVEN** a remote multi-branch source with a `path` to an operator's clone on `feature/b`, its URL and `branches` `feature/*`
- **WHEN** SemSource boots, with or without `main` in a linked worktree
- **THEN** the clone stays on `feature/b` and `feature/b` is admitted as before

#### Scenario: A checkout on the default branch is not switched
- **GIVEN** a remote multi-branch source whose checkout holds the default branch `main`
- **WHEN** SemSource boots
- **THEN** no branch is checked out in the checkout and discovery proceeds as before

#### Scenario: A default branch held by another worktree is a listing failure
- **GIVEN** a remote multi-branch source whose checkout holds `feature/b` while a linked worktree holds the default branch `main`
- **WHEN** SemSource boots
- **THEN** the state is `listing_failed` naming the error, prior components are kept, no worktree is created, and other sources boot
