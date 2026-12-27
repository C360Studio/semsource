## ADDED Requirements

### Requirement: Boot returns a remote multi-branch source's checkout to the default branch before discovery

For a remote multi-branch source whose checkout exists, boot SHALL, after reconciling its origin and before admitting branches, resolve the remote's default branch with `git ls-remote --symref` and, when the checkout holds another branch or none, fetch the default branch if absent and check it out there, so each admitted non-default branch gets its own worktree. A failure SHALL be `listing_failed` with the error, keeping prior components and creating no worktree.

#### Scenario: A checkout left on a feature branch returns to the default branch
- **GIVEN** a remote multi-branch source matching `feature/b` whose checkout, seeded on `feature/b`, holds `feature/b` and not the default branch `main`
- **WHEN** SemSource boots
- **THEN** the checkout holds `main` before any branch is admitted
- **AND** `feature/b` is admitted from its own worktree and the clone's pull of `main` succeeds

#### Scenario: A checkout on the default branch is not switched
- **GIVEN** a remote multi-branch source whose checkout holds the default branch `main`
- **WHEN** SemSource boots
- **THEN** no branch is checked out in the checkout and discovery proceeds as before

#### Scenario: A default branch held by another worktree is a listing failure
- **GIVEN** a remote multi-branch source whose checkout holds `feature/b` while a linked worktree holds the default branch `main`
- **WHEN** SemSource boots
- **THEN** the state is `listing_failed` naming the error, prior components are kept, no worktree is created, and other sources boot
