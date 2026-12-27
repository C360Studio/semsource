## ADDED Requirements

### Requirement: Boot discovers a remote multi-branch source's branches from the remote

For a multi-branch source with a URL whose checkout exists, boot SHALL require it to be a repository top level, as for local sources, then reconcile its origin with the URL; another repository's checkout SHALL be `listing_failed` keeping prior components and fetching or creating nothing. Boot SHALL list branches with `git ls-remote --heads` once for matching, cap and admission, fetching each new admitted branch at depth 1 with no added refspec; a failed fetch is named in `error`, not admitted.



#### Scenario: A remote feature branch is admitted after a restart

- **GIVEN** a remote multi-branch source matching `feature/*` whose shallow checkout holds only the default branch
- **WHEN** the remote has branch `feature/b` and SemSource restarts
- **THEN** `feature/b`'s components are admitted and its entities are ingested

#### Scenario: A branch deleted on the remote does not break the default branch

- **GIVEN** a remote multi-branch source whose boot admitted `feature/a`
- **WHEN** `feature/a` is deleted on the remote
- **THEN** the default branch's clone keeps pulling new commits
- **AND** the next boot does not admit `feature/a`

#### Scenario: A workspace path nested in another checkout is refused without touching its origin

- **GIVEN** a remote multi-branch source whose workspace path exists as a plain directory inside another repository's checkout
- **WHEN** SemSource boots
- **THEN** the state is `refused`, the enclosing repository's origin is unchanged, and nothing is fetched and no worktree is created

#### Scenario: A checkout from another repository is not used at boot

- **GIVEN** a remote multi-branch source for `widgets_core` whose slug's checkout was cloned from `widgets-core`, and a boot that admitted `feature/a`
- **WHEN** SemSource restarts
- **THEN** the state is `listing_failed`, `feature/a` stays admitted, and nothing is fetched and no worktree is created

#### Scenario: A checkout cloned over http moves to the configured https URL

- **GIVEN** a remote multi-branch source configured with an `https://` URL whose checkout's origin is the same URL over `http://`
- **WHEN** SemSource boots
- **THEN** the checkout's origin is the configured `https://` URL before any branch is fetched

#### Scenario: An unreachable remote keeps admitted branches

- **GIVEN** a boot that admitted remote branch `feature/a`
- **WHEN** the next boot cannot reach the remote
- **THEN** the state is `listing_failed` with the error and `feature/a` stays admitted

### Requirement: The runtime check lists a remote multi-branch source from the remote at its own interval

For a multi-branch source with a URL, the runtime check SHALL apply the same top-level check, list branches from the remote, SHALL NOT fetch or change origin, and SHALL list it at each `branch_poll_interval` deadline (five minutes when unset), never sooner. Local sources keep their timing.

#### Scenario: A branch created or deleted on the remote is reported, not fetched

- **GIVEN** a running deployment that admitted remote branch `feature/a`
- **WHEN** `feature/b` is created and `feature/a` is deleted on the remote
- **THEN** status reports `restart_required: true` with `feature/b` `added` and `feature/a` `removed`
- **AND** nothing is fetched into the checkout and no worktree is created

#### Scenario: A remote is listed at its own interval

- **GIVEN** a running deployment with a local multi-branch source and a remote one with no `branch_poll_interval`
- **AND** another remote source with `branch_poll_interval` `2m`
- **WHEN** the runtime check runs for ten minutes
- **THEN** the local source is listed at today's interval, the unset remote at minutes 5 and 10, and the `2m` remote at minutes 2, 4, 6, 8 and 10
