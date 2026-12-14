## MODIFIED Requirements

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
