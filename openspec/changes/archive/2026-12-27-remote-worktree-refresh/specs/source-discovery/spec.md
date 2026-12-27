## ADDED Requirements

### Requirement: A remote multi-branch source's branches follow their remote

Before a remote multi-branch source's components seed, boot SHALL fast-forward each admitted branch that already had a local branch to its remote tip, fetching only that branch and updating no remote-tracking ref; one that cannot reach the tip SHALL stay admitted at its commit and be named in the discovery `error`. When watched, a branch on the directory the source's clone updates SHALL NOT fetch; every other admitted branch SHALL follow its branch each poll.

#### Scenario: Admitted remote branches are at their remote tips after a restart

- **GIVEN** a remote multi-branch source matching `main` and `feature/*` whose boot admitted and ingested `main`, the default branch, and `feature/b`
- **WHEN** SemSource stops, a commit is added to each of `main` and `feature/b` on the remote, and SemSource restarts
- **THEN** at ready each branch's checkout is at its new commit and its entities carry that commit's content

#### Scenario: Boot's refresh moves no remote-tracking ref

- **GIVEN** a remote multi-branch source whose checkout maps `main` to `origin/main` and whose boot admitted `main` and `feature/b` before
- **WHEN** boot refreshes both branches after a commit was added to each on the remote
- **THEN** every remote-tracking ref is as it was before the refresh

#### Scenario: While running, each checkout has one writer

- **GIVEN** a watched remote multi-branch source matching `main` and `feature/*` whose boot admitted `main`, the default branch, and `feature/b`
- **WHEN** a commit is added to each of `main` and `feature/b` on the remote after the watches have started
- **THEN** only the clone fetches into the checkout `main` shares with it, and only feature/b's git source fetches into feature/b's worktree
- **AND** a later change event from each branch's git source carries its own branch's commit, under its own branch's entity IDs

#### Scenario: An operator's own clone given as the source's path follows its branch

- **GIVEN** a watched remote multi-branch source with a `path` to an existing clone on `main`, its matching URL, `branches` `main` and `feature/*`, and a separate workspace directory
- **WHEN** a commit is added to `main` on the remote after the watches have started
- **THEN** main's branch git source fetches it into the clone at `path` and a later change event carries that commit

#### Scenario: The clone's checkout reached through another path is still shared

- **GIVEN** a watched remote multi-branch source whose workspace directory is given through a symlink or a relative path, and whose boot admitted `main` on the clone's checkout
- **WHEN** a commit is added to `main` on the remote
- **THEN** main's branch git source fetches nothing, and a later change event carries the commit once the clone has pulled it

#### Scenario: A remote branch that cannot be fast-forwarded stays admitted

- **GIVEN** a remote multi-branch source whose boot admitted `feature/b`
- **WHEN** `feature/b` is force-pushed on the remote to a commit that does not descend from the worktree's, and SemSource restarts
- **THEN** `feature/b` stays admitted at its checked-out commit and the discovery `error` names it
