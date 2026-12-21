# Scorecard: measure the v1 marks with an agent — tasks

No gate file is touched by any task.

## 0. Approval

- [x] 0.1 Owner approves `proposal.md`.
  This approval covers the six trial runs only (3.1).

## Basis of the cost estimate

List prices per million tokens, from the Claude API reference bundled with Claude Code 2.1.353 (cached 2026-11-03):
Opus 5.5 $4 in, $20 out, $0.20 cache read; Sonnet 5.5 $2, $10, $0.10. Cache writes are charged here at the one-hour rate, twice input.

| Per run | Expected | High |
| --- | --- | --- |
| Written to cache | 44 k | 113 k |
| Read from cache | 200 k | 1,300 k |
| Output | 8 k | 22 k |
| Opus / Sonnet | $0.55 / $0.28 | $1.60 / $0.80 |

- *Expected* is modelled: a 5 k prefix (the nine tools' schemas are 10,615 B), 12 calls at the 6.5 KB a beta.19 Tier 0 inventory
  call averages (208,914 B over 32 calls), 2.5 B per token, 8 turns and 8 k output. The 12 calls, 8 turns and 8 k are assumptions.
- *High* is the median of 32 past Opus 5.5 subagent runs in this repository (20 turns, 23 calls, 2.5 B per token measured).
  Those did reviews and searches, not these questions, and carried a 27 k prefix.
- Time: those runs' median was 4.8 minutes; 3 to 5 is assumed here, three runs at once. Seeding the four stacks took 1 h 51 min on
  beta.19. One pass is 42 SemSource runs (42 to 70 minutes) and 21 baseline runs, which need no stack. Repeats are asked on the
  same stack before it is removed, so nothing is seeded twice.

## 1. Runner, no paid run

- [x] 1.1 `scripts/scorecard/agent/run.py`: one `claude -p` per question and pass, with `--restricted
  --strict-mcp-config --setting-sources "" --tools "" --system-prompt --json-schema --max-budget-usd 2.5
  --no-session-persistence`, stream-json kept as the transcript. `add_source` and `remove_source` are denied. The run is void
  unless the session's tool list is exactly the arm's and the model is the approved one. It stops at the total cap.
  - Premise, checked 2026-12-20 against a local stub with no API call: with these flags the request carries no tools but
    `StructuredOutput`, no project or user instructions and no memory. That used a dummy key; 3.1 rechecks under the real login.
  - Tool results must reach the agent whole. Raising Claude Code's MCP output limit was not enough: it still put an answer over
    about 50,000 characters into a file, and SemSource's reach 53 KB. `agent/relay.py` passes SemSource through and marks its
    tools for larger answers; `agent/test.py` shows a 120 KB answer arriving whole.
- [x] 1.1a Login and stopping. The runner refuses to start unless `claude auth status` reports `authMethod` `claude.ai`, and
  `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `CLAUDE_CODE_OAUTH_TOKEN` and any `apiKeyHelper` are absent; it never passes `--bare`.
  It stops every running and queued session at the first usage-limit or rate-limit error, reading `is_error` and the error fields,
  never `subtype`. Each finished run is saved under its question, arm and pass; a restart skips those and reruns unfinished ones.
  - Premise, checked 2026-12-20: the login reports `claude.ai` and Max, and none of the four is set; a failed `-p` result against the
    local stub had `is_error` true with `subtype` `success`.
  - Check: saved events for a limit error, a plain API error and a success; each forbidden setting refuses; a restart repeats nothing.
- [x] 1.2 Baseline shell: a small stdio MCP server with one `shell` tool that runs in a container with `--network none`, the
  corpus read-only. The corpus is fetched at the pins only, since a full clone's later commits hold the answer keys
  (`corpus-rel.sh` deletes them from the working tree only). `jdtls-query.py` gains a mode that stays up and answers one query at a time.
  - Check: in the container `git log --all` finds no `inventory-key*`, the network is unreachable, and `gopls references` and a
    Java `references` query return what the saved answers hold.
  - Done 2026-12-20 with `agent/check-baseline.py`: all 10 `gopls` answers match. The 9 Java answers matched through an earlier
    form of the same comparison; 3.1 runs the check again on both. A first try downloaded each module's own dependencies only,
    and `gopls` then returned 15 of 50 references without a warning.
- [x] 1.3 Grading: the agent's list becomes the evidence records `inventory-grade.jq` already reads, so the grader is unchanged.
  Keys for R01, R02 and R04-R07 in the same format, each entry from the question's `expect_*` and `why`, read at the pins.
- [x] 1.4 Wrong claims: a script lists false "complete" answers and entries absent from the corpus; every other entry outside the
  key is listed once across all runs with its arm hidden, judged by hand against the corpus, and recorded with its evidence.
- [x] 1.5 `test-matcher.sh` section: a made-up transcript per verdict (found by symbol, by line, by section, by commit, by
  version; missed; false complete; absent file; void tool list; cap reached) with hand-written expected results.

## 2. Corpora and prompt

- [x] 2.1 One prompt for both arms, differing only in the line naming the tools; committed before the trial.

## 3. Runs (after 0.1; stacks only on the coordinator's word, one at a time)

- [x] 3.1 Trial, six runs, at most $15 at list price: baseline I01, I05, OR05; SemSource OI01, OR05, OR06 on leg osh-t0-history.
  Post measured tokens, list-price cost and the projection on the PR, then stop.
  - Done 2026-12-20: six answered, $4.02 at list price, in `results/agent-beta19/`. The first stack was refused before any session,
    since a Tier 0 stack also reports its embedding as ready; the runner now reads the tier from the stack's config.
- [x] 3.2 The owner decides on the runs after the trial. Owner, 2026-12-20, passed on by the coordinator: "#818: one pass, no
  repeats, cap $80, usage credits are off".
  - 57 more runs; the six trial answers count, so 63 in all. `claude-opus-5-5` at medium on the claude.ai Max login, v1.0.0-beta.19.
  - $80 at list price in all, with the trial's $4.02 inside it: every run uses the same runs directory and `--cap 80`.
  - **The proposal's repeat rule does not apply now.** No set is asked again, however near its mark; repeats are kept for the version
    the owner would call v1. The summary marks the scores one answer could flip, and says what one pass cannot show. The approved
    `proposal.md` is left as approved, since an edit would void its digest; this task overrides its repeat rule and its cap.
  - Everything stops at the first limit error, or if any session reports `isUsingOverage` true.
- [x] 3.3 Baseline arm, one pass: 18 more runs. Done 2026-12-20, all answered.
- [x] 3.4 SemSource arm, one pass: `run-legs.sh` legs rel-t0, rel-t1, osh-t0-history, osh-t1-history with `agent/leg-hook.sh`
  as `LEG_HOOK`: 39 more runs, no repeats.
  - 2026-12-20: osh-t0, osh-t1 and rel-t0 done, 25 runs, all answered. **rel-t1 not run**: `run-legs.sh` stopped its stack at
    11 GiB free disk while the embedding index was 40% built, before any session; 14 runs remain. The Tier 1 SemSource container
    alone had grown to 2.5 GB. A first rel-t0 attempt seeded nothing, because `run-legs.sh` reads the sem* corpora from `rel/`.
  - 2026-12-20: rel-t1 ran once 19 GiB was free; its 14 runs answered. All 63 runs, $24.03 at list price.
- [x] 3.5 Items outside the keys: `agent/judge.py` checks the "what calls X?" questions; a person judges the rest from its page.
  - 2026-12-20: of 350 items, 131 checked by script, 216 judged by three fresh agents given only the page, which does not name
    the arm, and 3 from the trial by the developer. One override: the 12 I05 callers in semteams call `semstreams`'
    `NewBaseMessage`, not semengine's, which I05 asks for; the judge had marked them true and named exactly that doubt. All
    verdicts are in `results/agent-beta19/verdicts.json`.

## 4. Report

- [x] 4.1 `results/SUMMARY-agent-beta19.md`: each mark met or not, every pass's score, misses and causes, wrong claims and causes, bytes and
  calls, model, effort and Claude Code version. Transcripts are checked for local paths and account details before commit.
- [x] 4.2 README section; ROADMAP gate table and the sentence under the #814 table on which scores the marks use.
- [x] 4.3 `test-matcher.sh`, `task lint` and `task ui:image:release:test` pass.

## 5. Archive

- [ ] 5.1 Archive this change after the approving review record.
