## ADDED Requirements

### Requirement: Boot discovers a remote multi-branch source's branches from the remote

For a multi-branch source with a URL whose checkout exists, boot SHALL first reconcile the checkout's origin with the URL; a checkout from another repository SHALL be `listing_failed`, keep prior components, and fetch and create nothing. Boot SHALL list branches with `git ls-remote --heads` once for matching, cap and admission, and fetch each new admitted branch at depth 1 without adding a fetch refspec; a failed fetch SHALL be named in `error` and not admitted.



#### Scenario: A remote feature branch is admitted after a restart

- **GIVEN** a remote multi-branch source matching `feature/*` whose shallow checkout holds only the default branch
- **WHEN** the remote has branch `feature/b` and SemSource restarts
- **THEN** `feature/b`'s components are admitted and its entities are ingested

#### Scenario: A branch deleted on the remote does not break the default branch

- **GIVEN** a remote multi-branch source whose boot admitted `feature/a`
- **WHEN** `feature/a` is deleted on the remote
- **THEN** the default branch's clone keeps pulling new commits
- **AND** the next boot does not admit `feature/a`

#### Scenario: A checkout from another repository is refused at boot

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

For a multi-branch source with a URL, the runtime check SHALL list branches from the remote, SHALL NOT fetch or change origin, and SHALL list it every `branch_poll_interval` (five minutes when unset), never sooner because another source's interval is shorter. Local sources keep their timing.

#### Scenario: A branch created or deleted on the remote is reported, not fetched

- **GIVEN** a running deployment that admitted remote branch `feature/a`
- **WHEN** `feature/b` is created and `feature/a` is deleted on the remote
- **THEN** status reports `restart_required: true` with `feature/b` `added` and `feature/a` `removed`
- **AND** nothing is fetched into the checkout and no worktree is created

#### Scenario: A remote is listed at its own interval

- **GIVEN** a running deployment with a local multi-branch source and a remote one with no `branch_poll_interval`
- **WHEN** the runtime check runs for ten minutes
- **THEN** the local source is listed at today's interval and the remote one twice, once every five minutes
