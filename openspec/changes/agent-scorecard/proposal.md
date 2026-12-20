# Scorecard: measure the v1 marks with an agent that writes its own queries

Approved-by:
Track: quick (instrument-only, `skip_specs: true`: adds no Requirement, touches no capability, exported surface, boot or
durability path, or gate file).

## Why

#818. The published scores follow fixed queries, some holding names the question never gives; #814's stricter scores drop
those steps and let nobody search again. The owner ruled on 2026-12-20: "measure with an agent".

## What Changes

- **A runner** starts one headless Claude Code session per question, with an empty folder, no built-in tools and one tool
  server. *SemSource arm:* its seven read tools. *Baseline arm:* a shell in a container with no network, holding the
  corpus at its pins with `grep`, `git` and `gopls`, or for Java the language server the OSH set already uses.
- **The agent answers as a list** (file, symbol or section, line, commit, version, and "is this complete?"). The existing
  grader and keys score that list. Neither arm can reach the keys; a run whose tool list is not exactly the expected one is void.
- **21 questions, existing sets:** 8 sem\* inventory, 6 sem\* relationship (the seventh, R03, is inventory I01's question, so
  one run is graded against both keys), 1 OSH inventory, 6 OSH relationship. R01-R07 expect literal strings; each gets a
  key naming the same evidence by file, so the baseline can earn it too.
- **Results:** a summary of entries found, wrong claims, bytes returned and calls per arm, with the spread, misses and
  their causes, plus the prompt and every transcript. ROADMAP's gate table gets the agent figures.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Model and cost.** Approving starts paid runs on your Claude plan, up to the cap. Both options are 189 runs: 21 questions
  x 3 arms (SemSource Tier 0, SemSource Tier 1, baseline) x 3 repeats. Dollars are API list prices, to size the plan usage.

  | | Model, effort | Tokens expected (high) | Expected (high) | Cap |
  | --- | --- | --- | --- | --- |
  | **Recommended** | `claude-opus-5-5`, medium | 48 M (272 M) | $105 ($300) | $300 |
  | Cheaper | `claude-sonnet-5-5`, medium | the same | $52 ($150) | $150 |

  Opus at medium is what this repository's own agent runs use. A weaker model would blur what the product missed with what
  the agent missed. About 80 to 90% of the tokens are cached re-reads. The runs share your plan's limits with your other sessions.
- **Trial first.** Six throwaway runs (at most $15, inside the cap) check the setup and replace the estimate with a measured
  one. If that projects past the cap, the work stops and comes back to you; otherwise the full set follows.
- **The image is the released v1.0.0-beta.19**, so the result compares with the published scores. It will not show the Java
  fixes merged since. Alternative: wait for the next release, which needs no change to the runner.
- **When a mark is met.** The middle of the three repeats must reach it: 60 of 74 and 11 of 13 inventory entries, 5 of 7
  sem\* relationship questions, and 5 of 6 on OSH, whose band has six.
- **What counts as a wrong claim.** Anything false in the agent's final list, or a list it calls complete that misses a key
  entry. One in any repeat fails the "zero wrong claims" mark, so this is strict. The summary says whether SemSource or the
  agent caused each. Alternative: count only those SemSource's answers caused.
- **The relationship questions need a sentence.** R04-R06 keep their query text and R03 uses I01's. New: R01 "What calls
  semengine's `NewBodyResolver`?", R02 "What calls semengine's `SeedIDs`?", R07 "Which docs govern semsource's `buildPayloadRegistry`?"
- **Mini time.** Four stacks, one after another, about 4 to 6 hours in all, started only on the
  coordinator's word. The baseline needs no stack and adds 1 to 2 hours.

## Non-goals

Changing the marks, default tier, existing questions or keys; fixing misses; a second vendor's agent; CI runs; product code.

## Consumers

The owner's v1 decision; SemTeams and SemDragon, whose agents ask this way.
