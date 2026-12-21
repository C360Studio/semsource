# Scorecard: measure the v1 marks with an agent that writes its own queries

Approved-by: Coby Leuschke (2026-12-20) sha256:5a6ee2564dc3
Track: quick (instrument-only, `skip_specs: true`: adds no Requirement, touches no capability, exported surface, boot or
durability path, or gate file).

## Why

#818. The published scores follow fixed queries, some holding names the question never gives; #814's stricter scores drop
those steps and let nobody search again. The owner ruled on 2026-12-20: "measure with an agent".

## What Changes

- **A runner** starts one headless Claude Code session per question, with an empty folder, no built-in tools and one tool
  server. *SemSource arm:* its seven read tools. *Baseline arm:* a shell in a container with no network, holding the
  corpus at its pins with `grep`, `git` and `gopls`, or for Java the language server the OSH set already uses.
- **The agent answers as a list** (file, symbol or section, commit, version, "is this complete?"), scored by the existing
  grader and keys. Neither arm can reach the keys; a run whose tool list is not exactly the expected one is void.
- **21 questions, existing sets:** 8 sem\* inventory, 6 sem\* relationship (the seventh, R03, is I01's question, graded from the
  same run), 1 OSH inventory, 6 OSH relationship. R01-R07 expect literal strings; each gets a key naming the same evidence by file.
- **Results:** entries found, wrong claims, bytes and calls per arm, misses and their causes, the prompt and every transcript.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **You approve six trial runs, nothing more.** `claude-opus-5-5` at medium, at most $15 at list price. Baseline: I01, I05 and
  OR05. SemSource Tier 0: OI01, OR05 and OR06, on one OSH stack (about half an hour of the mini, on the coordinator's word).
  Work then stops; you get measured tokens, list-price cost and a projection, and decide. Trial answers count later only if nothing changes.
- **What a run costs you.** Every run is `claude -p` on this machine under your claude.ai Max login, never an API key and never
  `--bare`. It uses the plan limits your other sessions share ([support article 15036540](https://support.claude.com/en/articles/15036540)).
  Dollars are Claude Code's list-price estimates, not charges, and the cap is only our script's count. You chose usage credits
  off; the script cannot check that. It stops everything at the first limit error and resumes without repeating finished runs.
- **One pass, not three.** You are right: three passes everywhere is mostly waste. They help only where a score sits near its
  mark. After the trial I recommend one pass, 21 questions x 3 arms, and repeats by this rule, fixed now, for each tier:
  - Marks: 60 of 74 sem\* and 11 of 13 OSH inventory entries; 5 of 7 sem\* and 5 of 6 OSH relationship questions.
  - Ask a set again if one more answer could flip its mark: 4 or 5 relationship questions right, 51 to 68 sem\* inventory entries
    (nine is an average question), and the OSH inventory always, being one question. Never the baseline: no mark rests on it.
  - The whole set is asked again, since asking only its misses would push scores up. If both passes agree on met or not
    met, stop; if not, a third decides. A set with a wrong claim has already failed and is not repeated.

  | After the trial, not approved here | Runs | Tokens expected (high) | List price expected (high) | Mini, stack up |
  | --- | --- | --- | --- | --- |
  | One pass | 63 | 16 M (90 M) | $35 ($101) | 2.5 to 3 hours |
  | Every set asked twice | 105 | 26 M (151 M) | $58 ($168) | 3.5 to 4.5 hours |
  | Every set asked three times (the most) | 147 | 37 M (211 M) | $81 ($236) | 4 to 5.5 hours |

  Last scores of 59 of 74 and 4 of 7 are inside those ranges, so expect nearer 105 runs than 63.
- **What one pass cannot show:** how much answers vary, whether one miss is SemSource or chance, or that wrong claims are rare.
  None in 14 answers still allows a true rate of about one in five.
- **The image is the released v1.0.0-beta.19**, as in the published scores, without later Java fixes. Alternative: the next release.
- **What counts as a wrong claim.** Anything false in the final list, or a list called complete that misses a key entry. One in
  any pass fails the "zero wrong claims" mark. Alternative: count only those SemSource's answers caused, not the agent's own.
- **New wording.** R04-R06 keep their query text. R01 "What calls semengine's `NewBodyResolver`?", R02 "What calls semengine's
  `SeedIDs`?", R07 "Which docs govern semsource's `buildPayloadRegistry`?"

## Non-goals

Changing the marks, default tier, existing questions or keys; fixing misses; a second vendor's agent; CI runs; product code.
Consumers: the owner's v1 decision; SemTeams and SemDragon, whose agents ask this way.
