## ADDED Requirements

### Requirement: A source watches the directories it seeds

A watched docs or config source SHALL report a change to every file its seed would read, whatever the root and the directories above the file are named. Seeding and watching SHALL skip the same directories: those named exactly `node_modules` or `.git`, nested repositories, and for docs the root's `openspec/changes`. An image, video or audio source SHALL watch by the same rule. When a root ends up with no watch, the watcher MUST log a warning naming it.

#### Scenario: A document in a hidden or vendor directory is edited

- **GIVEN** a watched docs root whose seed read `.github/a.md`, `vendor/dep/a.md` and `myvendor/a.md`
- **WHEN** each is edited
- **THEN** each edit is reported

#### Scenario: The root itself has a hidden or vendor name

- **GIVEN** a watched docs, config or image root named `.hidden` or `vendor`
- **WHEN** a seeded file under it is edited
- **THEN** the edit is reported

#### Scenario: A skipped directory stays out

- **WHEN** a file under `node_modules` or a nested repository is edited in a watched docs or config root
- **THEN** it is neither seeded nor reported

#### Scenario: Media below a directory that is not watched

- **GIVEN** an image root whose seed read `node_modules/a.png` and an image in a nested repository, since media seeding skips no directory
- **WHEN** one of them is edited
- **THEN** no change is reported, and the next start reads it again

#### Scenario: Nothing under the root can be watched

- **WHEN** a watcher starts on a root and no watch could be registered
- **THEN** it logs a warning that names the root, and the source's other roots are still watched

## MODIFIED Requirements

### Requirement: Files already in a new directory are reported

When a directory appears under a watched root, the shared file watcher SHALL watch it and every directory below it, and SHALL report the watched files already in them. Excluded directories and nested repositories MUST NOT be entered.

#### Scenario: A checkout adds a directory of documents

- **WHEN** a directory holding `a.md`, `deep/er/b.md`, `vendor/d.md` and `.hidden/e.md` appears under a watched root
- **THEN** each of the four is reported once
- **AND** nothing under its `node_modules` or a nested repository is reported
