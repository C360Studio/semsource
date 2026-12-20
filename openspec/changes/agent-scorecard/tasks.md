# Scorecard: measure the v1 marks with an agent — tasks

No gate file is touched by any task.

## 0. Approval

- [ ] 0.1 Hold: OPEN-Q proposal awaits owner approval. No paid agent run, trial runs included, before it.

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
- Time: those runs' median was 4.8 minutes. 126 SemSource runs, three at once on one stack, at 3 to 5 minutes, plus 1 h 51 min
  of seeding measured on beta.19. The 63 baseline runs need no stack.

## 1. Runner, no paid run

- [ ] 1.1 `scripts/scorecard/agent-run.py <set> <arm> <label>`: one `claude -p` per question and repeat, with `--restricted
  --strict-mcp-config --setting-sources "" --tools "" --system-prompt --json-schema --max-budget-usd 2.5
  --no-session-persistence`, stream-json kept as the transcript. `add_source` and `remove_source` are denied. The run is void
  unless the session's tool list is exactly the arm's and the model is the approved one. It stops at the total cap.
  - Premise, checked 2026-12-20 against a local stub with no API call: with these flags the request carries no tools but
    `StructuredOutput`, no project or user instructions and no memory. That used a dummy key; 3.1 rechecks under the real login.
  - Tool results must reach the agent whole: raise Claude Code's MCP output limit for both arms and prove it in the test.
- [ ] 1.2 Baseline shell: a small stdio MCP server with one `shell` tool that runs in a container with `--network none`, the
  corpus read-only. The corpus is fetched at the pins only, since a full clone's later commits hold the answer keys
  (`corpus-rel.sh` deletes them from the working tree only). `jdtls-query.py` gains a mode that stays up and answers one query at a time.
  - Check: in the container `git log --all` finds no `inventory-key*`, the network is unreachable, and `gopls references` and a
    Java `references` query return what the saved answers hold.
- [ ] 1.3 Grading: the agent's list becomes the evidence records `inventory-grade.jq` already reads, so the grader is unchanged.
  Keys for R01, R02 and R04-R07 in the same format, each entry from the question's `expect_*` and `why`, read at the pins.
- [ ] 1.4 Wrong claims: a script lists false "complete" answers and entries absent from the corpus; every other entry outside the
  key is listed once across all runs with its arm hidden, judged by hand against the corpus, and recorded with its evidence.
- [ ] 1.5 `test-matcher.sh` section: a made-up transcript per verdict (found by symbol, by line, by section, by commit, by
  version; missed; false complete; absent file; void tool list; cap reached) with hand-written expected results.

## 2. Corpora and prompt

- [ ] 2.1 One prompt for both arms, differing only in the line naming the tools; committed before the trial.

## 3. Runs (after 0.1; stacks only on the coordinator's word, one at a time)

- [ ] 3.1 Trial: three baseline runs (I01, I05, OR05), then three SemSource runs in the first leg. Never scored. Post measured
  tokens and the projection on the PR; stop if it passes the cap.
- [ ] 3.2 Baseline arm, 63 runs.
- [ ] 3.3 SemSource arm: `run-legs.sh` legs rel-t0, rel-t1, osh-t0-history, osh-t1-history with a `LEG_HOOK`; 126 runs.

## 4. Report

- [ ] 4.1 `results/SUMMARY-agent-beta19.md`: each mark met or not, the spread, misses and causes, wrong claims and causes, bytes and
  calls, model, effort and Claude Code version. Transcripts are checked for local paths and account details before commit.
- [ ] 4.2 README section; ROADMAP gate table and the sentence under the #814 table on which scores the marks use.
- [ ] 4.3 `test-matcher.sh`, `task lint` and `task ui:image:release:test` pass.

## 5. Archive

- [ ] 5.1 Archive this change after the approving review record.
