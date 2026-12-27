## MODIFIED Requirements

### Requirement: A git source reports the commit and fetch its graph rests on

Every status surface SHALL report, for each git source, `head_commit`: the full SHA used to build the git states it last handed to publication. A git source that fetches SHALL report `last_fetch_at`, set by its seed's clone or pull and by each poll whose fetch and tip check succeed; a source that never fetches omits it. A failed poll SHALL set `last_error` with code `WATCH_FAILED` until a fully successful poll, and MUST NOT change the source's phase or the aggregate phase.

#### Scenario: A pushed commit advances both fields

- **GIVEN** a watched git source whose only configured location is the URL of another repository
- **WHEN** a commit is added to that repository and a poll hands off its change event
- **THEN** the source's `head_commit` is that commit's full SHA
- **AND** its `last_fetch_at` is not earlier than the time the commit was added

#### Scenario: An unchanged poll advances only the fetch time

- **GIVEN** a seeded URL-only git source whose remote has not changed
- **WHEN** a poll fetches successfully
- **THEN** `last_fetch_at` has advanced and `head_commit` is the seed's commit

#### Scenario: A failed fetch keeps both fields

- **GIVEN** a seeded URL-only git source
- **WHEN** a poll fails to fetch, to fast-forward, or finds the checkout is not the remote tip because the remote rewound
- **THEN** `head_commit` and `last_fetch_at` keep their prior values
- **AND** `last_error` has code `WATCH_FAILED`, a message naming the cause, and the failure's timestamp
- **AND** the source's phase and the aggregate phase are unchanged

#### Scenario: A failed rebuild after a successful fetch keeps the commit

- **GIVEN** a seeded URL-only git source whose remote gained a commit
- **WHEN** a poll fetches it and then fails to read HEAD or to build the new states
- **THEN** `last_fetch_at` has advanced, `head_commit` keeps its prior value, and `last_error` has code `WATCH_FAILED`

#### Scenario: A checkout that moves during a rebuild hands off one revision

- **GIVEN** a watched git source whose poll found commit B
- **WHEN** the checkout moves to a later commit C before the rebuild of B completes
- **THEN** the change event carries B's commit and branch states and not C's
- **AND** `head_commit` is B until a later poll hands off C

#### Scenario: A branch switch during a rebuild hands off one branch and its commit

- **GIVEN** a watched git source whose poll found branch `main` at commit B
- **WHEN** the checkout switches to branch `other` at a sibling commit C before the rebuild completes
- **THEN** the change event's branch state is `main` at B, and `head_commit` is B
- **AND** a later event's branch state is `other` at C

#### Scenario: A seed whose build fails after a successful clone reports the fetch

- **GIVEN** a URL-only git source whose seed clones its remote and then fails to build its states
- **THEN** `last_fetch_at` is the time of that clone and `head_commit` is absent

#### Scenario: Seed error, seed success, poll failure and recovery

- **GIVEN** a git source whose first seed attempt failed, so `last_error` is the seed's error
- **WHEN** a later seed attempt succeeds, then a poll fails, then the next poll succeeds fully with HEAD unchanged
- **THEN** `last_error` is absent after the seed succeeds, is `WATCH_FAILED` after the failed poll, and is absent after the recovering poll

#### Scenario: A path source does not report a fetch

- **WHEN** a git source configured with a local path, other than a remote multi-branch source's branch, has seeded
- **THEN** it reports `head_commit` for the commit its seed built from and no `last_fetch_at`

#### Scenario: A remote branch's git source reports only its own fetches

- **GIVEN** a watched remote multi-branch source matching `main` and `feature/*` whose boot admitted `main`, the default branch, and `feature/b`
- **WHEN** both branch git sources have seeded and then feature/b's git source polls and fetches successfully
- **THEN** feature/b's `last_fetch_at` is absent after its seed and is that poll's time after it
- **AND** main's branch git source reports no `last_fetch_at`, and the clone's reports the clone's own fetches
