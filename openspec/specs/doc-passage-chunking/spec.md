# doc-passage-chunking Specification

## Purpose
SemSource indexes documents as passages rather than whole files. The doc source splits each document
structurally — on headings first, recognized in the document's own markup format, then into
size-bounded paragraph and sentence groups. Fenced code
blocks are never divided across passages, but two size-independent rules govern their boundaries: a
homogeneous `KEY=VALUE` list is divided by key group at any size, because such a block dilutes its
own embedding; and any other fenced block is isolated whole as its own passage when substantial
prose surrounds it, because a command or code sample embedded together with paragraphs competes
with them instead of answering for itself. One passage entity is emitted per chunk
alongside the file-level parent. The parent
retains its identity, title, path, hash, mime type, and provenance and serves as a body-less
navigational node carrying `DocChunkCount`; each passage carries its own content-addressed body handle,
`StorageRef`, ordinal, and section heading, and links back to its parent through `code.structure.belongs`.
Passage titles qualify the parent title with the heading's full ancestor chain — the identity text
retrieval ranks by — while `DocSection` keeps the verbatim immediate heading for anchors.
Passage IDs are `{org}.semsource.web.{system}.chunk.{path-slug}-{ordinal}`, derived from the parent path
and ordinal alone so they are deterministic, total, and collision-free. Every passage body stays under
the substrate's embedding truncation limit. The embedding model may read less: the default one reads 512
tokens, and about 5% of Markdown passages are longer (a known limit, #787). Passages left behind when a document shrinks are marked `entity.lifecycle.stale`
rather than deleted.

## Requirements

### Requirement: Every byte of an ingested document is retrievable

SemSource SHALL index documents as passages such that no portion of an ingested document is
excluded from the semantic index because of its position in the file. No single indexed body SHALL
exceed the substrate's embedding truncation limit, so no passage is ever silently truncated.

#### Scenario: A document larger than the truncation limit is ingested

- **WHEN** a document whose body exceeds the substrate embedding truncation limit is ingested
- **THEN** it is represented by more than one passage entity
- **AND** every passage entity's stored body is at or below the chunk size ceiling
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

### Requirement: A document body is never silently unindexed

The verbatim body store SHALL be mandatory for document ingestion: when it cannot be created,
startup MUST fail loudly rather than degrade to an un-offloaded, un-embedded corpus. Passage bodies
MUST NOT be carried inline in triples as a fallback.

#### Scenario: The body store is unavailable at startup

- **WHEN** the doc source cannot create its verbatim body store
- **THEN** startup fails with an explicit error naming the unavailable store
- **AND** the component does not report itself healthy or ready

#### Scenario: A passage body is offloaded, never inlined

- **WHEN** a passage entity is published
- **THEN** its body is addressed by a content-addressed handle in the body store
- **AND** no triple carries the passage body inline

### Requirement: Passage identity is deterministic, total, and collision-free

Every passage SHALL receive a six-part entity ID of the form
`{org}.semsource.web.{system}.chunk.{path-slug}-{ordinal}`, constructed through `entityid.Build`.
The ID SHALL be derivable from the parent document path and the passage ordinal alone, MUST NOT
incorporate content, timestamps, or insertion order, and MUST be assigned to every passage
including passages that carry no heading.

#### Scenario: The same document ingests twice

- **WHEN** an unchanged document is ingested twice
- **THEN** both passes produce byte-identical passage entity IDs

#### Scenario: A document contains repeated headings

- **WHEN** a document contains two sections with identical heading text
- **THEN** each produces a distinct passage entity ID

#### Scenario: A document has content before its first heading

- **WHEN** a document begins with prose above any heading
- **THEN** that prose is assigned a passage entity ID like any other passage

#### Scenario: A heading is renamed

- **WHEN** a section's heading text changes but its position in the document does not
- **THEN** the passage retains its existing entity ID
- **AND** no orphaned passage entity is created

### Requirement: The parent document entity remains the stable navigational node

The file-level document entity SHALL retain its existing entity ID, `dc.terms.title`,
`DocFilePath`, `DocMimeType`, `DocFileHash`, and provenance, and SHALL additionally carry
`DocChunkCount` stating how many passages it currently has. It SHALL NOT carry a body handle
(`DocBodyStore`/`DocBodyKey`) or a body `StorageRef`.

#### Scenario: A chunked document is ingested

- **WHEN** a document is ingested as passages
- **THEN** the parent entity carries `DocChunkCount` equal to the number of passage entities emitted
- **AND** the parent entity carries no `DocBodyStore` or `DocBodyKey` triple
- **AND** each passage entity carries its own body handle and `StorageRef`

#### Scenario: Doc identity survives an edit

- **WHEN** a document's content changes but its path does not
- **THEN** the parent entity ID is unchanged
- **AND** `DocFileHash` and `DocChunkCount` reflect the new content

### Requirement: Passages link to their parent document

Each passage entity SHALL carry a `code.structure.belongs` triple naming its parent document
entity, with the object marked as an entity reference. The docs lens SHALL declare this predicate
so a passage resolves to its parent and a parent resolves to its passages.

#### Scenario: A passage is returned as a seed

- **WHEN** a passage entity is the seed of a docs-lens relations query
- **THEN** its parent document is reachable under the parent role

#### Scenario: A document is returned as a seed

- **WHEN** a parent document entity is the seed of a docs-lens relations query
- **THEN** its passage entities are reachable under the chunk role

#### Scenario: Containment does not inflate impact

- **WHEN** an impact or paths walk runs over doc-domain entities
- **THEN** the passage-containment predicate does not participate in that walk

### Requirement: Heading recognition covers every ingested markup format

A passage's heading and heading ancestry SHALL be derived using the heading syntax of the
document's own format. A document whose format expresses section titles SHALL yield passages
carrying those titles; a format with no heading syntax SHALL yield passages with no heading, which
remains a valid state.

Format SHALL be supplied by the caller, which resolves it from the document's extension, rather than
inferred from the bytes. Inference is not safe here: markdown's setext headings underline text with
`=`, which is the same character AsciiDoc uses as a section prefix, so byte-sniffing can misread one
format as the other.

Recognising a format's headings SHALL NOT imply interpreting the rest of its markup. Attribute
entries, block titles, includes, and conditionals remain pass-through text.

#### Scenario: An AsciiDoc section title becomes passage identity

- **GIVEN** an AsciiDoc document whose sections are introduced by `=`-prefixed titles
- **WHEN** it is split into passages
- **THEN** its passages carry the section title as their heading, and the enclosing titles as their
  heading ancestry, exactly as the equivalent markdown document does

#### Scenario: Equivalent documents in two formats agree

- **GIVEN** the same content expressed once in markdown and once in AsciiDoc
- **WHEN** both are split
- **THEN** the passages carry the same headings and the same heading ancestry

#### Scenario: A format without headings still produces passages

- **GIVEN** a plain-text document with no heading syntax
- **WHEN** it is split
- **THEN** passages are produced and carry no heading, and that is not an error

### Requirement: Splitting is deterministic and respects document structure

The splitter SHALL be a pure function of the document bytes **and the document's format**: identical input MUST always yield identical passage boundaries, independent of machine, run order, or wall-clock time. Format is an input rather than a hidden dependency precisely so the function stays pure and reproducible. Passage boundaries MUST fall on structural boundaries — heading, paragraph, sentence, a key-group boundary inside a homogeneous key/value block, or a fence boundary where a fenced block is isolated from the prose around it — except where a single sentence exceeds the ceiling. A fenced code block MUST NOT be split across passages **unless** it is a homogeneous key/value list, which MAY be divided on key-group boundaries at any size.

A fenced block is a homogeneous key/value list when its non-blank lines are predominantly `KEY=VALUE` assignments. Such a block is divided by grouping consecutive lines on the key's leading token up to the first underscore, and only when the block yields at least three distinct groups. The resulting groups are emitted individually even when they fall below the floor: the below-floor merge operates on whole sections before subdivision, so it never reaches spans created inside one.

A fenced block that is not a homogeneous key/value list SHALL be isolated as its own passage when the section's non-fence content is at least the chunk size floor — that is, when there is enough surrounding prose to dilute it. Isolation never divides the block; it only decides where the block's passage begins and ends. A section whose non-fence content falls below the floor is left un-isolated, because there is nothing substantial to separate the block from.

#### Scenario: Splitting is reproducible

- **WHEN** the same document bytes are split twice in separate processes
- **THEN** the resulting passage boundaries and bodies are byte-identical

#### Scenario: Markdown splitting is unchanged by format awareness

- **WHEN** a markdown document is split after heading recognition becomes format-aware
- **THEN** its passage boundaries, bodies, headings, and ancestry are identical to before

#### Scenario: An oversized section is subdivided

- **WHEN** a single heading's section exceeds the chunk size ceiling
- **THEN** it is subdivided on paragraph boundaries
- **AND** no resulting passage exceeds the ceiling

#### Scenario: A fenced code block spans a would-be boundary

- **WHEN** a fenced code block of ordinary code straddles a candidate split point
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
- **THEN** the block is emitted as a single passage, never divided internally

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

### Requirement: Passages that no longer exist do not serve as current

Passages that no longer exist SHALL be marked with the governed staleness marker
`entity.lifecycle.stale` when a document is re-ingested with fewer passages than before. This
MUST hold both on the ingest fast path and through the asynchronous lifecycle pass, so a crash
between publishing the parent and marking the tail does not leave phantoms indistinguishable from
facts. Passages SHALL NOT be deleted; the graph is retention-first.

#### Scenario: A document shrinks

- **WHEN** a document previously ingested as ten passages is re-ingested as seven
- **THEN** the passage entities at ordinals seven through nine carry `entity.lifecycle.stale`
- **AND** those entities are still present in the graph

#### Scenario: The lifecycle pass runs after an interrupted ingest

- **WHEN** the parent's `DocChunkCount` is lower than the highest ordinal of its live passage
  entities
- **THEN** the lifecycle pass marks every passage whose ordinal is at or above `DocChunkCount`

#### Scenario: A document regrows

- **WHEN** a shrunken document is re-ingested at or above its earlier passage count
- **THEN** the previously marked passage entities have the staleness marker cleared
- **AND** they carry the new content for their ordinal

#### Scenario: A live passage is never marked

- **WHEN** a document is re-ingested with the same or more passages
- **THEN** no passage entity below the new `DocChunkCount` carries the staleness marker

### Requirement: Passages are named and citable

Every passage entity SHALL carry `dc.terms.title` qualified by its parent document's title, its full
heading ancestry outermost first, and the heading of each section merged into it below the chunk size
floor, because the title is the identity text retrieval ranks by and what a listing shows. Every
passage SHALL carry `DocChunkIndex` with its ordinal, and a passage under a heading SHALL carry
`DocSection` with its first section's immediate heading text, from which its anchor derives.

#### Scenario: A passage under a heading is labelled

- **WHEN** a passage derived from a headed section is returned in a relations listing
- **THEN** its label identifies both the parent document and the section

#### Scenario: A nested section's title carries its ancestry

- **WHEN** a passage derives from a section nested under a higher-level heading
- **THEN** its `dc.terms.title` names the enclosing heading or headings ahead of the section's own,
  outermost first

#### Scenario: A passage holding merged sections names each of them

- **WHEN** consecutive sections below the chunk size floor merge into one passage
- **THEN** its `dc.terms.title` names the first section's ancestry followed by each merged section's
  heading, in document order, joined by ` · `
- **AND** its `DocSection` is the first section's heading alone

#### Scenario: A piece of a subdivided merged section names only its own headings

- **WHEN** a passage holding merged sections is divided into more than one passage
- **THEN** each piece's title names only the merged headings whose line begins inside that piece

#### Scenario: A heading outside the passage is not named

- **WHEN** a merged heading's line begins outside a passage's bytes
- **THEN** that passage's title does not name it

#### Scenario: A section that repeats the document title is not stuttered

- **WHEN** a document's first heading repeats the document's own title
- **THEN** passage titles drop the repeated component rather than qualifying the title with itself

#### Scenario: Passages from different documents share a heading

- **WHEN** passages from two different documents both derive from a section with identical heading
  text
- **THEN** their labels are distinguishable

#### Scenario: A headingless passage is labelled

- **WHEN** a passage carries no heading
- **THEN** it still carries a `dc.terms.title` and is name-resolvable

#### Scenario: A cited passage deep-links to its section

- **WHEN** a passage derived from a headed section is cited in a fusion answer
- **THEN** its locator carries the section anchor as the fragment
- **AND** the anchor derives from the immediate heading text, unaffected by the title's ancestry or
  merged headings

