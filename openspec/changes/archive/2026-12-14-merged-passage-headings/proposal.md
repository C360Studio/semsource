# Doc passages: a merged passage's title names every heading it holds

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:469474624bcc

Track: quick (modifies one Requirement of one capability, `doc-passage-chunking`; no new Requirement, no exported
surface, no boot path, no durability change). Step "merged headings (#707)" of the #709 design's ladder (D5 A, D6 A).

## Why

#707: `mergeSmallSections` (`handler/doc/splitter.go:341-357`) folds consecutive below-floor sections into one
passage that keeps only the first section's heading. Milestone M1 of `docs/spec/semsource-spec-v3.md` (lines 583-590)
sits in passage 39 (lines 581-597, §10 + M1 + M2), titled `SemSource — Specification v0.3 § 10. Milestones`, so an
agent reading the answer, and the inventory grader, cannot tell M1 is in it. In this repository's own Markdown, 752
of 1,792 post-merge sections hold at least one merged heading.

**Correction to #707 and the design's step table.** §5.2 Handler Interface (lines 265-284) is *not* merged: it is its
own passage (ordinal 22, titled `… § 5. Source Handlers § 5.2 Handler Interface`). doc_context returned ordinal 21
(lines 251-264, §5 + §5.1) instead, so I02 D2 is a ranking miss, not a naming one. This change credits I02 D3 only;
the ladder's row expects D2 and D3, so it reads 26/52 rather than 27/52 after this step unless #713's larger doc step
also brings passage 22 back.

## What Changes

- A passage whose body holds headings after its own section's heading names each of them in its `dc.terms.title`,
  in document order, after its ancestry: `SemSource — Specification v0.3 § 10. Milestones · M1 — Repo & Scaffold ·
  M2 — Core Handlers`. A heading counts when its line begins inside the passage's bytes, so a subdivided merged
  section names in each piece only the headings that piece holds.
- `DocSection`, the anchor and every entity ID stay as they are. Titles change on each document's next ingest
  (every seed republishes every document); no reseed.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The merged headings go into the title (recommended), not into a separate fact.** Agents and the docs lens see
  them wherever the passage is listed, and retrieval ranks by them. The other option, a separate per-heading fact
  with the title unchanged, keeps today's ranking but leaves every listing (and the inventory) naming only the first
  heading.
- **Each merged heading appears as its own heading text, joined with ` · `, not as its full ancestry.** Titles stay
  short; a merged heading's parent is usually the passage's own heading already in the title.
- **Retrieval ranking shifts for passages that merge headings (about 42% here).** Their identity text gains words.
  The check is a set-2002 inventory rerun plus the rel question set on the mini, which needs the stack slot and runs
  only on your message; a regression in a previously passing doc answer blocks the ready handoff.
- **The ladder's #707 row is corrected to D3 only.** D2 is left to #713's doc step; if it stays missed, a follow-up
  on passage ranking is filed rather than widened into this change.

## Non-goals

- Changing the merge floor or ceiling, or stopping merges; ranking (I02 D2); the inventory keys or grader
  (`scripts/scorecard/`, #713's worktree); line spans on passages.

## Consumers

SemTeams and SemDragon agents through `doc_context`/`graph_search` (MCP) and GraphQL see longer passage titles where
sections merged; no field, ID or anchor changes.
