## ADDED Requirements

### Requirement: A burst of file changes loses none of them

The shared file watcher SHALL NOT discard a pending change because its consumer is behind: the change SHALL stay pending, and its content SHALL NOT be recorded as seen, until it can be delivered. It MUST keep reading filesystem events meanwhile. When the system reports that its own event queue overflowed, the watcher SHALL read its root again and report every watched file whose content it has not already reported.

#### Scenario: A checkout changes more files than the watcher can hand over at once

- **GIVEN** a watched root and a consumer slower than the burst
- **WHEN** 1,001 files are created, then changed, then deleted
- **THEN** each step reports each file exactly once

#### Scenario: The system's event queue overflows

- **GIVEN** a watched root holding a file whose change produced no event
- **WHEN** the system reports an event overflow
- **THEN** the watcher reports that file

### Requirement: Files already in a new directory are reported

When a directory appears under a watched root, the shared file watcher SHALL watch it and every directory below it, and SHALL report the watched files already in them. Excluded directories, hidden directories and nested repositories MUST NOT be entered.

#### Scenario: A checkout adds a directory of documents

- **WHEN** a directory holding `a.md` and `deep/er/b.md` appears under a watched root
- **THEN** both files are reported once
- **AND** nothing under its `vendor`, its hidden directories or a nested repository is reported
