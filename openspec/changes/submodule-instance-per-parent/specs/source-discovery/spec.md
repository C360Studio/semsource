## ADDED Requirements

### Requirement: Each parent source owns its submodule instance names

Boot discovery SHALL build a submodule's instance names from a parent slug unique to the declaring source: its `project` or checkout folder name, then a fixed-length hash of its declared `url` and `path`. No two declared parents SHALL build one submodule instance name; the slug SHALL NOT enter entity identity. At the first boot under this slug, each recorded submodule component SHALL keep its enabled or disabled state under its new name.

#### Scenario: Two parents with one folder name build their own names

- **GIVEN** a `git` source with `url` `https://github.com/acme/app` and `path` `/work/upstream/app`, and a `git` source with `url` `https://github.com/fork/app` and `path` `/work/fork/app`, both linking submodule `lib` at one pin
- **WHEN** SemSource boots
- **THEN** each source's `lib` ast, docs and config components have instance names the other source does not build
- **AND** the entity IDs the two `lib` ast components emit are the same

#### Scenario: A fork's removal does not turn off upstream

- **GIVEN** the same two sources, and a runtime removal disabled the fork's `lib` components at an older pin
- **WHEN** the fork moves its `lib` pin to upstream's and SemSource restarts, in either declaration order
- **THEN** the fork's `lib` components at the new pin are disabled, upstream's are enabled, and upstream's status reports nothing removed for `lib`

#### Scenario: A removal survives a moved pin while the other parent is absent

- **GIVEN** the same two sources with the fork's `lib` components disabled by a runtime removal
- **WHEN** upstream's checkout is missing (or its source is dropped) and the fork moves its `lib` pin and SemSource restarts
- **THEN** the fork's `lib` components at the new pin are disabled and the older ones are gone

#### Scenario: An emptied submodule tree keeps its removal quiet

- **GIVEN** the same two sources with the fork's `lib` components disabled by a runtime removal
- **WHEN** the fork's `lib` tree is emptied (`git submodule deinit`, or a clone without `--recurse-submodules`) and SemSource restarts, and `lib` is then initialized while SemSource runs
- **THEN** the fork's discovery status lists `lib` as removed and reports no pending `added` for it, and `restart_required` stays false

#### Scenario: The upgrade renames without losing a removal

- **GIVEN** a configuration written before this change, in which two parent sources shared one `lib` instance name per kind, that name disabled by a runtime removal and its stored root under upstream's checkout, for either pair: `/work/upstream/app` and `/work/fork/app`, or `git` sources `/work/app` and `/work/app-fork` both declaring `project` `app`
- **WHEN** SemSource boots with this change, with upstream present, with upstream dropped and the fork's `lib` pin moved, or with upstream's checkout missing
- **THEN** each present parent's `lib` components under its new names are disabled, the fork's `lib` is reported removed, and the shared name is gone unless a parent still records it
- **AND** a second boot writes nothing

#### Scenario: The upgrade keeps a removal of an emptied link

- **GIVEN** the same configuration for either pair, with the fork's `lib` tree emptied (`git submodule deinit`) and upstream dropped
- **WHEN** SemSource boots with this change, `lib` is then initialized while SemSource runs, and SemSource restarts
- **THEN** after the first boot the shared name is held, the fork's status lists `lib` as removed, and the runtime check reports nothing pending for it
- **AND** after the restart the fork's `lib` components under its new names are disabled and the shared name is gone

#### Scenario: The upgrade keeps a removal of a nested link beneath an empty link

- **GIVEN** a configuration written before this change for `git` sources `/work/app` and `/work/app-fork` both declaring `project` `app`, whose submodule `a` links `sub-b`, with the shared `a/sub-b` name disabled by a runtime removal and its stored root under `/work/app`
- **WHEN** upstream is dropped, the fork is re-cloned without submodules, SemSource boots with this change, the submodules are then initialized recursively while SemSource runs, and SemSource restarts
- **THEN** after the first boot the shared `a/sub-b` name is held, the fork's status lists `a/sub-b` as removed, and the runtime check reports no pending `added` for `a/sub-b`
- **AND** after the restart all three of the fork's `a/sub-b` components under its new names are disabled and the shared name is gone

#### Scenario: The upgrade re-indexes an enabled submodule once under the same IDs

- **GIVEN** a configuration written before this change with a parent's `lib` components enabled under the old names
- **WHEN** SemSource boots with this change
- **THEN** the old names are removed, the new names are admitted enabled with the same project and version, and a second boot writes nothing

## REMOVED Requirements

### Requirement: A submodule instance name several parents build stays enabled unless every parent removed it

**Reason**: Each parent source now builds its own submodule instance names (#914), so no two declared parents build one name.

**Migration**: None for operators; the first boot after upgrade renames every discovered submodule component and keeps each one's enabled or disabled state.
