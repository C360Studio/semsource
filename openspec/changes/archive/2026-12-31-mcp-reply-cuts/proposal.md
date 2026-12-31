# MCP replies: leave out repeated and unused fields, and shorten IDs

Approved-by: Coby Leuschke (2026-12-31) sha256:c213675c14b6

Track: design (adds Requirements to `mcp-gateway-contract` and changes four). Breaking for a program that reads MCP
replies by field. No stored data, entity ID, setting, tool or parameter changes, and no reseed.

## Why

#935 (the owner's ruling on #923): about a third of what the read tools return on the sem\* inventory is repeated or
unused. SemTeams, SemDragon and any agent on the MCP endpoint pay for it in every reply.

## What Changes

In MCP replies only. HTTP and NATS replies, and so the workbench UI, stay as they are.

1. `class` is left out.
2. A coverage note is written once per reply. A later symbol with the same note says "Same as" and the first one's ID.
   `complete` stays on every symbol.
3. `code_impact` no longer returns the symbol's body. `code_context` still does, always.
4. `doc_context` no longer returns `fragment`. It repeats the last heading in `name` (729 of 729 saved rows).
5. IDs are short: `golang.function.pkg-a-go-Start` for code, `docs/guide.md#12` for a passage. The tools that follow an
   ID accept the short form, and full IDs keep working.

| Modelled on `main`'s saved replies | Tier 0, bytes | Tier 1, bytes | Entries lost |
| --- | --- | --- | --- |
| sem\* inventory (baseline 75,017) | 214,164 → 158,278 | 206,889 → 153,062 | none |
| OSH inventory (baseline 6,033) | 27,287 → 19,739 | 34,848 → 25,283 | none |
| OSH relationship (baseline 20,134) | 158,192 → 94,244 | 161,518 → 97,596 | none |

The unchanged grader gives every set the same score, with no wrong assertion. SemSource still costs about twice the
baseline on sem\*. The saving is 55,886 B at Tier 0, not #935's 65,241 B; the second decision says why.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Change MCP replies only (recommended).** Agents get smaller replies and the workbench needs no change.
  Alternative: change HTTP and NATS too, which breaks the workbench's reader for no gain to agents.
- **A passage's short ID includes its path (recommended).** An agent can copy the ID as it stands. #935's figure
  assumed the number alone, such as `#12`, which 4,372 of 4,398 passages in a real store share with another passage.
  Alternative: the number alone, saving about 9,300 B more at Tier 0, with the agent joining path and number itself.
- **A short ID works without naming the repository when only one entity has it (recommended).** Agents passed an ID
  back 133 times in saved sessions and never named the repository. Alternative: always require the repository, which
  is simpler but would have refused all 133.
- **A short ID shared by several repositories is refused (recommended).** The error lists them and says to pass
  `repository`. Nothing is guessed. An ID nothing has is an error too, never a similar match.
- **The body leaves `code_impact` for good (recommended).** An agent that wants it makes one more call. Alternative: an
  option to ask for it, which adds tool-list bytes to every session.
- **One live run before review (recommended).** Six temporary stacks on the mini, one at a time: sem\*, OSH with its
  history, and the dogfood regression set, each at both tiers. Seeding took 2 h 6 min for these on beta.20, so allow
  about 3 hours. Start with 15 GiB free (18 now) and stop at 11. API cost $0: the questions are fixed and no model is
  called. Alternative: sem\* and OSH only, 13 minutes less seeding, leaving the dogfood set to the offline regrade.

## Non-goals

Grouping rows by file, text instead of JSON, shorter lists, `graph_search` and `code_changes` replies, any grader rule,
and a paid agent pass.
