## MODIFIED Requirements

### Requirement: Canonical docs outrank archived planning artifacts

Doc retrieval SHALL answer product questions from canonical documentation (README, docs/**) rather
than planning artifacts; OpenSpec changes (`openspec/changes/**`, active and archived) are excluded
from the default docs corpus, by the initial walk and by the watch alike. OpenSpec capability specs
(`openspec/specs/**`) are current truth and SHALL be in the default docs corpus.

#### Scenario: Language-support question

- **WHEN** doc_context is asked which languages the ast source supports
- **THEN** the answer's cited passages come from canonical docs (README/ROADMAP), not from
  `openspec/changes/archive/**`

#### Scenario: A capability spec Requirement is retrievable

- **WHEN** doc_context is asked with the heading of a Requirement in `openspec/specs/<capability>/spec.md`
- **THEN** a passage of that spec is among the cited passages

#### Scenario: A watched change proposal stays out of the corpus

- **WHEN** a file under `openspec/changes/` changes on a watch-enabled docs source
- **THEN** no document entity is published for it
