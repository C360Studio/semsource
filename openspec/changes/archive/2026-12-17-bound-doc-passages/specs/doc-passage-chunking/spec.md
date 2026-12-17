## MODIFIED Requirements

### Requirement: Every byte of an ingested document is retrievable

SemSource SHALL index documents as passages such that no portion of an ingested document is
excluded from the semantic index because of its position in the file. The substrate embeds a
passage's title, a two-character separator and its body, cut at 4,000 characters by default
(graph-embedding `max_text_len`). No passage body SHALL exceed the hard maximum of 3,500 bytes,
whatever structure surrounds it, so a passage whose title is at most 498 characters is never cut by
the substrate.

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

### Requirement: Splitting is deterministic and respects document structure

The splitter SHALL be a pure function of the document bytes and the document's format. Passage
boundaries MUST fall on structural boundaries — heading, paragraph, sentence, key group, or the edge
of an isolated fenced block — except where one sentence or line exceeds the hard maximum. A fenced
block MUST NOT be divided unless it is a homogeneous key/value list, divided by key group at any
size, or exceeds the hard maximum, where it is cut between lines.

#### Scenario: Splitting is reproducible

- **WHEN** the same document bytes, in the same format, are split twice in separate processes
- **THEN** the resulting passage boundaries and bodies are byte-identical

#### Scenario: Markdown splitting is unchanged by format awareness

- **WHEN** a markdown document is split after heading recognition becomes format-aware
- **THEN** its passage boundaries, bodies, headings, and ancestry are identical to before

#### Scenario: An oversized section is subdivided

- **WHEN** a single heading's section exceeds the chunk size ceiling
- **THEN** it is subdivided on paragraph boundaries
- **AND** no resulting passage exceeds the ceiling

#### Scenario: A fenced code block spans a would-be boundary

- **WHEN** a fenced code block of ordinary code, at or below the hard maximum, straddles a candidate
  split point
- **THEN** the code block is kept whole within one passage

#### Scenario: A fenced block surrounded by substantial prose is isolated

- **WHEN** a section holds a fenced block that is not a homogeneous key/value list
- **AND** the section's non-fence content is at least the chunk size floor
- **THEN** the block becomes its own passage, whole
- **AND** the surrounding prose tiles alongside as its own passage or passages

#### Scenario: A fenced block with little surrounding prose is not isolated

- **WHEN** a section's non-fence content falls below the chunk size floor
- **THEN** the fenced block is not isolated
- **AND** the section splits — or does not — exactly as it would on size alone

#### Scenario: Isolation never divides a continuous construct

- **WHEN** a fenced block holding one continuous construct — a function body, a JSON document, a
  multi-line pipeline, a here-document — is isolated
- **AND** the block is at or below the hard maximum
- **THEN** the block is emitted as a single passage, never divided internally

#### Scenario: What counts as a homogeneous key/value block

- **WHEN** at least 60% of a fenced block's non-blank lines are `KEY=VALUE` assignments
- **THEN** it is a homogeneous key/value list, grouped by consecutive lines sharing the key's leading
  token up to the first underscore
- **AND** it is divided only when that yields at least three groups

#### Scenario: A homogeneous key/value block is divided by key group, under the ceiling

- **WHEN** a fenced block of `KEY=VALUE` lines yields at least three distinct leading-token groups
- **AND** the block is smaller than the chunk size ceiling
- **THEN** it is divided into one passage per key group
- **AND** keys sharing a leading token stay in the same passage

#### Scenario: A small or uniform key/value block is left whole

- **WHEN** a fenced `KEY=VALUE` block yields fewer than three distinct leading-token groups
- **THEN** it is kept whole, because splitting it would add passages without separating facts

#### Scenario: Key groups survive the below-floor merge

- **WHEN** dividing a key/value block produces groups smaller than the chunk size floor
- **THEN** those groups are still emitted as separate passages rather than merged back together

#### Scenario: Trivial sections do not each become a passage

- **WHEN** a document contains consecutive headings whose sections fall below the chunk size floor
- **THEN** those sections are merged into a shared passage rather than emitted individually

#### Scenario: Dividing or isolating preserves the document byte for byte

- **WHEN** a key/value block is divided into groups, or a fenced block is isolated from its prose
- **THEN** the passage bodies still tile the document with no gap, no overlap and no duplicated
  text, including the section heading and the fence markers

#### Scenario: An oversized fenced block is cut the same way wherever it sits

- **WHEN** a fenced block longer than the hard maximum appears alone in one section and, set off by
  blank lines, beside substantial prose in another
- **THEN** both are cut on the same lines, into passages at or below the hard maximum

#### Scenario: A comment between two key groups is kept

- **WHEN** a divided key/value block has a comment or blank line between two key groups
- **THEN** that line is in the passage of the group that follows it
