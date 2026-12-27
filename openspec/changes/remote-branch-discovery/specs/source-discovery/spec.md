## ADDED Requirements

### Requirement: Remote multi-branch sources discover the remote's branches

For a multi-branch source configured with a URL, boot and the runtime check SHALL list branch names from the remote (`git ls-remote --heads`), not from the checkout's local branches, once the checkout exists. Boot SHALL fetch each admitted branch that has no local branch at depth 1, without adding a fetch refspec to the checkout. A branch whose fetch fails SHALL be named in the discovery `error` and not admitted. The runtime check SHALL NOT fetch.

#### Scenario: A remote feature branch is admitted after a restart

- **GIVEN** a remote multi-branch source matching `feature/*` whose shallow checkout holds only the default branch
- **WHEN** the remote has branch `feature/b` and SemSource restarts
- **THEN** `feature/b`'s components are admitted and its entities are ingested

#### Scenario: A branch created or deleted on the remote is reported, not fetched

- **GIVEN** a running deployment that admitted remote branch `feature/a`
- **WHEN** `feature/b` is created and `feature/a` is deleted on the remote
- **THEN** status reports `restart_required: true` with `feature/b` `added` and `feature/a` `removed`
- **AND** nothing is fetched into the checkout and no worktree is created

#### Scenario: A branch deleted on the remote does not break the default branch

- **GIVEN** a remote multi-branch source whose boot admitted `feature/a`
- **WHEN** `feature/a` is deleted on the remote
- **THEN** the default branch's clone keeps pulling new commits
- **AND** the next boot does not admit `feature/a`

#### Scenario: An unreachable remote keeps admitted branches

- **GIVEN** a boot that admitted remote branch `feature/a`
- **WHEN** the next boot cannot reach the remote
- **THEN** the state is `listing_failed` with the error and `feature/a` stays admitted
