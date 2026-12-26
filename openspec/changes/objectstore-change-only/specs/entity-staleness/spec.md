## ADDED Requirements

### Requirement: A change-only staleness request leaves the paths it does not name alone

A request MAY declare itself change-only: its absent set names paths newly gone, its present set paths that came
back. The pass SHALL mark the absent paths, judge the present paths present, and leave every other path's
`file_deleted` and `path_missing` markers unchanged; an unnamed path without such a marker follows the present-path
rules. This overrides the absent-set rule for unnamed paths. A malformed change-only request SHALL be
refused; a request without the declaration keeps its meaning.

#### Scenario: A change-only request keeps the markers it does not name

- **GIVEN** a document and its passages marked `file_deleted` at path `a`, and an unmarked document at path `b`
- **WHEN** a change-only request names `c` absent and nothing present
- **THEN** `c`'s entities are marked `file_deleted`, `a`'s keep their markers, and `b` stays unmarked
- **AND** a passage of `b` beyond `b`'s current passage count is marked `passage_removed`

#### Scenario: A change-only request clears a returned path

- **WHEN** a change-only request names `a` present, and `a`'s document carries `file_deleted`
- **THEN** that marker clears, and a `source_removed` marker would remain

#### Scenario: A malformed change-only request is refused

- **WHEN** a request carries a present set without the change-only declaration, names one path in both sets, or
  declares change-only without an absent set, an owner and the `file_deleted` reason, or with a filesystem root or
  observed deletes
- **THEN** the request is refused
