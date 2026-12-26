## ADDED Requirements

### Requirement: A change-only staleness request leaves the paths it does not name alone

A change-only request's absent set names paths newly gone, its present set paths that came back. The pass SHALL
judge absent paths gone and present paths present; an unnamed path SHALL follow its document: gone when the document
carries `file_deleted` or `path_missing`, present when it carries neither, untouched without a document. This
overrides the absent-set rule for unnamed paths. A malformed change-only request SHALL be refused; a request without
the declaration keeps its meaning.

#### Scenario: A change-only request keeps the markers it does not name

- **GIVEN** a document and its passages marked `file_deleted` at path `a`, and an unmarked document at path `b`
- **WHEN** a change-only request names `c` absent and nothing present
- **THEN** `c`'s entities are marked `file_deleted`, `a`'s keep their markers, and `b` stays unmarked
- **AND** a passage of `b` beyond `b`'s current passage count is marked `passage_removed`

#### Scenario: A passage follows its document's marker

- **GIVEN** at unnamed path `a` a document marked `file_deleted` beside an unmarked passage, and at unnamed path `b` an
  unmarked document beside a passage marked `file_deleted` within its passage count
- **WHEN** a change-only request runs
- **THEN** `a`'s passage is marked `file_deleted` and `b`'s passage marker clears

#### Scenario: A change-only request clears a returned path

- **WHEN** a change-only request names `a` present, and `a`'s document carries `file_deleted`
- **THEN** that marker clears, and a `source_removed` marker would remain

#### Scenario: A malformed change-only request is refused

- **WHEN** a request carries a present set without the change-only declaration, names one path in both sets, or
  declares change-only without an absent set, an owner and the `file_deleted` reason, or with a filesystem root,
  observed deletes or links-only
- **THEN** the request is refused
