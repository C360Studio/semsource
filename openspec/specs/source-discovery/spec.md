# source-discovery Specification

## Purpose
Discover the branches of multi-branch repo sources and the materialized submodules of repo and git
sources at boot, reconcile them into the composition before it seals (SemEngine ADR-094), and
report, without writing anything, when a restart would admit or retire any of them (#216).
## Requirements
### Requirement: Discovery takes effect at the boot that finds it

At boot, before the service manager is built, SemSource SHALL reconcile the configuration in effect so that it holds a component set for each branch that matches a multi-branch source's patterns and each materialized submodule of a repo or git source, and holds no discovery-owned component whose branch, submodule, or parent source is gone. This SHALL hold whether the file or the retained configuration won arbitration. Each boot SHALL record the component names discovery admitted per parent in the next-boot manifest, and reconciliation SHALL delete only recorded names, including those of a parent that left the configuration. It SHALL NOT re-enable a discovery-owned component that a runtime removal disabled.

#### Scenario: A branch created between boots is admitted on a retained store

- **GIVEN** a deployment that booted once with a multi-branch source matching `feature/*`
- **WHEN** branch `feature/b` is created in the repository and SemSource restarts with the same file and an unchanged `config_revision`
- **THEN** `feature/b`'s components are admitted at that boot and its entities are ingested

#### Scenario: A deleted branch leaves the composition at the next boot

- **GIVEN** a boot that admitted `feature/a`
- **WHEN** the branch is deleted and SemSource restarts
- **THEN** `feature/a`'s components are not admitted
- **AND** components that no boot recorded are unchanged, even when a branch could produce their names

#### Scenario: A materialized submodule expands at boot

- **GIVEN** a repo source whose checkout holds a materialized submodule
- **WHEN** SemSource boots
- **THEN** the submodule's files are ingested under the submodule's URL-slug project and gitlink-SHA version

#### Scenario: A runtime removal survives rediscovery

- **GIVEN** a discovery-owned branch component that a runtime removal disabled
- **WHEN** SemSource restarts and the branch still exists
- **THEN** the component stays disabled

### Requirement: Runtime discovery is read-only and reports what a restart would change

While running, SemSource SHALL periodically compare each discovering source's current branches and submodules with the set admitted at boot, and report the difference on `/source-manifest/status` and `source_status` as a `discovery` block with `restart_required` and per-source `pending` entries (`kind`, `name`, `change`). The check SHALL NOT write configuration, create worktrees, or start or stop components. `restart_required` SHALL be true exactly when a restart would change the admitted set.

#### Scenario: A branch created at run time is reported, not started

- **GIVEN** a running deployment with a multi-branch source
- **WHEN** a new matching branch is created
- **THEN** status reports `restart_required: true` with a pending `branch` `added` entry
- **AND** no component is started and no worktree is created for it

#### Scenario: Nothing changed

- **WHEN** the repository's branches and submodules match the boot-admitted set
- **THEN** status reports `restart_required: false` with no pending entries

### Requirement: Discovery failures are typed status and never fail boot

A discovery failure SHALL NOT fail boot. Each discovering source SHALL report a discovery `state`: `ok`, `awaiting_checkout` (a remote source with no checkout yet), `listing_failed` (with the error), `refused` (with the error), or `capped` (with the number of matches not admitted). On `listing_failed` or `awaiting_checkout`, the previously recorded discovery-owned components SHALL be kept. Discovery SHALL NOT be reported only as a log warning.

#### Scenario: First boot of a remote multi-branch source

- **GIVEN** a remote multi-branch source whose checkout does not exist yet
- **WHEN** SemSource boots
- **THEN** boot succeeds, the clone component is admitted, and its discovery state is `awaiting_checkout`
- **AND** once the clone exists the runtime check reports the matching branches as pending

#### Scenario: A listing failure keeps admitted branches

- **GIVEN** a boot that admitted `feature/a`
- **WHEN** the next boot cannot list the repository's branches
- **THEN** `feature/a` stays admitted and the state is `listing_failed` with the error

### Requirement: A confirmed refusal retires the refused parent's sole components

A discovering source SHALL report `refused` only when its path and the top level git reports for it both exist and are different directories; a lookup that cannot establish both SHALL report `listing_failed`. On `refused`, every previously recorded component owned by that parent alone MUST be absent from the configuration in effect before the service manager starts, while a component the configuration file generates or another parent admits or keeps SHALL stay.

#### Scenario: A refused parent's recorded children do not start

- **GIVEN** a store kept from an earlier boot whose record gives a multi-branch `repo` parent an enabled branch component, and the parent's path is now a plain subdirectory of a repository whose checkout that component reads
- **WHEN** SemSource boots
- **THEN** boot succeeds, the parent's discovery state is `refused` with an error naming the repository's top level, and the component is absent from the configuration the service manager starts
- **AND** the next ownership record no longer names it for that parent

#### Scenario: An unconfirmed lookup keeps the children

- **GIVEN** the same kept record and enabled component, and a top-level lookup that cannot be confirmed because the directory git reports cannot be found
- **WHEN** SemSource boots
- **THEN** the state is `listing_failed` and the component stays in the configuration in effect

#### Scenario: A refused parent leaves independently admitted components

- **GIVEN** a refused parent whose previous record names a component that the configuration file also generates, or that another parent's discovery admits or keeps
- **WHEN** SemSource boots
- **THEN** that component stays in the configuration in effect

#### Scenario: A parent refused while running asks for a restart only when one would change something

- **GIVEN** a running deployment whose multi-branch parent was admitted at boot
- **WHEN** the parent's path stops being a repository's top level and the runtime check runs
- **THEN** status reports `refused`, each branch boot admitted for it as a pending `removed` entry, and `restart_required: true`
- **AND** a parent for which boot admitted nothing reports `refused` without `restart_required`, and no configuration is written in either case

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

