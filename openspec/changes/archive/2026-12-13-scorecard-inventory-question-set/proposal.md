# Scorecard: the inventory takes a question set and headlines wrong assertions

Approved-by:
Judged-by: codex (gpt-6.3-astra, medium) sha256:cdd2fd31112c
Track: quick (instrument-only, `skip_specs: true`: adds no Requirement, touches no capability, exported surface,
boot or durability path, or gate file).

## Why

#668. `scripts/scorecard/inventory.sh` asks one hard-coded question (seed `ManifestPayload`), graded against one key.
One question is one sample: it found 2/11, but cannot say how general the gap is, and #669's five more questions have
nowhere to go. Wrong assertions, the scorecard's only measure of confident wrong answers, sit in a table row.

## What Changes

- `scripts/scorecard/inventory-rel.json`, a set file: label, version, and per question an id, the question text, its
  key file, the `grep`/`gopls` steps (command plus allowed exit codes) and the SemSource calls (tool plus arguments).
  The existing question moves into it unchanged. `inventory.sh <corpus> <label> [set-file]` defaults to it.
- Commands read `$CORPUS` and `$GOPLS` from the environment instead of being spliced into text, so the recorded
  command is the set file's text and names no local path.
- One result file per run: each question's steps, grade and status, then a total. The result opens with `headline`:
  per way, entries found of keyed entries, and the count of wrong assertions. The details stay per question.
- README gains the summary template: the inventory table every summary uses, found and wrong assertions first.
- `test-matcher.sh` covers the set-file path: a malformed set refuses (exit 2), a key whose pins differ from the
  corpus refuses (exit 2), a failed step makes its question and the total unscorable, and the committed beta.17
  outputs regraded through the set file give 11/11 with 0 wrong assertions and 2/11 with 2.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **"Reproduces its committed beta.17 result" is proved by regrading the committed outputs, not by a new live run.**
  `test-matcher.sh` feeds `rel-v1-beta17-inventory.json`'s step outputs through the set-file grader and asserts
  2/11 with 2 wrong assertions and 11/11 with 0, and asserts that the set file's commands and calls, rendered as
  the result records them, equal that file's. It needs no stack and reruns forever. Recommended. The alternative is
  a Tier 0 beta.17 stack on the mini for one rerun; #667 is using the mini's side stacks now, and #669 runs live
  anyway.
- **One failed question makes the total unscorable (exit 3); the other questions are still graded and written.**
  A total over part of the set would compare with a full one. Recommended. The alternative sums the scored ones and
  lists the rest, which lets a flaky step raise or lower a headline silently.
- **Every key in a set must be written against the same pins, checked against the corpus and the stack.** One run
  measures one corpus. A key with other pins refuses (exit 2). Recommended; per-question corpora are #669's to ask
  for if a seed needs one.
- **The summary template lives in `scripts/scorecard/README.md`**, beside the procedure it reports. Recommended. The
  alternative, a `results/SUMMARY-inventory-template.md`, would sit among results that are records, not templates.

## Non-goals

No new questions or keys (#669). No grader rule change: `inventory-grade.jq` credits and counts wrong assertions as
today. No change to `run.sh`, the relationship band or other results. No live measurement. No product code.

## Consumers

#669's five questions; the milestone L regrades; the owner and coordinator reading a summary's headline.
