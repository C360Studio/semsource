## ADDED Requirements

### Requirement: A remote multi-branch source's branches follow their remote

Before a remote multi-branch source's components start, boot SHALL fast-forward each admitted branch that already had a local branch to its remote tip, fetching only that branch and updating no remote-tracking ref. A branch that cannot reach the tip SHALL stay admitted at its checked-out commit and be named in the discovery `error`. When watched, each branch's git source SHALL follow its branch on every poll as a URL-only git source follows its remote.

#### Scenario: An admitted remote branch is at its remote tip after a restart

- **GIVEN** a remote multi-branch source whose boot admitted and ingested `feature/b`
- **WHEN** SemSource stops, a commit is added to `feature/b` on the remote, and SemSource restarts
- **THEN** at ready feature/b's worktree is at that commit and its entities carry the commit's content

#### Scenario: A commit pushed to an admitted remote branch is ingested while running

- **GIVEN** a watched remote multi-branch source whose boot admitted `feature/b`
- **WHEN** a commit is added to `feature/b` on the remote after its watch has started
- **THEN** a later change event from feature/b's git source carries that commit's entity state
- **AND** the default branch's clone keeps pulling new commits

#### Scenario: A remote branch that cannot be fast-forwarded stays admitted

- **GIVEN** a remote multi-branch source whose boot admitted `feature/b`
- **WHEN** `feature/b` is force-pushed on the remote to a commit that does not descend from the worktree's, and SemSource restarts
- **THEN** `feature/b` stays admitted at its checked-out commit and the discovery `error` names it
