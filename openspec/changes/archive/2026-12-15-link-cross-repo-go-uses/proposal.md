# Uses of another indexed repository's Go types, constants, variables and generic functions are linked

Approved-by: Coby Leuschke (2026-12-15) sha256:3bd277767c4d

Track: design (adds a Requirement to `code-call-graph` and one to `fusion-gateway`, two capabilities).

## Why

#731: on the mini (beta.18), `code_impact message.Triple` finds no use in semteams or semsource, where 90 and 83 files
name it. Both repositories are type-checked, and their calls to semengine's functions are linked. The same gap covers
every semengine type, interface, constant, variable and generic function. "Which of our repositories use this type?"
is a question a language server cannot answer in one call, and `openspec/specs/code-call-graph/spec.md` ("Checked Go
edges target only indexed declarations") already says these uses are linked.

The type checker resolves each use, and SemSource then drops it: the step that looks outside the repository keeps only
functions and methods, and the list each repository publishes for others has no constants, variables, type IDs or
generic functions. #729 (semengine itself is not type-checked) plays no part.

## What Changes

- A type-checked use of another indexed repository's type, interface, constant, variable or generic function becomes a
  `uses` edge (a `calls` edge for a called generic function), under the same conditions as cross-repository calls.
- The `code_impact` note on a Go type, interface, constant or variable says when a use from another repository can
  still be missing, whichever way the code was resolved.
- Measured with a throwaway prototype, semsource against its pinned semengine: about 1,700 new edges beside 35,102
  within semsource. `message.Triple` gets 202 users in 67 files; a text search finds 83 files, 13 of them under a build
  tag, which the type check does not read. Semteams was not measured.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Link by name against what the other repository last indexed (recommended).** A use is linked when the other
  repository declares that name exactly once, outside build-tagged files. The version the using repository pins is not
  consulted, as for calls today.
- **A called generic function is linked from unchecked code too (recommended).** A plain call to another repository's
  generic function is linked even where the type checker could not run. Nothing is inferred from its result.
- **Say what can still be missing, in the note (recommended).** One sentence is added for types, interfaces, constants
  and variables, and a second for interfaces. Answers get longer by those sentences; no reply field changes.
- **Types that implement another repository's interface stay unlinked unless they name it (recommended).** Finding
  every implementer across repositories is a separate, larger match. The note on an interface will say so.
- **Accept larger answers for widely used types (recommended).** Their direct users grow (`message.Triple` from 550 to
  752 with semsource alone). The wider impact walk already stops at 200 symbols for such types, and it did not grow for
  `NewBodyResolver`, one of the two functions #730 measured (the other was not checked). #732 lands first, so a large answer does not lose entries silently.

## Non-goals

- Cross-repository implementers, struct fields, and methods of generic types (15 in semengine).
- Code under build tags that the type check does not load; uses in hand-resolved code other than calls.
- #729, #730, languages other than Go, and any list being marked complete.

## Consumers

SemTeams and SemDragon agents through `code_impact` and `code_context`. No ID, payload, setting or SemEngine change.
No reseed: a restart on the new version republishes, and links appear as each repository is next indexed.
