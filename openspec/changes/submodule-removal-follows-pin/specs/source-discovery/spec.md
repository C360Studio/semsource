## ADDED Requirements

### Requirement: A runtime removal of a submodule follows its link across pin moves

When boot discovery builds a submodule's components for a new pin, each component kind that a runtime removal disabled under the recorded pin of the same parent source and checkout path SHALL be put disabled under the new pin, and the recorded pin's disabled component SHALL be deleted in the same reconcile. Recorded disabled components rooted at or beneath a gitlink that exists without a populated tree SHALL stay recorded and in place.

#### Scenario: A runtime removal of a submodule survives a moved pin

- **GIVEN** a repo source whose submodule `lib` was admitted at gitlink SHA `aaa…` and whose ast component a runtime removal disabled
- **WHEN** the parent moves the `lib` pin to `bbb…` and SemSource restarts
- **THEN** the ast component built for `bbb…` is in the configuration disabled and is not started
- **AND** the docs and config components built for `bbb…` are admitted enabled
- **AND** the ast component recorded for `aaa…` is no longer in the configuration

#### Scenario: A removal survives a boot before submodule init

- **GIVEN** a repo source whose submodule `lib` had all three components disabled by runtime removals at `aaa…`
- **WHEN** the parent is re-cloned without submodules at the same path with `lib` pinned to `bbb…`, SemSource boots, `lib` is then initialized and SemSource restarts
- **THEN** after the first boot the `aaa…` components are still in the configuration disabled, and status reports no pending entry for `lib` once it is initialized
- **AND** after the restart the components built for `bbb…` are disabled and the `aaa…` components are gone

#### Scenario: A nested submodule's removal survives a boot before recursive init

- **GIVEN** a repo source whose submodule `a` links submodule `sub-b`, and runtime removals disabled all three components of `a/sub-b`
- **WHEN** `a` is bumped to a commit that moves the `sub-b` pin, the parent is re-cloned without submodules at the same path, SemSource boots, the submodules are then initialized recursively and SemSource restarts
- **THEN** after the first boot the `a/sub-b` components are still in the configuration disabled, and status reports no pending entry for `a/sub-b` once it is initialized
- **AND** after the restart the components built for the new `sub-b` pin are disabled and the old ones are gone

#### Scenario: Another link to the same submodule keeps its own components

- **GIVEN** two parent sources that link the same submodule at the same pin, and a runtime removal disabled the ast component of the first parent's link only
- **WHEN** both parents move the pin and SemSource restarts
- **THEN** only the first parent's ast component is disabled under the new pin

## MODIFIED Requirements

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


#### Scenario: A moved pin of a fully removed submodule asks for no restart

- **GIVEN** a running deployment whose submodule `lib` has its ast, docs and config components all disabled by runtime removals
- **WHEN** the parent moves the `lib` pin, populates an empty `lib` tree, or removes the `lib` link
- **THEN** status reports no pending entry for `lib` and `restart_required: false`
- **AND** a submodule with any component still enabled reports a moved pin as a pending `submodule` `changed` entry
