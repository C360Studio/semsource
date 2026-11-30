## ADDED Requirements

### Requirement: A source never reads a file that resolves outside its root

Every filesystem source (code, documents, config files, images, video, audio) SHALL skip, unread, a symbolic link that resolves outside the source's resolved root or does not resolve, in the directory walk and on a watch event. A link that resolves inside the root SHALL be read under the link's own path, and a linked directory SHALL NOT be descended. Skips SHALL be counted and reported once per root per pass, never one warning per file.

#### Scenario: A link to a file outside the root is skipped

- **GIVEN** a source root that contains a regular document and a symbolic link to a document outside the root
- **WHEN** the source ingests the root
- **THEN** the regular document produces entities
- **AND** no entity carries the path, content or content hash of the outside document
- **AND** the pass reports one skipped link

#### Scenario: A link that stays inside the root is read

- **GIVEN** a source root that contains a document and a symbolic link to that document elsewhere in the same root
- **WHEN** the source ingests the root
- **THEN** entities are produced for both the document's path and the link's path

#### Scenario: A watch event for an outward link is skipped

- **GIVEN** a running source with watching enabled
- **WHEN** a symbolic link to a file outside the root is created or changed inside the root
- **THEN** no change event carrying that file's content is emitted

#### Scenario: A root reached through a link is still ingested

- **GIVEN** a source whose configured root is a symbolic link to a directory
- **WHEN** the source ingests the root
- **THEN** the regular files of the linked directory produce entities

#### Scenario: A root reached through a link is watched

- **GIVEN** a running source with watching enabled whose configured root is a symbolic link to a directory, including a directory whose own name is hidden or excluded
- **WHEN** a file in that directory, or in a directory beneath it, is changed
- **THEN** a change event is emitted for it under the root's own spelling
- **AND** exclusions judge the root by the name it was configured with, in seeding and in watching alike

#### Scenario: A linked directory created under a watched root is not descended

- **GIVEN** a running source with watching enabled
- **WHEN** a symbolic link to a directory outside the root is created inside the root and a file is then written in that directory
- **THEN** no watch is registered on the link or its target, no change event is emitted for the file, and the file is never read

#### Scenario: A file an import resolves to is not read outside the root

- **GIVEN** a source file whose import or call resolves to a module, class, package directory or module file that is a symbolic link resolving outside the root
- **WHEN** the source file is parsed
- **THEN** the linked target is not read and contributes no call edge or content to the result
