# Doc passages: a merged passage's title names every heading it holds — tasks

## 0. Approval


## 1. Repro (each fails on main unless marked a guard)

- [x] 1.1 `handler/doc` test: `## 10. Milestones` / `### M1 — Repo & Scaffold` / `### M2 — Core Handlers`, each
  below the floor, yields one passage whose title is the literal
  `Spec § 10. Milestones · M1 — Repo & Scaffold · M2 — Core Handlers`.
- [x] 1.2 A merged section subdivided by key-group or fence isolation names, per piece, only the headings whose
  line begins inside that piece (literal titles per piece).
- [x] 1.3 Guard: a passage with no merged heading keeps today's title byte for byte (existing
  `TestPassageTitle_AncestryAndCollapse` cases); `DocSection`, `HeadingPath`, ordinals and IDs unchanged
  (`TestSplitPassages_MergedSectionsKeepFirstPath` keeps its path assertion).

## 2. Implementation

- [x] 2.1 `splitPassagesBounded` records, per passage, the headings of pre-merge sections starting inside its span
  other than its own; `passageTitle` appends them with ` · `; `PassageTitle` (export_test) passes them through.
- [x] 2.2 Spec delta applied; `openspec validate --all --strict`, `task lint`, `go test ./handler/doc/...`.

## 3. Measurement (mini, on the coordinator's message; needs the stack slot)

- [x] 3.1 set-2002 inventory rerun on a fresh store: I02 D3 found, 0 wrong assertions, no previously found doc entry
  lost; result JSON and a SUMMARY recorded on the PR (not under `scripts/scorecard/`, which #713 owns).
- [x] 3.2 rel question set doc questions: no previously passing doc answer regresses.

## 4. Review round 1 (REQUEST CHANGES at 1a37730)

- [x] 4.1 A preamble before the first heading put the document's H1 into `Merged`, outside the title collapse
  (`Guide § passage 1 · Guide · Install`). The H1 is marked as the document's lead heading across subdivision and
  collapses when it repeats the parent title; a later same-named section stays. Literal tests: Markdown blank line,
  Markdown frontmatter, AsciiDoc; the lead in a later piece; a later genuine repeat, first-merged included.

## 5. Archive

- [x] 5.1 Archive the change after the approving review record.
