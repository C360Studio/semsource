## MODIFIED Requirements

### Requirement: Every byte of an ingested document is retrievable

SemSource SHALL index documents as passages such that no portion of an ingested document is
excluded from the semantic index because of its position in the file. The substrate embeds a
passage's title, a two-character separator and its body, cut at 4,000 characters by default
(graph-embedding `max_text_len`). No passage body SHALL exceed the hard maximum of 3,500 bytes,
whatever structure surrounds it, so a passage whose title is at most 498 characters is never cut by
the substrate.
The embedding model may read less than the substrate's cut; the share of passages longer than the
default Tier 1 model's window SHALL be stated where a user enables Tier 1.

#### Scenario: A document larger than the truncation limit is ingested

- **WHEN** a document whose body exceeds the substrate embedding truncation limit is ingested
- **THEN** it is represented by more than one passage entity
- **AND** every passage entity's stored body is at or below the hard maximum
- **AND** the concatenation of the passage bodies in ordinal order reconstructs the document's
  indexed content with no gap

#### Scenario: Content near the end of a long document is retrievable

- **WHEN** a distinctive phrase appearing only after the truncation limit in a long document is
  queried through the docs lens
- **THEN** the passage containing that phrase is returned
- **AND** the answer is not a miss

#### Scenario: A short document is not fragmented needlessly

- **WHEN** a document smaller than the chunk size floor is ingested
- **THEN** it produces exactly one passage entity

#### Scenario: Long prose beside a fenced block

- **WHEN** a section holds prose longer than the chunk size ceiling before, after or around a fenced
  block, `KEY=VALUE` or not
- **THEN** that prose is divided as it would be in a section with no fenced block
- **AND** no passage exceeds the hard maximum

#### Scenario: One line is longer than the hard maximum

- **WHEN** a single line inside a fenced block is longer than the hard maximum
- **THEN** it is cut into passages at or below the hard maximum, never inside a multi-byte character

#### Scenario: The model window is disclosed where Tier 1 is enabled

- **WHEN** a user reads the Tier 1 status in the tier documentation
- **THEN** it names the default model's token window
- **AND** the measured share of document passages longer than that window
