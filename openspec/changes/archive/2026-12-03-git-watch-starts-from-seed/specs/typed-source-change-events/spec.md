## ADDED Requirements

### Requirement: A git source's watch starts from the commit its seed built from

A git source whose seed succeeded SHALL start its poll loop on the seed's checkout and make its first comparison against the HEAD the seed used to build the branch state, handed over by the seed, so a commit landing between the seed and the watch start produces a change event on the first poll. Starting that watch MUST NOT contact the remote; an unreachable remote is then an ordinary failed poll, counted and retried. A watch started without a seed resolves its checkout as before.

#### Scenario: A commit made between the seed and the watch start is published

- **GIVEN** a git source whose seed built its branch state from commit A
- **WHEN** commit B is made on its branch, locally for a path source or on the remote for a URL source, before its watch starts
- **THEN** the first change event after the watch starts carries B's commit entity state

#### Scenario: A remote unreachable at watch start leaves a running poll loop

- **GIVEN** a URL-only git source whose seed succeeded, and whose remote is then removed
- **WHEN** its watch starts
- **THEN** the watch starts without error and each poll adds one to the source's error count
- **AND** once the remote is restored and a commit is pushed to it, a change event carries that commit's entity state
